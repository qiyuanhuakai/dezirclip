import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

from scripts import ci_desktop_binaries


class DesktopCompanionGuardTests(unittest.TestCase):
    def test_native_fixture_targets_share_the_companion_build(self):
        for platform, target, with_fixtures, examples in (
            ("posix", "", True, ["ipc_protocol_fixture", "video_preview_fixture"]),
            ("nt", "", True, ["ipc_protocol_fixture", "video_preview_fixture",
                              "windows_service_paste_acceptance", "native_crash_fixture"]),
            ("nt", "aarch64-pc-windows-msvc", False, []),
        ):
            with self.subTest(platform=platform, target=target), patch.object(ci_desktop_binaries.os, "name", platform), \
                    patch.object(ci_desktop_binaries.subprocess, "run") as run:
                ci_desktop_binaries.build_companions(target, with_fixtures=with_fixtures)
                run.assert_called_once()
                command, = run.call_args.args
                self.assertEqual([command[i + 1] for i, arg in enumerate(command) if arg == "--example"], examples)
                self.assertEqual([command[i + 1] for i, arg in enumerate(command) if arg == "--bin"], ["dzc", "dzc-service"])
                features = command[command.index("--features") + 1].split(",")
                self.assertEqual(features[:2], ["dzc-cli/native-screen", "dzc-service/native-screen"])
                self.assertEqual("dzc-platform/ipc" in features, with_fixtures)
                self.assertEqual([command[i + 1] for i, arg in enumerate(command) if arg == "--target"], [target] if target else [])

    def test_desktop_and_cli_must_come_from_normal_cargo_test_binaries(self):
        for binary, crate, feature in (
            ("dezirclip", "src-tauri", "desktop"),
            ("dzc", "crates/dzc-cli", "native-screen"),
        ):
            with self.subTest(binary=binary):
                expected = Path(f"target/debug/{binary}.exe").resolve()
                source = Path(crate, "src/main.rs").resolve()
                artifact = {
                    "reason": "compiler-artifact",
                    "target": {"name": binary, "kind": ["bin"], "src_path": str(source)},
                    "profile": {"test": True},
                    "features": [feature],
                    "executable": str(expected),
                }
                self.assertIsNone(ci_desktop_binaries.binary_from_test([json.dumps(artifact)], expected, source, feature))
                artifact["profile"]["test"] = False
                self.assertIsNone(ci_desktop_binaries.binary_from_test(
                    [json.dumps(artifact)], expected.with_name("unrelated.exe"), source, feature))
                self.assertIsNone(ci_desktop_binaries.binary_from_test(
                    [json.dumps(artifact)], expected, source.with_name("foreign.rs"), feature))
                self.assertIsNone(ci_desktop_binaries.binary_from_test(
                    [json.dumps(artifact)], expected, source, "unrelated-feature"))
                self.assertEqual(ci_desktop_binaries.binary_from_test(
                    [json.dumps(artifact)], expected, source, feature), expected)

    def test_real_command_can_write_other_outputs_without_replacing_companions(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            target = "aarch64-pc-windows-msvc"
            directory = root / "target" / target / "debug"
            directory.mkdir(parents=True)
            suffix = ".exe" if os.name == "nt" else ""
            for name in ("dzc", "dzc-service"):
                (directory / (name + suffix)).write_text(name, encoding="utf-8")
            with patch.object(ci_desktop_binaries, "ROOT", root):
                ci_desktop_binaries.protect_companions(
                    [sys.executable, "-c", "from pathlib import Path; Path('desktop').write_bytes(b'app')"], target
                )
            self.assertEqual((root / "desktop").read_bytes(), b"app")

    def test_guard_rejects_replacement_of_either_companion(self):
        for changed in ("dzc", "dzc-service"):
            with self.subTest(changed=changed), tempfile.TemporaryDirectory() as temporary:
                root = Path(temporary)
                directory = root / "target" / "debug"
                directory.mkdir(parents=True)
                suffix = ".exe" if os.name == "nt" else ""
                for name in ("dzc", "dzc-service"):
                    (directory / (name + suffix)).write_text(name, encoding="utf-8")
                script = "import pathlib, sys; pathlib.Path(sys.argv[1]).write_bytes(b'replaced')"
                command = [sys.executable, "-c", script, str(directory / (changed + suffix))]
                with patch.object(ci_desktop_binaries, "ROOT", root), self.assertRaisesRegex(RuntimeError, changed):
                    ci_desktop_binaries.protect_companions(command, "")


if __name__ == "__main__":
    unittest.main()
