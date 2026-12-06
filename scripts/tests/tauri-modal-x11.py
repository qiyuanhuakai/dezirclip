"""Exercise the real Tauri dialogs or history context menu in private X11.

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

    def click(self, x, y, button=1):
        if not (self.xtest.XTestFakeMotionEvent(self.display, -1, x, y, 0)
                and self.xtest.XTestFakeButtonEvent(self.display, button, 1, 0)
                and self.xtest.XTestFakeButtonEvent(self.display, button, 0, 0)):
            raise ValueError("Could not send an X11 click")
        self.x11.XSync(self.display, False)

    def key(self, keysym):
        code = self.x11.XKeysymToKeycode(self.display, keysym)
        if not (code and self.xtest.XTestFakeKeyEvent(self.display, code, 1, 0)
                and self.xtest.XTestFakeKeyEvent(self.display, code, 0, 0)):
            raise ValueError(f"Could not send X11 key {keysym:#x}")
        self.x11.XSync(self.display, False)

    def escape(self):
        self.key(0xFF1B)

    def close(self):
        self.x11.XCloseDisplay(self.display)


def exercise(binary, output, published, history_menus):
    env = profile_environment(output / "profile")
    marker = "DezirClip synthetic modal acceptance"
    cli = binary.with_name("dzc")
    subprocess.run([cli, "add", marker], env=env, check=True, stdout=subprocess.DEVNULL)
    database = Path(env["DEZIRCLIP_DB_PATH"])
    settings(database)
    with sqlite3.connect(database) as db:
        db.execute("UPDATE settings SET value='liquid-glass' WHERE key='app.theme'")
        db.execute("INSERT OR REPLACE INTO settings VALUES ('app.color_mode','light')")
        if history_menus:
            db.execute("UPDATE settings SET value='350' WHERE key='app.window_width'")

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
        summary = inspect_dialogs(port, target, window, desktop, env, marker, published, history_menus)

    with sqlite3.connect(database) as db:
        if db.execute("SELECT content FROM clipboard_history").fetchall() != [(marker,)]:
            raise ValueError("The fixture history changed during dismissal")
    with binary.open("rb") as handle:
        summary["executable_sha256"] = hashlib.file_digest(handle, "sha256").hexdigest()
    summary["published_library"] = published
    (output / "receipt.json").write_text(json.dumps(summary, indent=2) + "\n", encoding="utf8")
    print(json.dumps(summary))


def inspect_dialogs(port, target, window, desktop, env, marker, published, history_menus):
    url = f"ws://127.0.0.1:{port}{target}"
    with closing(X11Input()) as inputs, \
         closing(websocket.create_connection(url, suppress_origin=True, timeout=15)) as connection:
        inspector = Inspector(connection)

        def run(script, *args):
            return inspector.evaluate("(function () {" + script + "}).apply(null," + json.dumps(args) + ")")

        def click(selector, title=None, text=None, root=None, button=1):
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
            inputs.click(int(origin["X"]) + x, int(origin["Y"]) + y, button)

        def active_is(selector, title=None, text=None):
            return run("""
                const [selector, title, text] = arguments;
                const element = document.activeElement;
                return element.matches(selector) && (title === null || element.title === title) &&
                    (text === null || element.textContent.trim() === text);
            """, selector, title, text)

        if history_menus:
            return inspect_history_menu(run, click, active_is, inputs, desktop, marker, published)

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
        confirm = ".modal-overlay > .confirm-dialog" if published else "dialog.main-confirmation"
        wait_for(lambda: run("return Boolean(document.querySelector(arguments[0]));", confirm),
                 "The clear-history confirmation did not open", desktop)
        summary = {"confirmation": appearance(confirm)}
        if published:
            if run("return Boolean(document.querySelector('dialog.confirm-dialog-overlay:modal'));"):
                raise ValueError("Expected the published confirmation layout")
            click("button", text="Cancel", root=confirm)
        else:
            if not run("return Boolean(document.querySelector('dialog.main-confirmation:modal'));"):
                raise ValueError("The clear-history confirmation did not enter the browser modal layer")
            if not active_is(confirm + " button", text="Cancel"):
                raise ValueError("Clear history did not place focus on the safe action")
            dismiss(confirm)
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
        if not published:
            summary["tag_dialogs"] = inspect_tag_dialogs(run, click, active_is, dismiss, appearance, inputs, desktop)
        return summary


def inspect_tag_dialogs(run, click, active_is, dismiss, appearance, inputs, desktop):
    dialog = "dialog.tag-manager-dialog[open]"
    picker = "button.tag-manager-picker-trigger"
    name = "modal fixture"
    content = "modal test item"

    def type_text(text, selector, previous=""):
        for index, letter in enumerate(text, 1):
            inputs.key(ord(letter))
            wait_for(lambda: run("return document.activeElement.matches(arguments[0]) && document.activeElement.value === arguments[1];",
                                 selector, previous + text[:index]), f"The field did not receive character {index}", desktop)

    def wait_for_title(title):
        wait_for(lambda: run("""
            const panel = document.querySelector(arguments[0]);
            const title = panel && document.getElementById(panel.getAttribute('aria-labelledby'));
            return panel?.matches(':modal') && title?.textContent === arguments[1];
        """, dialog, title), f"{title} did not open with a programmatic title", desktop)

    def closed():
        return not run("return !!document.querySelector(arguments[0]);", dialog)

    click('header button[aria-label="Close"]')
    click("header button", title="Tag Manager")
    click(picker)
    click("button", title="Create tag", root=".tag-manager-picker")
    wait_for_title("Create tag")
    wait_for(lambda: active_is(dialog + " input"), "The tag name did not take initial focus", desktop)
    dismiss(dialog)
    wait_for(lambda: active_is(picker), "The dropdown did not regain focus after Escape", desktop)

    click(picker)
    click("button", title="Create tag", root=".tag-manager-picker")
    wait_for_title("Create tag")
    wait_for(lambda: active_is(dialog + " input"), "The reopened name did not take focus", desktop)
    type_text(name, dialog + " input")
    inputs.key(0xFF0D)
    wait_for(lambda: closed() and run("return document.querySelector(arguments[0])?.title === arguments[1];",
                                      picker, name), "Submitting the created tag did not select it", desktop)

    click("button", title="Add Item", root=".tag-manager-toolbar")
    wait_for_title("Add Item")
    wait_for(lambda: active_is(dialog + " textarea"), "Adding an item did not focus its textarea", desktop)
    type_text(content, dialog + " textarea")
    click("button[type=submit]", root=dialog)
    row = ".tag-history-row"
    wait_for(lambda: closed() and run("return document.querySelector(arguments[0])?.getAttribute('aria-label') === arguments[1];",
                                      row, content), "The new item did not appear in the selected tag", desktop)
    click(row + " :is(.deziro-item-card-content, .content-preview)", text=content, button=3)
    click('[data-choice="editContent"]')
    wait_for_title("Edit Item Content")
    wait_for(lambda: active_is(dialog + " textarea"), "The loaded editor did not focus its textarea", desktop)
    if run("return document.querySelector(arguments[0]).value;", dialog + " textarea") != content:
        raise ValueError("The editor loaded different text from the selected entry")
    dismiss(dialog)

    click(row + " :is(.deziro-item-card-content, .content-preview)", text=content, button=3)
    click('[data-choice="editContent"]')
    wait_for_title("Edit Item Content")
    wait_for(lambda: active_is(dialog + " textarea"), "The reopened editor did not focus its textarea", desktop)
    inputs.key(0xFF57)  # End
    suffix = " edited"
    type_text(suffix, dialog + " textarea", previous=content)
    click("button[type=submit]", root=dialog)
    wait_for(lambda: closed() and run("return document.querySelector(arguments[0])?.getAttribute('aria-label') === arguments[1];",
                                      row, content + suffix), "The edited text did not appear in the selected tag", desktop)

    wait_for(lambda: run("""
        const row = document.querySelector(arguments[0]);
        if (!row) return false;
        row.focus();
        return document.activeElement === row;
    """, row), "The test entry did not take focus", desktop)
    inputs.key(0xFFFF)  # Delete
    wait_for_title("Are you sure you want to delete this item?")
    if not run("""
        const panel = document.querySelector(arguments[0]);
        return !!document.getElementById(panel.getAttribute('aria-describedby'))?.textContent;
    """, dialog):
        raise ValueError("The confirmation did not describe the deletion")
    confirm = appearance(dialog)
    click("button[type=submit]", text="Delete", root=dialog)
    wait_for(lambda: closed() and not run("return !!document.querySelector(arguments[0]);", row),
             "The deleted synthetic item remained in the tag", desktop)
    return {"created_tag": True, "added_and_edited_item": True, "deleted_item": True,
            "cancel_restored_picker_focus": True, "confirmation": confirm}


def inspect_history_menu(run, click, active_is, inputs, desktop, marker, published):
    card = "[data-test-clipboard-item]"
    root = ".item-context-menu" if published else ".history-menu-scope .deziro-choice-popup[aria-label]"
    menu = root + '[role="menu"]'
    privacy = '[data-choice="privacy"]'
    transforms = '[data-choice="transforms"]'
    submenu = ".history-menu-scope .deziro-choice-popup[aria-labelledby]"
    click(card + " :is(.deziro-item-card-content, .content-preview)", text=marker, button=3)
    root_paint = wait_for(lambda: run("""
        const panel = document.querySelector(arguments[0]);
        if (!panel?.getClientRects().length ||
            !document.documentElement.matches('.theme-liquid-glass.light-mode:not(.is-dragging)')) return null;
        const paint = getComputedStyle(panel);
        return { background: paint.backgroundColor, tint: paint.backgroundImage, border: paint.borderRadius,
                 shadow: paint.boxShadow, blur: paint.backdropFilter || paint.webkitBackdropFilter,
                 can_blur: CSS.supports('backdrop-filter', 'blur(1px)') || CSS.supports('-webkit-backdrop-filter', 'blur(1px)'),
                 reduced_transparency: matchMedia('(prefers-reduced-transparency: reduce)').matches,
                 theme: document.documentElement.className };
    """, root), "The history menu did not open after a physical right-click", desktop)
    if published:
        return {"root_paint": root_paint}

    if root_paint["can_blur"] and not root_paint["reduced_transparency"]:
        if not root_paint["tint"].startswith("linear-gradient(") or root_paint["blur"] in ("", "none"):
            raise ValueError(f"The Liquid Glass menu lost its tint or backdrop blur: {root_paint}")

    if not run("""
        return document.querySelector(arguments[0])?.closest('.history-menu-scope')?.parentElement
            ?.matches('.history-list-container > [data-deziro-overlay-host]') === true;
    """, menu):
        raise ValueError("The history menu opened outside the history overlay host")

    wait_for(lambda: run("return document.hasFocus();"), "The history menu did not gain WebView focus", desktop)
    wait_for(lambda: active_is(menu + ' [data-choice="copy"]'),
             "The initial history menu item did not take focus", desktop)

    def open_branch(branch, name):
        wait_for(lambda: active_is(menu + " " + branch), name + " did not take focus", desktop)
        inputs.key(0xFF53)  # Right
        geometry = wait_for(lambda: run("""
            const parent = document.querySelector(arguments[0]);
            const child = parent?.querySelector(arguments[1]);
            if (!child?.matches(':popover-open') || !child.contains(document.activeElement)) return null;
            const bounds = panel => {
                const {left, right, top, bottom, width} = panel.getBoundingClientRect();
                return {left, right, top, bottom, width};
            };
            return { parent: bounds(parent), child: bounds(child), viewport: [innerWidth, innerHeight],
                     first: document.activeElement.dataset.choice };
        """, menu, submenu), name + " did not open into a focused submenu", desktop)
        parent, child = geometry["parent"], geometry["child"]
        width, height = geometry["viewport"]
        if (child["width"] < min(150, (width - 20) / 2) or
                (child["left"] < parent["right"] and child["right"] > parent["left"]) or
                not (0 <= child["left"] < child["right"] <= width and 0 <= child["top"] < child["bottom"] <= height)):
            raise ValueError(f"{name} did not open adjacent and inside the window: {geometry}")
        inputs.escape()
        wait_for(lambda: active_is(menu + " " + branch) and
                 run("return !document.querySelector(arguments[0]);", submenu),
                 "Escape did not return focus from " + name, desktop)
        return geometry

    inputs.key(0xFF57)  # End
    privacy_result = open_branch(privacy, "Privacy management")
    inputs.key(0xFF52)  # Up
    transform_result = open_branch(transforms, "Text transformations")
    inputs.escape()
    wait_for(lambda: active_is(card) and run("return !document.querySelector(arguments[0]);", menu),
             "Escape did not return focus to the card", desktop)

    click(card + " :is(.deziro-item-card-content, .content-preview)", text=marker, button=3)
    click(menu + ' [data-choice="qrCode"]')
    wait_for(lambda: run("""
        const image = document.querySelector('dialog[open] :is(.qr-dialog, .qr-panel-content) img');
        return image?.complete && image.naturalWidth > 0;
    """), "The physical QR menu action did not render its result", desktop)
    return {"root_paint": root_paint, "privacy": privacy_result, "transforms": transform_result,
            "history_overlay_host": True, "escape_restored_card": True, "qr_rendered": True}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--published-library", action="store_true")
    parser.add_argument("--history-menus", action="store_true")
    parser.add_argument("--inside-private-x11", action="store_true", help=argparse.SUPPRESS)
    args = parser.parse_args()
    if args.inside_private_x11:
        args.output.mkdir()
        exercise(args.binary.resolve(strict=True), args.output.resolve(), args.published_library, args.history_menus)
    else:
        subprocess.run(["dbus-run-session", "--", "xvfb-run", "-a", sys.executable, *sys.argv,
                        "--inside-private-x11"], check=True)
