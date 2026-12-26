import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import shutil
import stat
import struct
import subprocess
import tarfile
import tempfile
import unittest
from unittest.mock import patch
import zipfile


def load(name, filename):
    location = Path(__file__).resolve().parents[1] / filename
    spec = importlib.util.spec_from_file_location(name, location)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


package = load("dzc_package", "package-dzc.py")
verify = load("dzc_package_verify", "verify-dzc-package.py")
mygo = load("mygo_package", "stage-mygo-windows.py")
from dzc_compat import inspect_machine


class MyGoArchiveTests(unittest.TestCase):
    def test_reused_desktop_requires_native_proof_for_the_staged_bytes(self):
        with tempfile.TemporaryDirectory() as tmp:
            built = Path(tmp) / "artifacts/dzc-desktop.exe"
            staged = Path(tmp) / "stage/dzc-desktop.exe"
            staged.parent.mkdir()
            staged.write_bytes(b"tested executable")
            expected = {"component": "mygo-desktop", "source_revision": "a" * 40}
            proof = built.with_suffix(".exe.proof.json")
            proof.parent.mkdir()
            record = {"schema_version": 1, "kind": "mygo-desktop-build",
                      "identity_verification": "executed_native_build_info", "executable": str(built),
                      "build_info": expected, "sha256": hashlib.sha256(staged.read_bytes()).hexdigest()}
            proof.write_text(json.dumps(record), encoding="utf-8")
            mygo.verify_desktop_proof(built, staged, expected)
            with self.assertRaisesRegex(ValueError, "different candidate"):
                mygo.verify_desktop_proof(built, staged, {**expected, "source_revision": "b" * 40})
            staged.write_bytes(b"other executable")
            with self.assertRaisesRegex(ValueError, "differs from the tested build"):
                mygo.verify_desktop_proof(built, staged, expected)

    def test_archive_requires_the_tested_executables_and_guide_bytes(self):
        with tempfile.TemporaryDirectory() as tmp:
            stage = Path(tmp) / "stage"
            files = ["dzc.exe", "dzc-desktop.exe", "dzc-service.exe",
                     "skills/dzc-cli/SKILL.md", "skills/dezirclip-theme/SKILL.md"]
            archive = Path(tmp) / "package.zip"
            with zipfile.ZipFile(archive, "w") as packed:
                for name in files:
                    source = stage / name
                    source.parent.mkdir(parents=True, exist_ok=True)
                    source.write_text(name)
                    packed.write(source, name)
            mygo.verify_archive(archive, stage)
            (stage / files[-1]).write_text("different guide")
            with self.assertRaisesRegex(ValueError, "different bytes"):
                mygo.verify_archive(archive, stage)
            with zipfile.ZipFile(archive, "a") as packed:
                packed.writestr("extra.exe", b"")
            with self.assertRaisesRegex(ValueError, "file list"):
                mygo.verify_archive(archive, stage)


def executable_header(platform):
    if platform.startswith("windows-"):
        data = bytearray(512)
        data[:2] = b"MZ"
        struct.pack_into("<I", data, 0x3C, 0x80)
        data[0x80:0x84] = b"PE\0\0"
        struct.pack_into("<H", data, 0x84, package.PLATFORMS[platform])
        struct.pack_into("<H", data, 0x94, 240)
        struct.pack_into("<H", data, 0x98, 0x20B)
        struct.pack_into("<I", data, 0x98 + 60, 512)
        struct.pack_into("<I", data, 0x98 + 108, 16)
    else:
        data = bytearray(64)
        data[:7] = b"\x7fELF\x02\x01\x01"
        struct.pack_into("<HH", data, 16, 2, package.PLATFORMS[platform])
    return data


class PackageTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="dzc-package-tests-")
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.repo = self.root / "repo"
        for name in ("LICENSE", "docs/dzc-standalone.md", "docs/data-safety.md", "docs/cli.md", "docs/THEMES.md", "docs/LINUX_INSTALL.md",
                     "integrations/README.md", "integrations/dzc-integrations.py",
                     "integrations/dzc_integrations/__main__.py",
                     "integrations/dzc_integrations/client.py",
                     *(f"integrations/shell/dzc.{shell}" for shell in ("bash", "zsh", "fish", "nu", "ps1")),
                     "integrations/requirements-tui.txt", "skills/dzc-cli/SKILL.md",
                     "skills/dezirclip-theme/SKILL.md", "skills/dezirclip-theme/assets/forest.theme.json",
                     "integrations/tests/test_private.py", "integrations/.venv/private.txt",
                     "integrations/dzc_integrations/__pycache__/client.pyc",
                     "skills/dzc-cli/.private", "skills/dezirclip-theme/.private",
                     "skills/dezirclip-theme/scripts/__pycache__/private.pyc"):
            path = self.repo / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(name, encoding="utf-8")

    def binary(self, platform):
        path = self.root / f"binary-{platform}"
        path.write_bytes(executable_header(platform))
        path.chmod(0o644)
        return path

    def test_all_architectures_have_matching_headers(self):
        for platform in package.PLATFORMS:
            with self.subTest(platform=platform):
                package.validate_binary(self.binary(platform), platform)

    def test_cross_built_archive_requires_the_expected_embedded_revision(self):
        platform = "windows-aarch64"
        revision = "a1" * 20
        binary = self.binary(platform)
        binary.write_bytes(binary.read_bytes() + revision.encode("ascii"))
        archive = package.package(platform, binary, "0.2.0", self.root / "archives", repository=self.repo)
        verify.verify(archive, static_only=True, expected_revision=revision)
        with self.assertRaisesRegex(ValueError, "lacks the expected source revision"):
            verify.verify(archive, static_only=True, expected_revision="b2" * 20)
        with self.assertRaisesRegex(ValueError, "full SHA"):
            verify.verify(archive, static_only=True, expected_revision="a1")

    def test_rejects_placeholder_scripts_and_wrong_architecture(self):
        path = self.root / "placeholder"
        for data in (b"", b"\0" * 256, b"#!/bin/sh\n" + b"echo fake\n" * 10):
            path.write_bytes(data)
            with self.assertRaises(ValueError):
                package.validate_binary(path, "linux-x86_64")
        with self.assertRaises(ValueError):
            package.validate_binary(self.binary("linux-aarch64"), "linux-x86_64")
        with self.assertRaises(ValueError):
            package.validate_binary(self.binary("windows-aarch64"), "windows-x86_64")

    def test_shared_executable_check_keeps_elf_type_and_truncated_pe_guards(self):
        for kind in (2, 3):
            data = executable_header("linux-x86_64")
            struct.pack_into("<H", data, 16, kind)
            binary = self.root / f"executable-elf-{kind}"
            binary.write_bytes(data)
            self.assertEqual(inspect_machine(binary, "linux-x86_64"), 0x3E)
        struct.pack_into("<H", data, 16, 1)
        binary.write_bytes(data)
        with self.assertRaisesRegex(ValueError, "not an executable"):
            inspect_machine(binary, "linux-x86_64")
        with self.assertRaisesRegex(ValueError, "not an executable"):
            package.package("linux-x86_64", binary, "1.2.3", self.root / "archives", repository=self.repo)

        truncated = self.root / "truncated.exe"
        truncated.write_bytes(executable_header("windows-x86_64")[:0x99])
        with self.assertRaisesRegex(ValueError, "expected a PE32\\+ executable"):
            inspect_machine(truncated, "windows-x86_64")
        with self.assertRaisesRegex(ValueError, "expected a PE32\\+ executable"):
            package.package("windows-x86_64", truncated, "1.2.3", self.root / "archives", repository=self.repo)
        self.assertFalse((self.root / "archives").exists())

    def test_packager_rejects_a_symlink_before_reading_its_target(self):
        binary = self.binary("linux-x86_64")
        link = self.root / "linked-dzc"
        try:
            link.symlink_to(binary)
        except OSError as error:
            self.skipTest(f"Symlink creation is unavailable: {error}")
        with patch.object(package, "inspect_binary") as inspect:
            with self.assertRaisesRegex(ValueError, "missing or empty executable"):
                package.package("linux-x86_64", link, "1.2.3", self.root / "archives", repository=self.repo)
            inspect.assert_not_called()

    def test_version_must_match_cargo_including_tag_prefix(self):
        self.assertEqual(package.requested_version("v1.2.3", "1.2.3"), "1.2.3")
        self.assertEqual(package.requested_version(None, "1.2.3"), "1.2.3")
        with self.assertRaises(ValueError):
            package.requested_version("v1.2.4", "1.2.3")

    def test_target_directory_environment_is_respected(self):
        target_directory = self.root / "cargo-output"
        with patch.dict(os.environ, {"CARGO_TARGET_DIR": str(target_directory)}):
            actual = package.default_binary("linux-aarch64", "aarch64-unknown-linux-gnu")
        self.assertEqual(actual, target_directory.resolve() / "aarch64-unknown-linux-gnu" / "release" / "dzc")

    def test_guides_keep_packaged_links_and_version_missing_sources(self):
        guide = self.repo / "docs/dzc-standalone.md"
        guide.write_text("[Tools](./cli.md#quick) [Skill](../skills/dzc-cli/SKILL.md) "
                         "[Example](../design/iris/theme.json) [Web](https://example.com)", encoding="utf-8")
        for platform in ("linux-x86_64", "windows-x86_64"):
            archive = package.package(platform, self.binary(platform), "0.4.0-rc.1", self.root / "out", self.repo)
            dest = self.root / platform
            verify.extract_archive(archive, dest)
            top = (dest / "README.md").read_text(encoding="utf-8")
            self.assertIn("[Tools](docs/cli.md#quick)", top)
            self.assertIn("[Skill](skills/dzc-cli/SKILL.md)", top)
            self.assertIn("[Web](https://example.com)", top)
            self.assertIn("github.com/qiyuanhuakai/dezirclip/blob/v0.4.0-rc.1/design/iris/theme.json", top)
            self.assertIn("[Tools](cli.md#quick)", (dest / "docs/dzc-standalone.md").read_text(encoding="utf-8"))
            self.assertTrue((dest / "docs/THEMES.md").is_file())

    def test_archive_layout_checksum_and_linux_executable_mode(self):
        for platform in ("linux-x86_64", "windows-x86_64"):
            with self.subTest(platform=platform):
                archive = package.package(platform, self.binary(platform), "1.2.3",
                                          self.root / "output", self.repo)
                checksum = Path(str(archive) + ".sha256").read_text(encoding="utf-8")
                self.assertEqual(checksum, f"{hashlib.sha256(archive.read_bytes()).hexdigest()}  {archive.name}\n")
                verify.verify_checksum(archive)
                extracted = self.root / f"extracted-{platform}"
                verify.extract_archive(archive, extracted)
                binary_name = "dzc.exe" if platform.startswith("windows-") else "dzc"
                self.assertTrue((extracted / binary_name).is_file())
                report = json.loads((extracted / "COMPATIBILITY.json").read_text())
                self.assertEqual(report["binary_sha256"], hashlib.sha256((extracted / binary_name).read_bytes()).hexdigest())
                verify.verify(archive, static_only=True)
                self.assertEqual((extracted / "README.md").read_text(), "docs/dzc-standalone.md")
                for shell in ("bash", "zsh", "fish", "nu", "ps1"):
                    widget = extracted / "integrations" / "shell" / f"dzc.{shell}"
                    self.assertEqual(widget.read_text(encoding="utf-8"), widget.relative_to(extracted).as_posix())
                self.assertTrue((extracted / "skills" / "dzc-cli" / "SKILL.md").is_file())
                self.assertTrue((extracted / "skills" / "dezirclip-theme" / "SKILL.md").is_file())
                self.assertTrue((extracted / "skills" / "dezirclip-theme" / "assets" / "forest.theme.json").is_file())
                self.assertTrue((extracted / "docs" / "LINUX_INSTALL.md").is_file())
                self.assertFalse((extracted / "integrations" / "tests").exists())
                self.assertFalse((extracted / "integrations" / ".venv").exists())
                self.assertFalse((extracted / "integrations" / "dzc_integrations" / "__pycache__").exists())
                self.assertFalse((extracted / "skills" / "dzc-cli" / ".private").exists())
                self.assertFalse((extracted / "skills" / "dezirclip-theme" / ".private").exists())
                self.assertFalse((extracted / "skills" / "dezirclip-theme" / "scripts" / "__pycache__").exists())
                if platform.startswith("linux-"):
                    with tarfile.open(archive, "r:gz") as source:
                        self.assertEqual(source.getmember("dzc").mode, 0o755)

    def test_desktop_resource_map_matches_both_complete_visible_skills(self):
        repository = Path(__file__).resolve().parents[2]
        resources = package.skill_files(repository)
        expected = {"skills/" + path.relative_to(repository / "skills").as_posix()
                    for name in ("dzc-cli", "dezirclip-theme")
                    for path in (repository / "skills" / name).rglob("*")
                    if package.visible_file(path, repository / "skills" / name)}
        self.assertEqual(set(resources), expected)
        for name, source in resources.items():
            self.assertEqual(source.resolve(), (repository / name).resolve())

    def test_theme_skill_and_its_example_are_required_distribution_resources(self):
        for name in ("SKILL.md", "assets/forest.theme.json"):
            resource = self.repo / "skills" / "dezirclip-theme" / name
            original = resource.read_bytes()
            resource.unlink()
            with self.assertRaisesRegex(ValueError, "missing matching distribution resource"):
                package.archive_files(self.binary("linux-x86_64"), "linux-x86_64", self.repo)
            resource.write_bytes(original)

    def test_verifier_rejects_a_package_missing_the_theme_example(self):
        archive = package.package("windows-x86_64", self.binary("windows-x86_64"), "1.2.3", self.root / "output", self.repo)
        with zipfile.ZipFile(archive) as source:
            files = {name: source.read(name) for name in source.namelist()
                     if name != "skills/dezirclip-theme/assets/forest.theme.json"}
        with zipfile.ZipFile(archive, "w") as output:
            for name, content in files.items():
                output.writestr(name, content)
        Path(str(archive) + ".sha256").write_text(f"{hashlib.sha256(archive.read_bytes()).hexdigest()}  {archive.name}\n", encoding="ascii")
        with self.assertRaisesRegex(ValueError, "missing packaged resource"):
            verify.verify(archive, static_only=True)

    def test_checksum_rejects_tampering_wrong_filename_and_missing_sidecar(self):
        archive = package.package("linux-x86_64", self.binary("linux-x86_64"), "1.2.3",
                                  self.root / "output", self.repo)
        sidecar = Path(str(archive) + ".sha256")
        original_archive = archive.read_bytes()
        original_sidecar = sidecar.read_text(encoding="utf-8")
        archive.write_bytes(original_archive + b"tampered")
        with self.assertRaisesRegex(ValueError, "checksum mismatch"):
            verify.verify_checksum(archive)
        archive.write_bytes(original_archive)
        sidecar.write_text(original_sidecar.replace(archive.name, "other.tar.gz"), encoding="utf-8")
        with self.assertRaisesRegex(ValueError, "name exactly"):
            verify.verify_checksum(archive)
        sidecar.unlink()
        with self.assertRaises(FileNotFoundError):
            verify.verify_checksum(archive)

    def test_dependency_report_cannot_claim_a_different_executable(self):
        archive = package.package("windows-aarch64", self.binary("windows-aarch64"), "1.2.3",
                                  self.root / "output", self.repo)
        with zipfile.ZipFile(archive) as source:
            files = {member.filename: source.read(member) for member in source.infolist()}
        report = json.loads(files["COMPATIBILITY.json"])
        report["binary_sha256"] = "0" * 64
        files["COMPATIBILITY.json"] = json.dumps(report).encode()
        with zipfile.ZipFile(archive, "w") as output:
            for name, content in files.items():
                output.writestr(name, content)
        checksum = hashlib.sha256(archive.read_bytes()).hexdigest()
        Path(str(archive) + ".sha256").write_text(f"{checksum}  {archive.name}\n", encoding="ascii")
        with self.assertRaisesRegex(ValueError, "compatibility report"):
            verify.verify(archive, static_only=True)

    def test_extractor_rejects_path_traversal_and_zip_symlinks(self):
        for name in ("../outside", "/absolute", "..\\outside", "C:/outside"):
            with self.subTest(name=name):
                archive = self.root / "unsafe.zip"
                with zipfile.ZipFile(archive, "w") as output:
                    output.writestr(name, b"bad")
                with self.assertRaises(ValueError):
                    verify.extract_archive(archive, self.root / "extract-unsafe")
        archive = self.root / "link.zip"
        with zipfile.ZipFile(archive, "w") as output:
            member = zipfile.ZipInfo("link")
            member.external_attr = (stat.S_IFLNK | 0o777) << 16
            output.writestr(member, "../outside")
        with self.assertRaises(ValueError):
            verify.extract_archive(archive, self.root / "extract-link")

    def test_extractor_rejects_tar_links(self):
        archive = self.root / "link.tar.gz"
        with tarfile.open(archive, "w:gz") as output:
            member = tarfile.TarInfo("link")
            member.type = tarfile.SYMTYPE
            member.linkname = "../outside"
            output.addfile(member, io.BytesIO())
        with self.assertRaises(ValueError):
            verify.extract_archive(archive, self.root / "extract-tar-link")


if __name__ == "__main__":
    unittest.main()
