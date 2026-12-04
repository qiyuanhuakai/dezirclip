"""Measure retained history objects in an isolated Linux Tauri release WebView.

Requires WebKitGTK's loopback inspector, python3-websocket, Openbox, Xvfb and
dbus-run-session. Use the exact release executable and a sibling synthetic
fixture CLI. The driver launches a private display and profile, seeds only
that database, and advances the production virtual list to each checkpoint.
"""

import argparse
from collections import defaultdict
from contextlib import closing
import hashlib
import json
import os
from pathlib import Path
import re
import socket
import sqlite3
import subprocess
import sys
from urllib.request import urlopen

import websocket

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from release_linux_runtime import owned_process, profile_environment, settings, wait_for


LABEL = "DezirClipR8HeapRow "
ROOT = "__dezirclipR8Heap"
ARRAYS = ("items", "data", "filteredHistory", "unpinnedItems")
PAGE_SIZE = 120
INSPECT_ROWS = r"""(retain => {
    const list = document.querySelector('[data-testid="virtuoso-item-list"]');
    const scroller = document.querySelector('[data-testid="virtuoso-scroller"]');
    if (!list || !scroller || typeof window.__TAURI_INTERNALS__?.invoke !== 'function') return null;
    const react = Object.keys(list).find(key => key.startsWith('__reactFiber$'));
    if (!react) return null;
    const fields = ['items', 'data', 'filteredHistory', 'unpinnedItems'];
    const arrays = Object.create(null);
    const rowArray = rows => Array.isArray(rows) && rows.length && typeof rows[0]?.id === 'number';
    let history;
    let snapshot;
    for (let fiber = list[react]; fiber; fiber = fiber.return) {
        // A DOM fiber may still refer to the alternate tree after a commit.
        let top = fiber;
        while (top.return) top = top.return;
        if (top.stateNode?.current !== top && fiber.alternate) {
            top = fiber.alternate;
            while (top.return) top = top.return;
            if (top.stateNode?.current === top) fiber = fiber.alternate;
        }
        for (const key of fields) {
            const value = fiber.memoizedProps?.[key];
            if (!arrays[key] && rowArray(value)) arrays[key] = value;
        }
        for (let hook = fiber.memoizedState; hook && typeof hook === 'object'; hook = hook.next) {
            const state = hook.memoizedState;
            if (rowArray(state)) history ??= state;
            else if (rowArray(state?.rows) && 'offset' in state && 'appending' in state) {
                history = state.rows;
                snapshot = state;
            }
        }
    }
    if (!fields.every(key => arrays[key]) || !history) return null;
    arrays.history = history;
    if (snapshot) arrays.snapshot = snapshot;
    const count = arrays.items.length;
    if ([...fields, 'history'].some(key => arrays[key].length !== count)) return null;
    if (retain) {
        const first = arrays.items[0].id;
        if (![...fields, 'history'].every(key => arrays[key].every((row, i) => row.id === first - i))) {
            throw new Error('History rows have a duplicate, gap, or unexpected order');
        }
        window.__dezirclipR8Heap = arrays;
    }
    return {count, first: arrays.items[0].id, last: arrays.items.at(-1).id, snapshot: Boolean(snapshot)};
})(RETAIN)"""


class Inspector:
    def __init__(self, connection):
        self.connection = connection
        self.sequence = 0
        while True:
            event = json.loads(connection.recv())
            if event.get("method") == "Target.targetCreated":
                target = event["params"]["targetInfo"]
                if target["type"] == "page" and not target.get("isProvisional"):
                    self.target = target["targetId"]
                    break

    def call(self, method, **params):
        self.sequence += 1
        number = self.sequence
        command = {"id": number, "method": method, "params": params}
        self.connection.send(json.dumps({
            "id": -number, "method": "Target.sendMessageToTarget",
            "params": {"targetId": self.target, "message": json.dumps(command)},
        }))
        while True:
            event = json.loads(self.connection.recv())
            if event.get("id") == -number and "error" in event:
                raise RuntimeError(event["error"])
            if event.get("method") != "Target.dispatchMessageFromTarget" or event["params"]["targetId"] != self.target:
                continue
            message = json.loads(event["params"]["message"])
            if message.get("id") == number:
                if "error" in message:
                    raise RuntimeError(message["error"])
                return message["result"]

    def evaluate(self, expression):
        result = self.call("Runtime.evaluate", expression=expression, returnByValue=True)
        if result.get("wasThrown"):
            raise RuntimeError(result["result"])
        return result["result"].get("value")


def seed(database, cli, env, count):
    entries = []
    for number in range(1, count + 1):
        content = LABEL + f"{number:04d}"
        timestamp = 1796370000000 + number * 1000
        entries.append({
            "id": number, "content_type": "text", "content": content, "preview": content,
            "source_app": "Synthetic R8 history fixture", "created_at": timestamp, "updated_at": timestamp,
            "use_count": 0, "is_pinned": False, "pinned_order": 0, "tags": [], "kinds": ["text"],
        })
    fixture = json.dumps({
        "version": "dezirclip-export-v2", "exported_at": 1796375000, "entries": entries,
    }).encode()
    backup = Path(env["HOME"]) / "synthetic-history.json"
    backup.write_bytes(fixture)
    subprocess.run([cli, "import", backup], check=True, env=env, timeout=90)
    settings(database)
    with closing(sqlite3.connect(database)) as db, db:
        inserted = db.execute("SELECT id, content FROM clipboard_history ORDER BY id").fetchall()
        if inserted != [(entry["id"], entry["content"]) for entry in entries]:
            raise ValueError("The benchmark profile did not contain precisely the fixture's input records")
        db.execute("INSERT OR REPLACE INTO settings(key,value) VALUES ('app.persistent','true'),"
                   "('app.persistent_limit_enabled','false'),('app.show_search_box','true')")
    return hashlib.sha256(fixture).hexdigest()


def rows_in_heap(raw, count, with_snapshot):
    heap = json.loads(raw)
    if heap["version"] != 3 or heap["type"] != "Inspector":
        raise ValueError(f"Unexpected WebKit heap schema {heap['version']} / {heap['type']}")
    if len(heap["nodes"]) % 4 or len(heap["edges"]) % 4:
        raise ValueError("Incomplete node or edge record")
    nodes = {i: (size, heap["nodeClassNames"][kind])
             for i, size, kind, _ in zip(*[iter(heap["nodes"])] * 4)}
    properties = defaultdict(dict)
    subscripts = defaultdict(dict)
    for origin, target, kind, detail in zip(*[iter(heap["edges"])] * 4):
        edge = heap["edgeTypes"][kind]
        if edge == "Property":
            properties[origin][heap["edgeNames"][detail]] = target
        elif edge == "Index":
            subscripts[origin][detail] = target
    roots = {values[ROOT] for values in properties.values() if ROOT in values}
    if len(roots) != 1:
        raise ValueError(f"Expected precisely one captured history root, got {roots}")
    labels = properties[roots.pop()]
    names = (*ARRAYS, "history")
    if not set(names) <= labels.keys() or ("snapshot" in labels) != with_snapshot:
        raise ValueError("Heap roots differ from the rendered view")
    aliases = defaultdict(list)
    all_rows = set()
    for name in names:
        key = labels[name]
        members = subscripts[key]
        if nodes[key][1] != "Array" or set(members) != set(range(count)):
            raise ValueError(f"{name} is missing indexed history references")
        all_rows.update(members.values())
        aliases[key].append(name)
    if with_snapshot and properties[labels["snapshot"]].get("rows") != labels["history"]:
        raise ValueError("Controller snapshot missed the observed history array")
    if any(nodes[row][1] != "Object" or "preview" not in properties[row] for row in all_rows):
        raise ValueError("The captured array contained a non-history object")
    return {
        "arrays": [{"roles": roles, "object_bytes": nodes[key][0], "indexed_rows": len(subscripts[key])}
                   for key, roles in aliases.items()],
        "row_objects": len(all_rows),
        "row_object_bytes": sum(nodes[key][0] for key in all_rows),
        "snapshot_object_bytes": nodes[labels["snapshot"]][0] if with_snapshot else 0,
    }


def target_path(port):
    try:
        with urlopen(f"http://127.0.0.1:{port}/", timeout=1) as response:
            targets = re.findall(r"/socket/\d+/\d+/WebPage", response.read().decode())
    except OSError:
        return None
    if len(set(targets)) > 1:
        raise ValueError("More than one WebKit page in fresh benchmark window")
    return targets[0] if targets else None


def capture(output, binary, checkpoints, expects_snapshot, identity):
    env = profile_environment(output / "profile")
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        port = listener.getsockname()[1]
    env.update(WEBKIT_INSPECTOR_HTTP_SERVER=f"127.0.0.1:{port}", WEBKIT_DISABLE_DMABUF_RENDERER="1", GDK_BACKEND="x11")
    total = checkpoints[-1]
    fixture = seed(Path(env["DEZIRCLIP_DB_PATH"]), binary.with_name("dzc"), env, total)
    samples = []
    with owned_process(["openbox", "--sm-disable"], output / "openbox.log", env), \
         owned_process([binary], output / "desktop.log", env) as app:
        target = wait_for(lambda: target_path(port), "The release WebView inspector did not connect", app)
        with closing(websocket.create_connection(f"ws://127.0.0.1:{port}{target}", suppress_origin=True, timeout=20)) as sock:
            inspector = Inspector(sock)
            def read():
                return inspector.evaluate(INSPECT_ROWS.replace("RETAIN", "false"))

            state = wait_for(read, "The main virtual list did not mount", app)
            wait_for(lambda: inspector.evaluate(
                f"document.querySelector('[data-testid=virtuoso-item-list]').innerText.includes({json.dumps(LABEL + f'{total:04d}')})"
            ), "The newest synthetic text did not render", app)
            for count in checkpoints:
                while state["count"] < count:
                    next_count = min(total, state["count"] + PAGE_SIZE)
                    inspector.evaluate("""(() => {
                        const view = document.querySelector('[data-testid="virtuoso-scroller"]');
                        view.scrollTop = view.scrollHeight;
                    })()""")
                    def progress():
                        result = read()
                        return result if result and result["count"] >= next_count else None
                    state = wait_for(progress, f"The next history page did not reach {next_count} rows", app, seconds=20)
                if state["count"] != count or state["first"] != total or state["last"] != total - count + 1:
                    raise ValueError(f"History rows differ from the fixture at {count}: {state}")
                state = inspector.evaluate(INSPECT_ROWS.replace("RETAIN", "true"))
                if state["count"] != count or state["snapshot"] != expects_snapshot:
                    raise ValueError(f"History changed during capture: {state}")
                raw = inspector.call("Heap.snapshot")["snapshotData"]
                (output / f"heap-{count}.json").write_text(raw, encoding="utf8")
                inspector.evaluate("delete window.__dezirclipR8Heap")
                if read() != state:
                    raise ValueError("The history view changed while the heap was being collected")
                sample = {"rows": count, **rows_in_heap(raw, count, expects_snapshot)}
                samples.append(sample)
                print(json.dumps(sample), flush=True)
    report = {"identity": identity, "fixture_sha256": fixture, "samples": samples}
    (output / "report.json").write_text(json.dumps(report, indent=2) + "\n", encoding="utf8")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("builds", type=Path, help="JSON map from role to source_revision and sha256")
    parser.add_argument("role", choices=("baseline", "candidate"))
    parser.add_argument("output", type=Path)
    parser.add_argument("--checkpoints", default="120,480,1200")
    parser.add_argument("--inside-private-x11", action="store_true", help=argparse.SUPPRESS)
    args = parser.parse_args()
    checkpoints = list(map(int, args.checkpoints.split(",")))
    if (not checkpoints or checkpoints != sorted(set(checkpoints)) or
            any(not PAGE_SIZE <= n <= 4080 or n % PAGE_SIZE for n in checkpoints)):
        parser.error("Checkpoints must be increasing multiples of 120 from 120 through 4080")
    if args.inside_private_x11:
        binary = args.binary.resolve(strict=True)
        identity = json.loads(args.builds.read_text())[args.role]
        with binary.open("rb") as handle:
            if hashlib.file_digest(handle, "sha256").hexdigest() != identity["sha256"]:
                raise ValueError("The tested release binary differs from the build manifest")
        args.output.mkdir()
        capture(args.output.resolve(), binary, checkpoints, args.role == "candidate", identity)
    else:
        subprocess.run(["dbus-run-session", "--", "xvfb-run", "-a", sys.executable, *sys.argv,
                        "--inside-private-x11"], check=True)
