"""Exercise the real Tauri confirmation and backup dialogs in private X11.

Use a release desktop executable and its sibling dzc CLI. The loopback
WebKit inspector locates controls in the real page. X11 input opens the
dialogs and presses Escape. Each build uses a private display and profile.
"""

import argparse
from contextlib import closing
import ctypes
import hashlib
import json
from pathlib import Path
import re
import runpy
import socket
import sqlite3
import subprocess
import sys
import websocket

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "performance"))
from release_linux_runtime import owned_process, profile_environment, settings, wait_for
from webkit_history_heap import Inspector, target_path


class X11Input:
    def __init__(self):
        self.x11 = ctypes.CDLL("libX11.so.6")
        self.xtest = ctypes.CDLL("libXtst.so.6")
        pointer, xid = ctypes.c_void_p, ctypes.c_ulong
        self.x11.XOpenDisplay.argtypes, self.x11.XOpenDisplay.restype = [ctypes.c_char_p], pointer
        self.x11.XKeysymToKeycode.argtypes = [pointer, xid]
        self.x11.XSync.argtypes = [pointer, ctypes.c_int]
        self.x11.XCloseDisplay.argtypes = [pointer]
        self.xtest.XTestFakeMotionEvent.argtypes = [pointer, ctypes.c_int, ctypes.c_int, ctypes.c_int, xid]
        self.xtest.XTestFakeButtonEvent.argtypes = [pointer, ctypes.c_uint, ctypes.c_int, xid]
        self.xtest.XTestFakeKeyEvent.argtypes = [pointer, ctypes.c_uint, ctypes.c_int, xid]
        self.display = self.x11.XOpenDisplay(None)
        if not self.display:
            raise ValueError("Could not open the private X11 display")

    def click(self, x, y):
        if not (self.xtest.XTestFakeMotionEvent(self.display, -1, x, y, 0)
                and self.xtest.XTestFakeButtonEvent(self.display, 1, 1, 0)
                and self.xtest.XTestFakeButtonEvent(self.display, 1, 0, 0)):
            raise ValueError("Could not send an X11 click")
        self.x11.XSync(self.display, False)

    def escape(self):
        code = self.x11.XKeysymToKeycode(self.display, 0xFF1B)
        if not (code and self.xtest.XTestFakeKeyEvent(self.display, code, 1, 0)
                and self.xtest.XTestFakeKeyEvent(self.display, code, 0, 0)):
            raise ValueError("Could not send X11 Escape")
        self.x11.XSync(self.display, False)

    def close(self):
        self.x11.XCloseDisplay(self.display)


def exercise(binary, output, published):
    env = profile_environment(output / "profile")
    marker = "DezirClip synthetic modal acceptance"
    cli = binary.with_name("dzc")
    subprocess.run([cli, "add", marker], env=env, check=True, stdout=subprocess.DEVNULL)
    database = Path(env["DEZIRCLIP_DB_PATH"])
    settings(database)
    with sqlite3.connect(database) as db:
        db.execute("UPDATE settings SET value='liquid-glass' WHERE key='app.theme'")
        db.execute("INSERT OR REPLACE INTO settings VALUES ('app.color_mode','light')")

    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        port = listener.getsockname()[1]
    env.update(WEBKIT_INSPECTOR_HTTP_SERVER=f"127.0.0.1:{port}", WEBKIT_DISABLE_DMABUF_RENDERER="1",
               GDK_BACKEND="x11", XDG_SESSION_TYPE="x11")
    env.pop("WAYLAND_DISPLAY", None)
    visible_window = runpy.run_path(str(Path(__file__).with_name("mygo-history-performance-x11.py")))["visible_tauri_window"]
    with owned_process(["openbox", "--sm-disable"], output / "openbox.log", env), \
         owned_process([binary], output / "desktop.log", env) as desktop:
        target = wait_for(lambda: target_path(port), "WebKit inspector did not connect", desktop)
        window = wait_for(lambda: visible_window(desktop.pid), "DezirClip window did not appear", desktop)
        summary = inspect_dialogs(port, target, window, desktop, env, marker, published)

    with sqlite3.connect(database) as db:
        if db.execute("SELECT content FROM clipboard_history").fetchall() != [(marker,)]:
            raise ValueError("The fixture history changed during dismissal")
    with binary.open("rb") as handle:
        summary["executable_sha256"] = hashlib.file_digest(handle, "sha256").hexdigest()
    summary["published_library"] = published
    (output / "receipt.json").write_text(json.dumps(summary, indent=2) + "\n", encoding="utf8")
    print(json.dumps(summary))


def inspect_dialogs(port, target, window, desktop, env, marker, published):
    url = f"ws://127.0.0.1:{port}{target}"
    with closing(X11Input()) as inputs, \
         closing(websocket.create_connection(url, suppress_origin=True, timeout=15)) as connection:
        inspector = Inspector(connection)

        def run(script, *args):
            return inspector.evaluate("(function () {" + script + "}).apply(null," + json.dumps(args) + ")")

        def click(selector, title=None, text=None, root=None):
            def locate():
                return run("""
                    const [selector, title, text, root] = arguments;
                    const parent = root ? document.querySelector(root) : document;
                    const element = [...(parent?.querySelectorAll(selector) ?? [])].find(el =>
                        el.getClientRects().length && !el.disabled &&
                        (title === null || el.title === title) &&
                        (text === null || el.textContent.trim() === text));
                    if (!element) return null;
                    element.scrollIntoView({block: 'nearest', inline: 'nearest'});
                    const rect = element.getBoundingClientRect();
                    const x = (Math.max(0, rect.left) + Math.min(innerWidth, rect.right)) / 2;
                    const y = (Math.max(0, rect.top) + Math.min(innerHeight, rect.bottom)) / 2;
                    if (!element.contains(document.elementFromPoint(x, y))) return null;
                    return [Math.round(x * devicePixelRatio), Math.round(y * devicePixelRatio)];
                """, selector, title, text, root)

            x, y = wait_for(locate, f"Could not find {title or text or selector}", desktop)
            frame = subprocess.check_output(["xwininfo", "-id", window], text=True, env=env, timeout=5)
            origin = dict(re.findall(r"Absolute upper-left ([XY]):\s+(-?\d+)", frame))
            inputs.click(int(origin["X"]) + x, int(origin["Y"]) + y)

        def active_is(selector, title=None, text=None):
            return run("""
                const [selector, title, text] = arguments;
                const element = document.activeElement;
                return element.matches(selector) && (title === null || element.title === title) &&
                    (text === null || element.textContent.trim() === text);
            """, selector, title, text)

        def dismiss(selector):
            wait_for(lambda: run("return document.hasFocus();"),
                     f"The WebView did not gain keyboard focus for {selector}", desktop)
            before = run("""
                const dialog = document.querySelector(arguments[0]);
                window.__modalTestKeys = [];
                window.addEventListener('keydown', (event) => {
                    const entry = {type: event.type, key: event.key, trusted: event.isTrusted};
                    window.__modalTestKeys.push(entry);
                    setTimeout(() => { entry.prevented = event.defaultPrevented; }, 0);
                }, {capture: true, once: true});
                dialog.addEventListener('cancel', (event) => {
                    window.__modalTestKeys.push({type: event.type, trusted: event.isTrusted});
                }, {once: true});
                return {focused: document.hasFocus(), active: document.activeElement?.outerHTML.slice(0, 200),
                    state: dialog.matches(':modal')};
            """, selector)
            inputs.escape()
            try:
                wait_for(lambda: run("return !document.querySelector(arguments[0]);", selector),
                         f"Escape did not dismiss {selector}", desktop)
            except ValueError:
                print({"beforeEscape": before, "afterEscape": run("""
                    return {focused: document.hasFocus(), hidden: document.hidden, events: window.__modalTestKeys};
                """)}, file=sys.stderr)
                raise
            if run("return document.hidden;"):
                raise ValueError("Dismissing a modal hid the main window")

        def appearance(selector):
            return wait_for(lambda: run("""
                const panel = document.querySelector(arguments[0]);
                if (!panel || document.documentElement.classList.contains('is-dragging')) return null;
                const rect = panel.getBoundingClientRect();
                const style = getComputedStyle(panel);
                return {width: rect.width, height: rect.height, background: style.backgroundColor,
                    borderRadius: style.borderRadius, blur: style.backdropFilter};
            """, selector), f"The appearance did not settle for {selector}", desktop)

        try:
            wait_for(lambda: run("""
                return typeof window.__TAURI_INTERNALS__?.invoke === 'function' &&
                    document.body?.classList.contains('theme-liquid-glass') &&
                    !document.body.classList.contains('dark-mode') &&
                    document.body?.innerText.includes(arguments[0]);
            """, marker), "The actual main WebView did not render the synthetic history", desktop)
        except ValueError:
            print(run("""return {url:location.href, ready:document.readyState,
                hidden:document.hidden, text:document.body?.innerText.slice(0,300)};"""), file=sys.stderr)
            raise
        click("header button", title="Clear History")
        confirm = ".modal-overlay > .confirm-dialog"
        wait_for(lambda: run("return Boolean(document.querySelector(arguments[0]));", confirm),
                 "The clear-history confirmation did not open", desktop)
        summary = {"confirmation": appearance(confirm)}
        if published:
            if run("return Boolean(document.querySelector('dialog.confirm-dialog-overlay:modal'));"):
                raise ValueError("Expected the published confirmation layout")
            click("button", text="Cancel", root=confirm)
        else:
            if not run("return Boolean(document.querySelector('dialog.confirm-dialog-overlay:modal'));"):
                raise ValueError("The clear-history confirmation did not enter the browser modal layer")
            if not active_is(".confirm-dialog button", text="Cancel"):
                raise ValueError("Clear history did not place focus on the safe action")
            dismiss("dialog.confirm-dialog-overlay")
            if not active_is("header button", title="Clear History"):
                raise ValueError("Clear history did not restore focus to its trigger")
        click("header button", title="Settings")
        click("button, .group-header", text="Data Management")
        backup = ".data-modal-overlay[open]"
        click("button", text="Export Clipboard History")
        wait_for(lambda: active_is(backup + " h2", text="Export Clipboard History"),
                 "Export did not focus its heading", desktop)
        click("label", text="Encrypted backup", root=backup)
        wait_for(lambda: run("return document.querySelectorAll('.data-modal-overlay input[type=password]').length === 2;"),
                 "The encrypted export did not show two password inputs", desktop)
        summary["encrypted_export"] = appearance(backup + " .data-modal-content")
        dismiss(backup)
        if not active_is("button", text="Export Clipboard History"):
            raise ValueError("Export did not restore focus to its trigger")

        click("button", text="Import Clipboard History")
        wait_for(lambda: active_is(backup + " h2", text="Import Clipboard History"),
                 "Import did not focus its heading", desktop)
        click("label", text="Replace (overwrite)", root=backup)
        read_opt_in = """
            const checkbox = document.querySelector('.data-modal-overlay .data-replace-confirm input');
            return checkbox ? {disabled: checkbox.disabled, checked: checkbox.checked} : null;
        """
        opt_in = wait_for(lambda: run(read_opt_in), "Replace mode did not show its confirmation", desktop)
        if opt_in != {"disabled": True, "checked": False}:
            raise ValueError(f"Unexpected overwrite body before choosing a source: {opt_in}")
        summary["overwrite_import"] = appearance(backup + " .data-modal-content")
        dismiss(backup)
        if not active_is("button", text="Import Clipboard History"):
            raise ValueError("Import did not restore focus to its trigger")
        return summary


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--published-library", action="store_true")
    parser.add_argument("--inside-private-x11", action="store_true", help=argparse.SUPPRESS)
    args = parser.parse_args()
    if args.inside_private_x11:
        args.output.mkdir()
        exercise(args.binary.resolve(strict=True), args.output.resolve(), args.published_library)
    else:
        subprocess.run(["dbus-run-session", "--", "xvfb-run", "-a", sys.executable, *sys.argv,
                        "--inside-private-x11"], check=True)
