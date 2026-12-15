// Test driver for the isolated sessions created by gnome-clipboard.sh.
import GLib from 'gi://GLib';
import Gio from 'gi://Gio';
import Gtk from 'gi://Gtk?version=4.0';
import Gdk from 'gi://Gdk?version=4.0';
import GdkPixbuf from 'gi://GdkPixbuf';

const [phase, mode, desktop, prefix] = ARGV;
const db = GLib.getenv('DEZIRCLIP_DB_PATH');
const uuid = 'dezirclip@qiyuanhuakai.github.io';
const bridge = 'io.github.qiyuanhuakai.DezirClip.Clipboard1';
const service = '/usr/lib/DezirClip-MyGo/dzc-service';
const native = desktop === 'dzc-desktop';
const devkit = mode === '--devkit';
const encoder = new TextEncoder();
const decoder = new TextDecoder();

function check(value, detail) {
    if (!value)
        throw new Error(detail);
}

check(import.meta.url === 'file:///opt/verify.mjs' && GLib.get_home_dir() === '/home/test' &&
    db === '/home/test/.local/share/io.github.qiyuanhuakai.dezirclip/clipboard.db' &&
    GLib.getenv('XAUTHORITY')?.startsWith('/tmp/xvfb-run.') &&
    GLib.getenv('XDG_RUNTIME_DIR') === '/tmp/runtime' && GLib.getenv('WAYLAND_DISPLAY') === 'wayland-test' &&
    GLib.getenv('DBUS_SESSION_BUS_ADDRESS') === GLib.getenv('DBUS_SYSTEM_BUS_ADDRESS'),
    'Requires the private GNOME fixture');

function execute(...args) {
    const [, result, error, status] = GLib.spawn_sync(null, ['timeout', '10', ...args],
        null, GLib.SpawnFlags.SEARCH_PATH, null);
    return {ok: status === 0, output: decoder.decode(result).trim(), error: decoder.decode(error).slice(-300)};
}

function run(...args) {
    const {ok, output, error} = execute(...args);
    check(ok, args[0] + ' failed: ' + error);
    return output;
}

function pump(ms = 150) {
    const end = GLib.get_monotonic_time() + ms * 1000;
    const main = GLib.MainContext.default();
    while (GLib.get_monotonic_time() < end) {
        while (main.iteration(false)) { /* Serve synthetic clipboard requests. */ }
        GLib.usleep(5000);
    }
}

function wait(predicate, label, seconds = 14) {
    const end = GLib.get_monotonic_time() + seconds * 1e6;
    do {
        pump();
        if (predicate())
            return;
    } while (GLib.get_monotonic_time() < end);
    throw new Error('Timed out waiting for ' + label);
}

function seed() {
    run('dzc', 'list', '--json');
    const options = {
        persistent: true, capture_files: true, capture_rich_text: true, language: 'en', theme: 'mica',
        window_pinned: true, update_auto_check: false, edge_docking: false, follow_mouse: false,
    };
    // This fixture has no shortcut portal. Other Wayland checks exercise shortcuts.
    if (desktop) {
        for (const binding of ['hotkey', 'quick_paste_hotkey', 'search_hotkey', 'screenshot_hotkey', 'screenshot_full_hotkey'])
            options[binding] = '';
    }
    const rows = Object.entries(options).map(([k, v]) => "('app." + k + "','" + v + "')");
    run('sqlite3', db, 'INSERT OR REPLACE INTO settings(key,value) VALUES ' + rows.join(','));
}

let source;
function showSource(width, height) {
    source?.destroy();
    source = new Gtk.Window({title: 'Independent copy source', default_width: width, default_height: height});
    source.present();
    pump(750);
}

function outputGeometry() {
    return Gdk.Display.get_default().get_monitors().get_item(0)?.get_geometry();
}

// Mutter centers windows below the 32px Shell panel. Devkit adds a title bar
// and a border around the Wayland output in the private X display.
function centeredOrigin(width, height) {
    const monitor = outputGeometry();
    return {
        x: (devkit ? 5 : 0) + Math.floor((monitor.width - width) / 2),
        y: (devkit ? 51 : 0) + Math.floor((monitor.height + 32 - height) / 2),
    };
}

function pointAt({x, y}) {
    run('xdotool', 'mousemove', String(x), String(y));
    // Devkit forwards motion to the nested compositor asynchronously.
    if (devkit)
        pump();
}

function offer(formats, primary = false) {
    if (devkit) {
        // Recent Mutter rejects a reused input serial for the second selection.
        pointAt(centeredOrigin(0, 0));
        run('xdotool', 'click', '1', 'key', 'ctrl+c');
        pump();
    }
    const providers = Object.entries(formats).map(([mime, data]) => Gdk.ContentProvider.new_for_bytes(
        mime, new GLib.Bytes(typeof data === 'string' ? encoder.encode(data) : data)));
    const board = primary ? source.get_primary_clipboard() : source.get_clipboard();
    check(board.set_content(Gdk.ContentProvider.new_union(providers)), 'No synthetic clipboard owner');
    pump(450);
}

function copy(text) {
    offer({'text/plain;charset=utf-8': text});
    check(source.is_active, 'Copy source lost focus');
}

function verifyService() {
    const status = () => JSON.parse(run('dzc', 'service', 'status', '--json'));
    const latest = () => execute('dzc', 'get', 'latest').output;
    const active = () => status().capture_owner;
    const start = () => run('dzc', 'service', 'start', '--json');
    const stop = () => run('dzc', 'service', 'stop');
    const denied = client => check(run(client, 'call', '--session', '--dest', bridge,
        '--object-path', '/io/github/qiyuanhuakai/DezirClip/Clipboard1', '--method', bridge + '.Subscribe') === '(false,)',
        'Unapproved subscriber');
    start();
    check(!active() && status().capture_unavailable_reason === 'native_listener_unavailable', 'Expected manual mode');
    check(!execute('dzc', 'service', 'start', '--no-capture', '--json').ok, 'Listener accepted --no-capture');
    copy('before activation');
    run('dzc', 'desktop-tools', 'gnome-clipboard-enable');
    wait(active, 'activation');
    check(!latest().includes('before activation'), 'Past selection replayed');
    copy('first synthetic text 复制一');
    wait(() => latest().includes('first synthetic text 复制一'), 'first copy');
    denied('gdbus');
    const revision = status().state.history_revision;
    offer({'text/plain': 'primary should be ignored'}, true);
    check(status().state.history_revision === revision, 'Captured PRIMARY');
    offer({'x-kde-passwordManagerHint': 'secret', 'text/plain': 'protected test selection'});
    check(status().state.history_revision === revision, 'Captured password selection');
    run('dzc', 'privacy', 'on', '--seconds', '60', '--json');
    copy('private synthetic selection');
    run('dzc', 'privacy', 'off', '--json');
    pump();
    check(status().state.history_revision === revision && latest().includes('first synthetic text'), 'Privacy capture');
    print('Blocked unauthorized subscription, PRIMARY, password hints and private copies');

    run('gnome-extensions', 'disable', uuid);
    wait(() => !active(), 'manual fallback');
    copy('after disabling');
    check(latest().includes('first synthetic text'), 'Captured while disabled');
    run('gnome-extensions', 'enable', uuid);
    wait(active, 'reconnection');
    check(latest().includes('first synthetic text'), 'Replayed a disabled copy');
    copy('second synthetic text');
    wait(() => latest().includes('second synthetic text'), 'new copy after reconnect');
    offer({'text/html': '<b>rich synthetic</b>', 'text/plain': 'rich synthetic'});
    wait(() => latest().includes('rich synthetic'), 'HTML content');
    check(run('dzc', 'get', 'latest', '--json').includes('rich_text'), 'Lost HTML format');
    const file = '/home/test/clipboard fixture.txt';
    GLib.file_set_contents(file, 'file data');
    offer({'text/uri-list': GLib.filename_to_uri(file, null) + '\r\n'});
    wait(() => latest().includes('clipboard fixture.txt'), 'file copy');
    const pixels = GdkPixbuf.Pixbuf.new(GdkPixbuf.Colorspace.RGB, true, 8, 16, 16);
    pixels.fill(0x2e8bc0ff);
    const [ok, image] = pixels.save_to_bufferv('png', [], []);
    check(ok, 'PNG encoding');
    offer({'image/png': image});
    wait(() => execute('dzc', 'get', 'latest', '--json').output.includes('image'), 'PNG copy');
    print('Reconnected and captured HTML, file URI, PNG');

    stop();
    // With no reliable source identity, even a copy from an ordinary app
    // could belong to an excluded process. Change the fixture only offline.
    run('sqlite3', db, "INSERT OR REPLACE INTO settings(key,value) VALUES ('app.excluded_source_apps','Editor')");
    start();
    wait(active, 'subscription with app exclusions');
    const pausedRevision = status().state.history_revision;
    copy('unknown owner while excluded');
    pump(950);
    check(status().state.history_revision === pausedRevision, 'Saved an unknown owner while exclusions were active');
    stop();
    run('sqlite3', db, "UPDATE settings SET value='' WHERE key='app.excluded_source_apps'");
    print('Blocked capture with unresolved app exclusions');
    copy('while Host is offline');
    if (prefix) {
        const fake = '/home/test/test-image' + service;
        GLib.mkdir_with_parents(GLib.path_get_dirname(fake), 0o700);
        run('cp', GLib.find_program_in_path('gdbus'), fake);
        denied(fake);
        print('Rejected an unpinned executable with the same name and layout');
    }
    start();
    wait(active, 'subscription after restart');
    check(status().state.history_revision === pausedRevision, 'Replayed a copy made with exclusions active');
    check(!latest().includes('while Host is offline'), 'Captured offline selection');
    copy('after Host restart');
    wait(() => latest().includes('after Host restart'), 'new copy after restart');
    stop();
    run('dzc', 'service', 'start', '--no-capture', '--json');
    check(!active() && status().capture_unavailable_reason === 'disabled_by_request', 'Opt-out lost');
    copy('while disabled by request');
    check(latest().includes('after Host restart'), 'Captured during explicit opt-out');
    stop();
    print('Restart and explicit opt-out passed');
}

async function verifyDesktop() {
    const {default: Atspi} = await import('gi://Atspi?version=2.0');
    Atspi.init();
    Atspi.set_timeout(1200, 2200);
    const launcher = new Gio.SubprocessLauncher({flags: Gio.SubprocessFlags.NONE});
    launcher.unsetenv('NO_AT_BRIDGE');
    // A premature popover release can leave every visible check passing.
    // Fail on GTK criticals in the native app, scoped to this test launch.
    if (native)
        launcher.setenv('G_DEBUG', 'fatal-criticals', true);
    for (const [key, value] of Object.entries({
        GTK_A11Y: 'atspi', GTK_MODULES: 'gail:atk-bridge', GSK_RENDERER: 'cairo', WEBKIT_DISABLE_DMABUF_RENDERER: '1',
    }))
        launcher.setenv(key, value, true);
    if (phase === 'setup')
        run('dzc', 'add', 'Test clipboard marker');
    const gui = launcher.spawnv([desktop]);
    let stopped = false;
    gui.wait_async(null, () => { stopped = true; });
    const manual = 'Save current clipboard';
    function find(text) {
        check(!stopped, desktop + ' exited unexpectedly');
        function visit(o, depth) {
            if (!o || depth > 28)
                return null;
            if (o.get_name()?.trim() === text)
                return o;
            const count = Math.min(48, o.get_child_count());
            for (let i = 0; i < count; ++i) {
                const child = visit(o.get_child_at_index(i), depth + 1);
                if (child)
                    return child;
            }
            return null;
        }
        // A new view may have replaced the entire AT-SPI subtree.
        try {
            const root = Atspi.get_desktop(0);
            root.set_cache_mask(Atspi.Cache.NONE);
            root.clear_cache();
            for (let i = 0; i < root.get_child_count(); ++i) {
                const app = root.get_child_at_index(i);
                if (app?.get_name()?.toLowerCase().includes('dezirclip')) {
                    app.set_cache_mask(Atspi.Cache.NONE);
                    app.clear_cache();
                    const result = visit(app, 0);
                    if (result)
                        return result;
                }
            }
        } catch (e) {
            if (!(e instanceof GLib.Error))
                throw e;
        }
        return null;
    }

    function shown(text) {
        let result;
        wait(() => (result = find(text)), text, 22);
        return result;
    }

    function click(text) {
        const node = shown(text);
        if (!native && [Atspi.Role.PUSH_BUTTON, Atspi.Role.TOGGLE_BUTTON].includes(node.get_role())) {
            check(node.do_action(0), 'AT-SPI action ' + text);
        } else {
            // Native buttons only advertise accessible bounds.
            const rect = node.get_extents(Atspi.CoordType.WINDOW);
            let frame = node;
            while (frame && frame.get_role() !== Atspi.Role.FRAME)
                frame = frame.get_parent();
            check(frame, 'Missing application frame');
            const bounds = frame.get_extents(Atspi.CoordType.WINDOW);
            const origin = centeredOrigin(bounds.width, bounds.height);
            const x = origin.x + rect.x + Math.floor(rect.width / 2);
            const y = origin.y + rect.y + Math.floor(rect.height / 2);
            pointAt({x, y});
            run('xdotool', 'click', '1');
        }
        pump(520);
    }
    const openSettings = () => {
        click('Settings');
        click('Clipboard');
    };
    // The service may still be committing the copy we just requested.
    const count = marker => Number(run('sqlite3', '-readonly', '-cmd', '.timeout 2000', db,
        "SELECT COUNT(*) FROM clipboard_history WHERE content='" + marker + "'"));
    const installed = () => GLib.file_test('/home/test/.local/share/gnome-shell/extensions/' + uuid, GLib.FileTest.EXISTS);
    const queued = () => run('gsettings', 'get', 'org.gnome.shell', 'enabled-extensions').includes(uuid);
    try {
        pump(native ? 1250 : 3200);
        shown('Settings');
        if (phase === 'setup') {
            shown(manual);
            click('Auto-record');
            shown('Install and enable');
            check(!installed(), 'Wrote extension before consent');
            click('Cancel');
            shown('Auto-record');
            check(!installed() && !queued(), 'Cancel changed the account');
            click('Auto-record');
            click('Install and enable');
            shown('Sign-in needed');
            shown(manual);
            check(installed() && queued(), 'Installation incomplete');
            openSettings();
            click('Cancel activation');
            shown('Enable extension');
            check(!queued(), 'Could not cancel next-login activation');
            click('Enable extension');
            shown('Cancel');
            click('Enable extension');
            shown('Cancel activation');
            check(queued(), 'Could not queue activation from settings');
            print(desktop + ' consent, cancellation, installation and next-login controls passed');
            return;
        }

        const marker = 'copied in another window';
        const fallback = 'copied with the extension disabled';
        wait(() => find('Settings') && !find(manual), 'automatic mode');
        showSource(574, 415);
        copy(marker);
        source.destroy();
        source = null;
        wait(() => count(marker) === 1 && find(native ? marker : 'Delete'), 'single new card');
        openSettings();
        click('Disable extension');
        shown('Enable extension');
        click(native ? 'Back' : 'Close');
        shown(manual);
        showSource(574, 415);
        copy(fallback);
        source.set_visible(false);
        pump(750);
        check(count(fallback) === 0, 'Captured after disabling');
        click(manual);
        wait(() => count(fallback) === 1, 'manual import with extension disabled');
        click('Auto-record');
        shown('Cancel');
        click('Enable extension');
        wait(() => find('Settings') && !find(manual) && !find('Sign-in needed'), 'immediate activation');
        showSource(574, 415);
        copy('live reactivation');
        wait(() => count('live reactivation') === 1, 'new copy after live activation');
        print(desktop + ' automatic capture, manual fallback and immediate reactivation passed');
        source.destroy();
        source = null;
        pump(550);
        click('Hide');
        pump(850);
        showSource(574, 415);
        copy('while hidden');
        wait(() => count('while hidden') === 1, 'capture without a visible panel or tray');
        source.destroy();
        source = null;
        // Exercise the same no-argument launch as a GNOME application icon.
        const second = launcher.spawnv([desktop]);
        let forwarded = false;
        second.wait_async(null, () => { forwarded = true; });
        wait(() => forwarded && second.get_successful() && find('Settings'), 'reopen from launcher');
        if (native)
            shown('while hidden');
        print(desktop + ' background capture and relaunch without a tray passed');
        click('Settings');
        click(native ? 'General' : 'General Settings');
        click('Quit DezirClip');
        wait(() => stopped, 'normal quit without a tray');
        check(gui.get_successful(), 'Unclean desktop shutdown');
        print(desktop + ' tray-independent quit passed');
    } finally {
        if (!stopped)
            gui.send_signal(15);
        gui.wait(null);
    }
}

Gtk.init();
showSource(460, 350);
if (devkit) {
    // GNOME 49 can initially report a 0x0 monitor while Devkit negotiates
    // its virtual output. Move inside the output before dismissing Overview.
    wait(() => {
        const monitor = outputGeometry();
        return monitor?.width > 0 && monitor.height > 0;
    }, 'Devkit output geometry');
    pointAt(centeredOrigin(0, 0));
}
run('xdotool', 'key', 'Escape');
pump(700);
seed();
if (desktop)
    await verifyDesktop();
else
    verifyService();
source?.destroy();
