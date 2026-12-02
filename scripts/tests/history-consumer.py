"""Build and run the standalone history consumers against an isolated real Service."""

import argparse
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile


ROOT = Path(__file__).resolve().parents[2]
FIXTURE = Path(__file__).with_name("fixtures") / "history-consumer"


def build_consumer(directory, canvas):
    frontend = ROOT / "frontends" / "dzc-surface"
    sdk = ROOT / "clients" / "go"
    toolchain = next(line for line in (frontend / "go.mod").read_text().splitlines() if line.startswith("go "))
    for source in FIXTURE.glob("*.go"):
        shutil.copyfile(source, directory / source.name)
    go_mod = f"""module dezirclip-history-consumer-fixture

{toolchain}

require github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface v0.0.0

replace github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface => {json.dumps(frontend.as_posix())}
replace github.com/qiyuanhuakai/dezirclip/clients/go => {json.dumps(sdk.as_posix())}
"""
    (directory / "go.mod").write_text(go_mod, encoding="utf-8")
    environment = {**os.environ, "CGO_ENABLED": "0", "GOWORK": "off"}
    binary = directory / ("history-consumer.exe" if os.name == "nt" else "history-consumer")
    if canvas:
        subprocess.run(["node", FIXTURE / "build-canvas.mjs", frontend, directory, binary],
                       env=environment, check=True, timeout=120)
    else:
        subprocess.run(["go", "build", "-mod=mod", "-o", binary, "."], cwd=directory,
                       env=environment, check=True, timeout=120)
        dependencies = subprocess.check_output(["go", "list", "-deps", "-mod=mod", "."], cwd=directory,
                                               env=environment, text=True, timeout=30).splitlines()
        gui = re.compile(r"mygo|deziro-ui|fyne|moego", re.IGNORECASE)
        if any(gui.search(package) for package in dependencies):
            raise RuntimeError("The headless history consumer depends on a toolkit")
        print(f"Independent Go module imported the history, editor, QR, OCR and Quick Paste controllers, with {len(dependencies)} toolkit-free dependencies",
              flush=True)
    return binary


def run_fixture(directory, source, canvas):
    binary = build_consumer(directory, canvas)
    suffix = ".exe" if os.name == "nt" else ""
    cli = directory / f"dzc{suffix}"
    for name in (cli.name, f"dzc-service{suffix}"):
        provider = (source / name).resolve(strict=True)
        try:
            os.link(provider, directory / name)
        except OSError:
            shutil.copy2(provider, directory / name)

    data = directory / "profile"
    data.mkdir()
    version = json.loads((ROOT / "package.json").read_text(encoding="utf-8"))["version"]
    environment = {**os.environ, "DEZIRCLIP_DB_PATH": str(data / "history.db"), "DZC_HISTORY_FIXTURE_VERSION": version}
    if os.name != "nt":
        runtime = directory / "run"
        runtime.mkdir(mode=0o700)
        environment.update(HOME=str(data), XDG_CONFIG_HOME=str(data / "config"), XDG_DATA_HOME=str(data / "data"),
                           XDG_CACHE_HOME=str(data / "cache"), XDG_RUNTIME_DIR=str(runtime))
        for variable in ("DISPLAY", "WAYLAND_DISPLAY", "WAYLAND_SOCKET", "DBUS_SESSION_BUS_ADDRESS", "AT_SPI_BUS_ADDRESS"):
            environment.pop(variable, None)

    if canvas:
        subprocess.run(["xvfb-run", "-a", "dbus-run-session", "--", "/usr/bin/python3",
                        FIXTURE / "x11.py", binary], env=environment, cwd=directory, check=True, timeout=65)
        return

    def command(*args):
        return subprocess.run([cli, *args], env=environment, cwd=directory, check=True, capture_output=True, timeout=30)

    try:
        command("service", "start", "--no-capture")
        for index in range(43):
            command("add", f"History consumer fixture {index:02d}")

        environment["DZC_HISTORY_FIXTURE_OCR"] = str(ROOT / "frontends/dzc-surface/cmd/dzc-desktop/testdata/ocr-clipboard.png")
        subprocess.run([binary], env=environment, cwd=directory, check=True, timeout=35)
    except subprocess.CalledProcessError as error:
        if error.stderr:
            print(error.stderr.decode(errors="replace"), flush=True)
        raise
    finally:
        command("service", "stop")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--desktop-dir", type=Path, required=True, help="Directory containing matching CLI and Service binaries")
    parser.add_argument("--canvas", action="store_true", help="Run the optional real X11 self-drawn view acceptance")
    options = parser.parse_args()
    if options.canvas and (os.name == "nt" or not shutil.which("xvfb-run")):
        parser.error("The canvas acceptance requires Linux with Xvfb")
    # Local Unix socket paths have a small byte limit.
    with tempfile.TemporaryDirectory(prefix="dzch-", dir=None if os.name == "nt" else "/tmp") as scratch:
        run_fixture(Path(scratch), options.desktop_dir.resolve(), options.canvas)
