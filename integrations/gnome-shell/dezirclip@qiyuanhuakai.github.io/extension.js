// SPDX-License-Identifier: GPL-3.0-only
import Gio from 'gi://Gio';
import GioUnix from 'gi://GioUnix';
import GLib from 'gi://GLib';
import Meta from 'gi://Meta';
import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';

const NAME = 'io.github.qiyuanhuakai.DezirClip.Clipboard1';
const PATH = '/io/github/qiyuanhuakai/DezirClip/Clipboard1';
const CLIPBOARD = Meta.SelectionType.SELECTION_CLIPBOARD ?? Meta.SelectionType.CLIPBOARD;
const LIMIT = 64 * 1024 * 1024;
const API = `<node><interface name="${NAME}">
    <method name="Subscribe"><arg type="b" direction="out"/></method>
    <signal name="Changed"><arg type="u"/><arg type="as"/></signal>
    <method name="Receive">
        <arg type="u" direction="in"/><arg type="s" direction="in"/>
        <arg type="u" direction="in"/><arg type="h" direction="in"/>
        <arg type="b" direction="out"/>
    </method>
</interface></node>`;

// Never trust a client-supplied name, PID, command line or PATH lookup.
const INSTALLED = new Set([
    '/usr/bin/dezirclip',
    '/usr/bin/dzc-service',
    '/usr/lib/DezirClip-MyGo/dzc-service',
]);

function reply(invocation, ok) {
    invocation.return_value(new GLib.Variant('(b)', [ok]));
}

export default class DezirClip extends Extension {
    enable() {
        if ((Meta.is_wayland_compositor && !Meta.is_wayland_compositor()) || CLIPBOARD === undefined)
            return;
        this._selection = global.display.get_selection();
        this._generation = GLib.random_int();
        this._object = Gio.DBusExportedObject.wrapJSObject(API, this);
        this._object.export(Gio.DBus.session, PATH);
        this._name = Gio.bus_own_name_on_connection(Gio.DBus.session, NAME,
            Gio.BusNameOwnerFlags.DO_NOT_QUEUE, null, () => this._detach());
    }

    disable() {
        if (!this._object)
            return;
        this._detach();
        this._object.unexport();
        this._object = null;
        Gio.bus_unown_name(this._name);
        this._selection = null;
    }

    _detach() {
        if (this._changed)
            this._selection.disconnect(this._changed);
        if (this._watch)
            Gio.bus_unwatch_name(this._watch);
        this._changed = this._watch = 0;
        this._sender = null;
        this._checking?.cancel();
        this._checking = null;
        this._cancel?.cancel();
        this._cancel = null;
        this._formats = [];
    }

    SubscribeAsync(_params, invocation) {
        const sender = invocation.get_sender();
        const active = this._object;
        Gio.DBus.session.call('org.freedesktop.DBus', '/org/freedesktop/DBus',
            'org.freedesktop.DBus', 'GetConnectionUnixProcessID',
            new GLib.Variant('(s)', [sender]), new GLib.VariantType('(u)'),
            Gio.DBusCallFlags.NO_AUTO_START, 1000, null, (bus, result) => {
                try {
                    const [pid] = bus.call_finish(result).deepUnpack();
                    const path = `/proc/${pid}/exe`;
                    const executable = GLib.file_read_link(path);
                    if (INSTALLED.has(executable))
                        return this._subscribe(active, invocation);
                    // AppImage mount paths change on every launch. Only accept a
                    // binary the user explicitly pinned when installing this extension.
                    const clients = this.metadata['dezirclip-clients'];
                    const key = [...INSTALLED].find(k => executable.endsWith(k));
                    const digest = clients?.[key];
                    if (!key || !/^[0-9a-f]{64}$/.test(digest ?? '') || this._checking || this._sender)
                        return reply(invocation, false);
                    this._verifyAppImage(active, invocation, path, digest);
                } catch {
                    reply(invocation, false);
                }
            });
    }

    _verifyAppImage(active, invocation, path, digest) {
        // Do not hash a mounted executable synchronously on the Shell thread.
        const cancel = new Gio.Cancellable();
        const hash = GLib.Checksum.new(GLib.ChecksumType.SHA256);
        this._checking = cancel;
        let timer = GLib.timeout_add(GLib.PRIORITY_DEFAULT, 2200, () => {
            timer = 0;
            cancel.cancel();
            return GLib.SOURCE_REMOVE;
        });
        const finish = (input, verified) => {
            if (timer)
                GLib.Source.remove(timer);
            if (this._checking === cancel)
                this._checking = null;
            input?.close_async(GLib.PRIORITY_DEFAULT, null, null);
            if (verified && !cancel.is_cancelled())
                this._subscribe(active, invocation);
            else
                reply(invocation, false);
        };
        const read = (input, result) => {
            try {
                const chunk = input.read_bytes_finish(result);
                if (!chunk.get_size())
                    return finish(input, hash.get_string() === digest);
                hash.update(chunk.get_data());
                next(input);
            } catch {
                finish(input, false);
            }
        };
        const next = input => input.read_bytes_async(256 * 1024, GLib.PRIORITY_DEFAULT, cancel, read);
        Gio.File.new_for_path(path).read_async(GLib.PRIORITY_DEFAULT, cancel, (file, result) => {
            try {
                next(file.read_finish(result));
            } catch {
                finish(null, false);
            }
        });
    }

    _subscribe(active, invocation) {
        const sender = invocation.get_sender();
        if (!active || this._object !== active || (this._sender && this._sender !== sender))
            return reply(invocation, false);
        this._detach();
        this._sender = sender;
        this._watch = Gio.bus_watch_name_on_connection(Gio.DBus.session, sender,
            Gio.BusNameWatcherFlags.NONE, null, () => {
                if (this._sender === sender)
                    this._detach();
            });
        // No initial read on startup, unlock, reconnect or enable.
        this._changed = this._selection.connect('owner-changed',
            (_selection, type, owner) => {
                if (type === CLIPBOARD)
                    this._offer(owner);
            });
        reply(invocation, true);
    }

    _offer(owner) {
        this._cancel?.cancel();
        this._cancel = null;
        this._formats = [];
        this._generation = ((this._generation + 1) >>> 0) || 1;
        // Mutter may re-offer saved text after the original client exits.
        // That copy loses its MIME privacy markers and can predate this session.
        if (!owner || !this._sender || (Meta.SelectionSourceMemory && owner instanceof Meta.SelectionSourceMemory))
            return;
        const formats = this._selection.get_mimetypes(CLIPBOARD);
        if (!formats?.length || formats.length > 128 ||
            formats.some(m => !m || m.length > 256 || /[\r\n]/.test(m) ||
                m.toLowerCase() === 'x-kde-passwordmanagerhint'))
            return;
        this._formats = formats;
        // Only the registered Host receives the offer, no bytes.
        Gio.DBus.session.emit_signal(this._sender, PATH, NAME, 'Changed',
            new GLib.Variant('(uas)', [this._generation, formats]));
    }

    ReceiveAsync([generation, mime, limit, handle], invocation) {
        if (this._sender !== invocation.get_sender() || !generation ||
            this._generation !== generation || !this._formats.includes(mime) ||
            !limit || limit > LIMIT || this._cancel)
            return reply(invocation, false);
        const cancel = new Gio.Cancellable();
        let output;
        let timer;
        const finish = ok => {
            if (timer)
                GLib.Source.remove(timer);
            if (this._cancel === cancel)
                this._cancel = null;
            try {
                output?.close(null);
            } catch {
                ok = false;
            }
            reply(invocation, ok && !cancel.is_cancelled() &&
                this._generation === generation && this._sender === invocation.get_sender());
        };
        try {
            const fd = invocation.get_message().get_unix_fd_list().get(handle);
            output = new GioUnix.OutputStream({fd, close_fd: true});
            this._cancel = cancel;
            timer = GLib.timeout_add(GLib.PRIORITY_DEFAULT, 2800, () => {
                timer = 0;
                cancel.cancel();
                return GLib.SOURCE_REMOVE;
            });
            // Read one extra byte so a truncated transfer is rejected.
            this._selection.transfer_async(CLIPBOARD, mime, limit + 1, output, cancel,
                (selection, result) => {
                    let ok = false;
                    try {
                        ok = selection.transfer_finish(result);
                    } catch {
                        // Owner replacement and cancellation both invalidate this copy.
                    }
                    finish(ok);
                });
        } catch {
            finish(false);
        }
    }
}
