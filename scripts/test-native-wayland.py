#!/usr/bin/env python3
"""Private native Wayland protocol matrix. Default is read-only preparation."""
import argparse
from datetime import datetime, timezone
import hashlib
import json
import os
from pathlib import Path
import select
import shutil
import struct
import subprocess
import sys
import time
import zlib

MARKER = "private synthetic clipboard only\n"
PRIVATE_RUNTIME_PARENT = Path("/tmp")
TESTS = [
    "wayland::tests::isolated_compositor_clipboard_lifecycle",
    "wayland::tests::isolated_uri_offer_falls_back_to_text_unless_local_files_exist",
    "runtime::tests::isolated_wayland_ports_owned_lifecycle_and_core_preflight",
]
NEGATIVE = "wayland::tests::isolated_negative_capabilities_fail_closed_without_x11_fallback"
DISCONNECT = "wayland::tests::isolated_disconnect_joins_owner_and_subscription"


def digest(path):
    value = hashlib.sha256()
    with Path(path).open("rb") as source:
        for block in iter(lambda: source.read(1024 * 1024), b""):
            value.update(block)
    return value.hexdigest()


def save(path, value):
    Path(path).write_text(json.dumps(value, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


def run_logged(root, label, command, env, payload=None, timeout=35, cases=None):
    """Retain partial output and the attempted command even when run times out."""
    root = Path(root)
    record = {"label": label, "command": command, "timeout_seconds": timeout}
    try:
        result = subprocess.run(command, env=env, input=payload, capture_output=True, timeout=timeout)
        stdout, stderr = result.stdout, result.stderr
        record.update(status="completed", exit_code=result.returncode)
    except subprocess.TimeoutExpired as error:
        stdout, stderr = error.stdout, error.stderr
        record.update(status="timeout", exit_code=None, error_type=type(error).__name__)
        raise
    finally:
        if "stdout" in locals():
            def output_bytes(value):
                return value.encode("utf-8") if isinstance(value, str) else value or b""
            (root / (label + ".stdout.log")).write_bytes(output_bytes(stdout))
            (root / (label + ".stderr.log")).write_bytes(output_bytes(stderr))
            save(root / (label + ".result.json"), record)
            if cases is not None:
                cases.append(record)
    return result


def checked_file(value):
    path = Path(value).resolve(strict=True)
    if not path.is_file():
        raise ValueError("expected a regular input file")
    return path


def private_libraries(value):
    prefix = Path(value).resolve(strict=True)
    if (prefix.parent != PRIVATE_RUNTIME_PARENT or not prefix.name.startswith("dezirclip-")
            or not (prefix / "lib").is_dir()
            or (prefix / "dezirclip-isolated-compositor-prefix").is_symlink()
            or (prefix / "dezirclip-isolated-compositor-prefix").read_text() != MARKER):
        raise ValueError("only a marked private /tmp/dezirclip-* compositor prefix may be mounted")
    files = {}
    for path in sorted(prefix.rglob("*")):
        # rglob does not descend through directory symlinks. Check links before
        # filtering regular files so neither escape nor hidden input is skipped.
        resolved = path.resolve(strict=True)
        if not resolved.is_relative_to(prefix):
            raise ValueError("private runtime symlink escapes its prefix")
        if path.is_symlink() and resolved.is_dir():
            raise ValueError("private runtime directory symlinks are not supported")
        if path.is_file():
            files["runtime/" + str(path.relative_to(prefix))] = {
                "path": str(path), "resolved_path": str(resolved), "sha256": digest(resolved),
                "symlink_target": os.readlink(path) if path.is_symlink() else None,
            }
    return prefix, files


def stop_owned(process):
    if process is not None and process.poll() is None:
        process.terminate()
        try:
            process.wait(timeout=5)
        except subprocess.TimeoutExpired:
            process.kill()
            process.wait(timeout=5)


def run_disconnect(root, runtime, command, compositor, env, cases, timeout=15, ready_timeout=15):
    """Keep the disconnect attempt and partial streams for every terminal path."""
    root, runtime = Path(root), Path(runtime)
    record = {"label": "disconnect", "command": command, "timeout_seconds": timeout,
              "ready_timeout_seconds": ready_timeout, "phase": "start"}
    process = None
    with (root / "disconnect.stdout.log").open("wb") as out, (root / "disconnect.stderr.log").open("wb") as err:
        try:
            process = subprocess.Popen(command, env=env, stdout=out, stderr=err)
            record.update(pid=process.pid, phase="readiness")
            deadline = time.monotonic() + ready_timeout
            while not (runtime / "disconnect-ready").is_file():
                if process.poll() is not None:
                    raise RuntimeError("disconnect test exited without private owner readiness")
                if time.monotonic() >= deadline:
                    raise subprocess.TimeoutExpired(command, ready_timeout)
                time.sleep(.01)
            record["phase"] = "compositor_stop"
            stop_owned(compositor)
            record["phase"] = "disconnect_wait"
            code = process.wait(timeout=timeout)
            record.update(status="completed", exit_code=code)
            if code != 0:
                raise RuntimeError("disconnect cleanup failed")
        except subprocess.TimeoutExpired as error:
            record.update(status="timeout", exit_code=None, error_type=type(error).__name__,
                          expired_timeout_seconds=error.timeout)
            raise
        except BaseException as error:
            record.update(status="failed", exit_code=process.poll() if process else None,
                          error_type=type(error).__name__, error=str(error))
            raise
        finally:
            try:
                stop_owned(process)
            except BaseException as error:
                record.update(cleanup_error=repr(error), status="failed")
                raise
            finally:
                record["final_exit_code"] = process.poll() if process else None
                # Streams already write directly to disk; flush before the case receipt.
                out.flush()
                err.flush()
                save(root / "disconnect.result.json", record)
                cases.append(record)
def require_focused_editor_results(desktops):
    for edition in ("dezirclip", "dzc-desktop"):
        result = desktops.get(edition, {})
        for case in ("sequential_paste_into_focused_editor", "history_paste_into_focused_editor"):
            if result.get(case) != "passed":
                raise RuntimeError(f"{edition} must pass {case}")


def verify_desktop_startup(root, run, desktop_command, env, require_layer_shell):
    # Keep cold launches on separate accessibility buses. A dead renderer's
    # registry entries can mask the next app. Resident operations stay together.
    deadline = time.monotonic() + (150 if require_layer_shell else 95)
    launchers = {"search": "system_search_launcher"}
    if require_layer_shell:
        launchers.update(privacy="system_privacy_launcher", settings="system_settings_launcher",
                         ring="quick_ring_docking")

    def launch(edition, case):
        label = f"desktop-startup-{edition}-{case}"
        # The independent editor and sequential paste run in their own
        # session. Do not starve them after ten successful cold launches.
        remaining = 30 if case == "sequence" else deadline - time.monotonic()
        if remaining <= 0:
            raise RuntimeError(f"Desktop startup timed out before {label}")
        run(label, [*desktop_command, "--startup", edition, case], env, timeout=remaining)
        return json.loads((root / (label + ".json")).read_text())

    results = {}
    for edition in ("dezirclip", "dzc-desktop"):
        desktop = launch(edition, "history")
        for case, key in launchers.items():
            desktop[key] = launch(edition, case)
        if edition == "dzc-desktop" and (root / "wtype").is_file():
            desktop.update(launch(edition, "sequence"))
        results[edition] = desktop
    save(root / "desktop-startup.json", results)
    return results


def verify_profile_migrations(root, run, desktop_command, env):
    # A renderer restart may leave defunct objects in the AT-SPI registry.
    # Both editions must exercise their own full restart on a fresh bus.
    results = {}
    for edition in ("dezirclip", "dzc-desktop"):
        label = "profile-migration-" + edition
        run(label, [*desktop_command, "--profile-migration", edition], env, timeout=55)
        results[edition] = json.loads((root / (label + ".json")).read_text())
        if results[edition] != {"backup_picker_cancel": True, "profile_restart": True}:
            raise RuntimeError(f"{edition} must cancel the native backup picker and restart on a migrated profile")
    save(root / "profile-migration.json", results)
    return results


def inside():
    root = Path("/fixture")
    runtime = root / "runtime"
    assert runtime.joinpath("dezirclip-isolated-wayland-fixture").read_text() == MARKER
    assert "DISPLAY" not in os.environ and "DBUS_SESSION_BUS_ADDRESS" not in os.environ
    assert os.environ["HOME"] == "/home/fixture"
    config = json.loads((root / "plan.json").read_text())
    report = {"status": "running", "started_at": datetime.now(timezone.utc).isoformat(), "functional_only": True, "cases": [],
              "scope": "private user/PID/network/IPC/UTS namespaces; no host clipboard or database"}
    compositor = None
    compositor_log = (root / "compositor.log").open("wb")

    def run(label, command, env, payload=None, timeout=35):
        result = run_logged(root, label, command, env, payload, timeout, report["cases"])
        if result.returncode:
            raise RuntimeError(label + " failed; raw logs retained")
        return result.stdout

    def test(label, name, env):
        output = run(label, ["/fixture/platform-tests", "--ignored", "--exact", name, "--nocapture"], env)
        if b"test result: ok. 1 passed; 0 failed; 0 ignored;" not in output:
            raise RuntimeError(label + " did not execute its selected native test")
        return output

    def verify_capabilities(env):
        capabilities = json.loads(run("cli-capabilities", ["/fixture/dzc", "capabilities", "--json"], env))
        assert capabilities["native_wayland"] and capabilities["read"]["availability"]["status"] == "available"
        assert capabilities["wayland"]["connection"]["protocol"] == config["expected_protocol"]
        assert capabilities["auto_paste"]["availability"] == {"status": "unsupported", "reason": "adapter_unavailable"}
        assert capabilities["resolve_source"]["availability"] == {"status": "unsupported", "reason": "protocol_limit"}
        report["capabilities"] = capabilities

    try:
        report["compositor_version"] = subprocess.check_output(["/fixture/compositor", "--version"], text=True).strip()
        compositor = subprocess.Popen(["/fixture/compositor", "--unsupported-gpu", "-d", "-c", "/fixture/sway.conf"], stdout=compositor_log, stderr=subprocess.STDOUT)
        deadline = time.monotonic() + 20
        while time.monotonic() < deadline:
            sockets = [path for path in runtime.glob("wayland-*") if path.is_socket()]
            ipc = [path for path in runtime.glob("sway-ipc.*.sock") if path.is_socket()]
            if sockets and ipc:
                try:
                    ready = subprocess.run(["/fixture/swaymsg", "-s", str(ipc[0]), "-t", "get_version"],
                                           capture_output=True, timeout=min(2, max(.01, deadline - time.monotonic())))
                except subprocess.TimeoutExpired:
                    ready = None
                if ready is not None and ready.returncode == 0:
                    (root / "compositor-ready.json").write_bytes(ready.stdout)
                    break
            if compositor.poll() is not None:
                raise RuntimeError("private compositor exited before readiness")
            time.sleep(.05)
        else:
            raise RuntimeError("private compositor readiness timed out")
        env = dict(os.environ, WAYLAND_DISPLAY=sockets[0].name, SWAYSOCK=str(ipc[0]))
        if config["desktop_only"]:
            verify_capabilities(env)
        if config["desktop_startup"]:
            desktop_command = ["/usr/bin/dbus-run-session", "--", "/usr/bin/python3", "/fixture/desktop-startup.py"]
            report["desktop_startup"] = verify_desktop_startup(
                root, run, desktop_command, env, config["require_layer_shell"])
            if config["require_layer_shell"]:
                require_focused_editor_results(report["desktop_startup"])
                for edition in ("dezirclip", "dzc-desktop"):
                    desktop = report["desktop_startup"][edition]
                    if desktop.get("tag_copy_without_target") != "passed":
                        raise RuntimeError(f"{edition} must open the first tag and copy the selected tagged row")
                    shortcuts = desktop.get("system_search_launcher", {})
                    if any(shortcuts.get(key) != "passed" for key in ("portal_search", "portal_history_with_legacy_mouse")):
                        raise RuntimeError(f"{edition} must verify keypad and context menu portal shortcuts")
                    if desktop.get("system_privacy_launcher") != {"cold_start": True, "resident_toggle": True,
                            "kept_window_hidden": True, "saved_x11_chord_preserved": True,
                            "portal": {"toggled_when_hidden": True, "recorded_replacement": True, "cleared": True}}:
                        raise RuntimeError(f"{edition} must verify the hidden privacy launcher and recording and clearing the portal shortcut")
                    if desktop.get("system_settings_launcher") != {"cold_settings": True, "resident_settings": True, "same_renderer": True}:
                        raise RuntimeError(f"{edition} must verify cold and resident settings launches")
                    if (desktop.get("follow_mouse") or {}).get("disabled_preserved") is not True:
                        raise RuntimeError(f"{edition} must verify cold and resident pointer placement with the saved toggle")
                    drag = desktop.get("live_history_drag", {})
                    if (desktop["surface_role"] != "layer-shell" or not drag.get("first_motion") or not drag.get("released")
                            or set(desktop.get("layer_shell_docking", {})) != {"top", "left", "right"}):
                        raise RuntimeError(f"{edition} must exercise Layer Shell dragging and all three docking edges")
                    rings = desktop.get("quick_ring_docking", {})
                    if (set(rings) != {"top", "left", "right"}
                            or not all(result["focus_returned"] is True for result in rings.values())):
                        raise RuntimeError(f"{edition} must verify Quick Paste ring docking and focus at all three edges")
                run("screenshot-launchers", [*desktop_command, "--screenshot-launchers"], env, timeout=55)
                screenshots = json.loads((root / "screenshot-launchers.json").read_text())
                expected = {"cold_full": [1280, 720], "resident_region": [280, 165],
                            "disabled_without_portal_request": True}
                if screenshots != {"dezirclip": {**expected, "cold_region": [240, 150]}, "dzc-desktop": expected}:
                    raise RuntimeError("Screenshot launchers must cover cold full, resident region and disabled capture in both editions, plus cold region in Tauri")
                report["screenshot_launchers"] = screenshots
                report["profile_migration"] = verify_profile_migrations(root, run, desktop_command, env)
        if config["desktop_only"]:
            report["status"] = "passed"
            return
        lifecycle = test("lifecycle", TESTS[0], env)
        if ('"protocol":"' + config["expected_protocol"] + '"').encode() not in lifecycle:
            raise RuntimeError("actual negotiated protocol differs from requested matrix")
        for label, name in zip(["uri-fallback", "ports-core"], TESTS[1:]):
            test(label, name, env)
        verify_capabilities(env)

        def png_chunk(kind, body):
            return struct.pack(">I", len(body)) + kind + body + struct.pack(">I", zlib.crc32(kind + body))
        png = b"\x89PNG\r\n\x1a\n" + png_chunk(b"IHDR", struct.pack(">IIBBBBB", 2, 2, 8, 6, 0, 0, 0))
        png += png_chunk(b"IDAT", zlib.compress((b"\0" + b"\xff\x00\x00\xff" * 2) * 2)) + png_chunk(b"IEND", b"")
        synthetic_file = root / "synthetic-file.txt"
        synthetic_file.write_text("synthetic file URI fixture\n")
        payloads = [("text/plain", b"synthetic standalone owner text"),
                    ("text/html", b"<b>synthetic standalone owner HTML</b>"),
                    ("image/png", png), ("text/uri-list", b"file:///fixture/synthetic-file.txt\r\n")]
        for index, (mime, body) in enumerate(payloads):
            label = "cli-mime-" + str(index)
            (root / (label + ".payload")).write_bytes(body)
            run(label + "-write", ["/fixture/dzc", "clipboard", "write", "-", "--mime", mime], env, body)
            # The write process has exited: its explicit owner child must still serve.
            actual = run(label + "-read", ["/fixture/dzc", "clipboard", "read", "--mime", mime], env)
            assert actual == body, label + " exact MIME bytes changed"
            formats = json.loads(run(label + "-formats", ["/fixture/dzc", "clipboard", "formats", "--json"], env))
            assert mime in formats
        for label, additions, removals in [
            ("seat_name", {"DEZIRCLIP_WAYLAND_SEAT": "dezirclip-nonexistent-seat"}, []),
            ("disabled", {"DEZIRCLIP_DISABLE_LINUX_SERVICES": "wayland_clipboard"}, []),
            ("connection", {"WAYLAND_DISPLAY": "wayland-does-not-exist", "DISPLAY": ":65530"}, []),
            ("inherited_fd", {"WAYLAND_SOCKET": "99", "DISPLAY": ":65530"}, ["WAYLAND_DISPLAY"]),
        ]:
            negative_env = dict(env, DEZIRCLIP_EXPECT_WAYLAND_FAILURE=label, **additions)
            for key in removals:
                negative_env.pop(key, None)
            test("negative-" + label, NEGATIVE, negative_env)

        disconnect_env = dict(env, DEZIRCLIP_WAYLAND_DISCONNECT_TEST="1")
        run_disconnect(root, runtime, ["/fixture/platform-tests", "--ignored", "--exact", DISCONNECT, "--nocapture"],
                       compositor, disconnect_env, report["cases"])
        if b"test result: ok. 1 passed; 0 failed; 0 ignored;" not in (root / "disconnect.stdout.log").read_bytes():
            raise RuntimeError("disconnect did not execute its selected native test")

        # Controlled protocol server, generated from official XML. These are not
        # claims about real compositor permission UI or its policy defaults.
        for mode in ["protocol", "seat", "permission"]:
            controlled_runtime = root / ("controlled-" + mode)
            controlled_runtime.mkdir(mode=0o700)
            (controlled_runtime / "dezirclip-isolated-wayland-fixture").write_text(MARKER)
            controlled_env = dict(env, XDG_RUNTIME_DIR=str(controlled_runtime), WAYLAND_DISPLAY="wayland-negative", DEZIRCLIP_EXPECT_WAYLAND_FAILURE=mode)
            with (root / ("controlled-" + mode + ".server.log")).open("wb") as err:
                server = subprocess.Popen(["/fixture/protocol-fixture", mode], env=controlled_env, stdout=subprocess.PIPE, stderr=err)
                try:
                    if not select.select([server.stdout], [], [], 5)[0] or server.stdout.readline() != b"ready\n":
                        raise RuntimeError("controlled protocol server did not become ready")
                    test("negative-" + mode, NEGATIVE, controlled_env)
                finally:
                    stop_owned(server)
        report["status"] = "passed"
    except BaseException as error:
        report["status"] = "failed"
        report["error"] = repr(error)
        raise
    finally:
        stop_owned(compositor)
        compositor_log.close()
        report["finished_at"] = datetime.now(timezone.utc).isoformat()
        save(root / "report.json", report)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--test-binary", type=checked_file, required=True)
    parser.add_argument("--cli", type=checked_file, required=True)
    parser.add_argument("--compositor", type=checked_file, required=True)
    parser.add_argument("--swaymsg", type=checked_file, required=True)
    parser.add_argument("--protocol-fixture", type=checked_file)
    parser.add_argument("--library-prefix", type=Path)
    parser.add_argument("--desktop-dir", type=Path,
                        help="Also verify native desktop launch and interaction using dezirclip, dzc-desktop and dzc-service from this directory")
    parser.add_argument("--desktop-only", action="store_true",
                        help="Verify the two desktops and the active Wayland protocol")
    parser.add_argument("--require-layer-shell", action="store_true",
                        help="Require desktop dragging, docking and screenshot launchers on the private output")
    parser.add_argument("--keyboard-fixture", type=checked_file,
                        help="Use this wtype binary to give the private desktop test a Wayland keyboard")
    parser.add_argument("--expected-protocol", choices=["ext", "wlr"], required=True)
    parser.add_argument("--output", type=Path)
    parser.add_argument("--execute", action="store_true")
    args = parser.parse_args()
    if args.desktop_only and (not args.desktop_dir or args.protocol_fixture):
        parser.error("--desktop-only requires --desktop-dir and omits --protocol-fixture")
    if not args.desktop_only and not args.protocol_fixture:
        parser.error("--protocol-fixture is required for clipboard protocol acceptance")
    if args.require_layer_shell and (not args.desktop_dir or not args.keyboard_fixture):
        parser.error("--require-layer-shell requires --desktop-dir and --keyboard-fixture")
    if args.keyboard_fixture and not args.desktop_dir:
        parser.error("--keyboard-fixture requires --desktop-dir")
    fixtures = {"test_binary": "platform-tests", "cli": "dzc", "compositor": "compositor", "swaymsg": "swaymsg"}
    if args.protocol_fixture:
        fixtures["protocol_fixture"] = "protocol-fixture"
    inputs = {name: {"path": str(getattr(args, name)), "sha256": digest(getattr(args, name))}
              for name in fixtures}
    inputs["controller"] = {"path": str(Path(__file__).resolve()), "sha256": digest(__file__)}
    desktop_inputs = {}
    if args.desktop_dir:
        desktop_inputs = {name: checked_file(args.desktop_dir / name)
                          for name in ("dezirclip", "dzc-desktop", "dzc-service")}
        desktop_inputs["desktop-startup.py"] = checked_file(
            Path(__file__).parent / "native-wayland-fixture" / "desktop-startup.py")
        if args.keyboard_fixture:
            desktop_inputs["wtype"] = args.keyboard_fixture
        inputs.update({name: {"path": str(path), "sha256": digest(path)}
                       for name, path in desktop_inputs.items()})
    prefix = None
    if args.library_prefix:
        prefix, runtime_inputs = private_libraries(args.library_prefix)
        inputs.update(runtime_inputs)
    plan = {"functional_only": True, "expected_protocol": args.expected_protocol,
            "desktop_startup": bool(desktop_inputs), "desktop_only": args.desktop_only,
            "require_layer_shell": args.require_layer_shell, "inputs": inputs,
            "boundary": "no host display/session bus/HOME/database; private bwrap namespaces; synthetic payloads only"}
    if not args.execute:
        print(json.dumps({"status": "prepared_read_only", **plan}, indent=2))
        return
    if sys.platform != "linux" or args.output is None:
        raise ValueError("execution requires Linux and a new --output directory")
    output = args.output.absolute()
    if output.parent.resolve() != Path("/tmp") or not output.name.startswith("dezirclip-") or output.exists():
        raise ValueError("output must be a new private /tmp/dezirclip-* directory")
    output.mkdir(mode=0o700)
    runtime = output / "runtime"
    runtime.mkdir(mode=0o700)
    (runtime / "dezirclip-isolated-wayland-fixture").write_text(MARKER)
    (output / "sway.conf").write_text(
        "xwayland disable\noutput * resolution 1280x720\nseat seat0 fallback true\n"
        'for_window [title="^Fixture File Drag Source$"] floating enable, border none\n'
    )
    shutil.copyfile(__file__, output / "controller.py")
    save(output / "plan.json", plan)
    command = ["/usr/bin/bwrap", "--unshare-all", "--die-with-parent", "--new-session", "--clearenv"]
    for path in ["/usr", "/lib", "/lib64", "/bin"]:
        if Path(path).exists():
            command += ["--ro-bind", path, path]
    command += ["--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--dir", "/home", "--dir", "/home/fixture", "--bind", str(output), "/fixture"]
    for name, target in fixtures.items():
        command += ["--ro-bind", str(getattr(args, name)), "/fixture/" + target]
    if desktop_inputs:
        machine_id = output / "machine-id"
        machine_id.write_text(os.urandom(16).hex() + "\n")
        passwd = output / "passwd"
        passwd.write_text(f"fixture:x:{os.getuid()}:{os.getgid()}:Wayland test:/home/fixture:/bin/sh\n")
        command += ["--ro-bind", str(machine_id), "/etc/machine-id",
                    "--ro-bind", str(passwd), "/etc/passwd"]
        if Path("/etc/fonts").is_dir():
            command += ["--ro-bind", "/etc/fonts", "/etc/fonts"]
        for name, path in desktop_inputs.items():
            command += ["--ro-bind", str(path), "/fixture/" + name]
    env = {"PATH": "/usr/bin:/bin", "HOME": "/home/fixture", "XDG_RUNTIME_DIR": "/fixture/runtime", "XDG_SESSION_TYPE": "wayland", "WLR_BACKENDS": "headless", "WLR_RENDERER": "pixman", "WLR_LIBINPUT_NO_DEVICES": "1", "LANG": "C.UTF-8", "DEZIRCLIP_RUN_WAYLAND_SMOKE_TESTS": "1"}
    if prefix:
        command += ["--ro-bind", str(prefix), "/test-libs"]
        env["LD_LIBRARY_PATH"] = "/test-libs/lib"
    for key, value in env.items():
        command += ["--setenv", key, value]
    command += ["--chdir", "/fixture", "--", "/usr/bin/python3", "/fixture/controller.py", "--inside"]
    save(output / "command.json", command)
    try:
        result = run_logged(output, "outer", command, None, timeout=240)
        code = result.returncode
    except BaseException as error:
        save(output / "outer-failure.json", {"error": repr(error)})
        raise
    finally:
        after = {}
        for name, row in inputs.items():
            # Validate the runtime tree again before following any runtime path.
            if name.startswith("runtime/"):
                continue
            try:
                after[name] = {"path": row["path"], "sha256": digest(row["path"])}
            except OSError as error:
                after[name] = {"path": row["path"], "error": type(error).__name__}
        if prefix:
            try:
                _, runtime_after = private_libraries(prefix)
                after.update(runtime_after)
            except (OSError, ValueError) as error:
                after["runtime_recheck_failure"] = type(error).__name__
        save(output / "input-recheck.json", {"before": inputs, "after": after, "unchanged": inputs == after})
    report = json.loads((output / "report.json").read_text()) if (output / "report.json").exists() else {}
    passed = code == 0 and report.get("status") == "passed" and inputs == after
    print(json.dumps({"output": str(output), "passed": passed, "report_sha256": digest(output / "report.json") if report else None}, indent=2))
    if not passed:
        raise SystemExit(1)


if __name__ == "__main__":
    if sys.argv[1:] == ["--inside"]:
        inside()
    else:
        main()
