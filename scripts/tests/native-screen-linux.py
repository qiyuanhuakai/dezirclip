"""Verify Linux screenshot adapters with private X11 and D-Bus sessions."""
import argparse
import json
import os
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

X11_TEST = "screenshot::x11::tests::native_x11_capture_matches_root_pixels"
PORTAL_NAME = "org.freedesktop.portal.Desktop"


def artifact(messages):
    candidates = set()
    for line in messages:
        try:
            record = json.loads(line)
        except ValueError:
            continue
        if (record.get("reason") == "compiler-artifact" and record.get("target", {}).get("name") == "dzc_platform"
                and record.get("profile", {}).get("test") and record.get("executable")):
            candidates.add(Path(record["executable"]).resolve(strict=True))
    if len(candidates) != 1:
        raise RuntimeError(f"Expected one exact dzc_platform test executable, found {len(candidates)}")
    return candidates.pop()


def verify_x11(binary):
    env = dict(os.environ, DEZIRCLIP_RUN_SCREENSHOT_SMOKE_TESTS="1", XDG_SESSION_TYPE="x11")
    env.pop("WAYLAND_DISPLAY", None)
    env.pop("WAYLAND_SOCKET", None)
    for depth in (16, 24, 30):
        result = subprocess.run(
            ["xvfb-run", "-a", "-s", f"-screen 0 640x480x{depth}", binary, "--exact", X11_TEST, "--nocapture"],
            env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, encoding="utf-8", timeout=20,
        )
        print(f"X11 screenshot at {depth}-bit depth\n{result.stdout}", end="", flush=True)
        if (result.returncode != 0 or "test result: ok. 1 passed; 0 failed; 0 ignored;" not in result.stdout
                or f"Verified X11 full, region and frozen capture at root depth {depth}" not in result.stdout):
            raise RuntimeError(f"Missing successful X11 capture at depth {depth}")


def verify_portal(dzc):
    with TemporaryDirectory(prefix="dzc-screen-bus-", dir="/tmp") as directory:
        root = Path(directory)
        services, config, runtime = root / "services", root / "session.conf", root / "runtime"
        services.mkdir()
        runtime.mkdir(mode=0o700)
        marker = root / "portal-started"
        config.write_text(f"""<busconfig>
          <type>session</type><listen>unix:tmpdir={root}</listen><auth>EXTERNAL</auth>
          <servicedir>{services}</servicedir>
          <policy context="default"><allow send_destination="*"/><allow receive_sender="*"/><allow own="*"/></policy>
        </busconfig>""", encoding="utf-8")
        env = dict(os.environ, XDG_SESSION_TYPE="wayland", XDG_RUNTIME_DIR=str(runtime), WAYLAND_DISPLAY="private-wayland")
        for variable in ("DISPLAY", "WAYLAND_SOCKET", "DBUS_SESSION_BUS_ADDRESS", "DBUS_STARTER_ADDRESS"):
            env.pop(variable, None)

        for installed in (False, True):
            if installed:
                (services / f"{PORTAL_NAME}.service").write_text(
                    f"[D-BUS Service]\nName={PORTAL_NAME}\nExec=/usr/bin/touch {marker}\n", encoding="utf-8",
                )
            output = subprocess.check_output(
                ["dbus-run-session", f"--config-file={config}", "--", dzc, "capabilities", "--json"], env=env, timeout=12,
            )
            report = json.loads(output)
            evidence = report["window_interactions"]
            reason = "backend_unavailable" if installed else "extension_unavailable"
            if (not report["native_wayland"] or evidence["screenshot_requestable"] != installed
                    or evidence["screenshot"]["availability"] != {"status": "unsupported", "reason": reason}
                    or marker.exists()):
                raise RuntimeError(f"Screenshot probe incorrectly reported or started the private portal: {evidence}")
            print(f"Wayland portal metadata stayed passive with portal {'startable' if installed else 'absent'}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dzc", required=True, type=Path)
    parser.add_argument("--portal-only", action="store_true")
    args = parser.parse_args()
    if not args.portal_only:
        verify_x11(artifact(sys.stdin))
    verify_portal(args.dzc.resolve(strict=True))
