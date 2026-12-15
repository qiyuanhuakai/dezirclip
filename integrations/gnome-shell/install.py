#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-only
"""Pack or install the optional GNOME Shell monitor for the current user."""
import argparse
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile
import zipfile

UUID = "dezirclip@qiyuanhuakai.github.io"
SOURCE = Path(__file__).resolve().parent / UUID
CLIENTS = ("usr/bin/dezirclip", "usr/bin/dzc-service", "usr/lib/DezirClip-MyGo/dzc-service")


def pack(archive, appdir=None):
    metadata = json.loads((SOURCE / "metadata.json").read_text(encoding="utf-8"))
    if metadata["uuid"] != UUID:
        raise ValueError("Unexpected extension identity")
    if appdir is not None:
        root = appdir.resolve(strict=True)
        clients = {}
        for relative in CLIENTS:
            candidate = root / relative
            if not candidate.is_file() or not candidate.resolve().is_relative_to(root):
                continue
            digest = hashlib.sha256()
            with candidate.open("rb") as stream:
                for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                    digest.update(chunk)
            clients["/" + relative] = digest.hexdigest()
        if not clients:
            raise ValueError("No DezirClip binaries found in the selected AppDir")
        metadata["dezirclip-clients"] = clients
    with zipfile.ZipFile(archive, "x") as out:
        for name, contents in (
            ("extension.js", (SOURCE / "extension.js").read_text(encoding="utf-8")),
            ("metadata.json", json.dumps(metadata, indent=2) + "\n"),
        ):
            entry = zipfile.ZipInfo(name)
            entry.create_system = 3
            entry.external_attr = 0o100644 << 16
            out.writestr(entry, contents.encode("utf-8"), compress_type=zipfile.ZIP_DEFLATED)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--appdir", type=Path, help="Also trust the exact executables in this extracted DezirClip AppImage")
    parser.add_argument("--archive", type=Path, help="Only write a .shell-extension.zip, without installing")
    parser.add_argument("--force", action="store_true", help="Replace an existing installation for this user")
    args = parser.parse_args()
    if args.archive:
        pack(args.archive, args.appdir)
        return
    with tempfile.TemporaryDirectory() as temp:
        archive = Path(temp) / (UUID + ".shell-extension.zip")
        pack(archive, args.appdir)
        subprocess.run(["gnome-extensions", "install", *(["--force"] if args.force else []), str(archive)], check=True)
    print("Installed for your account. Sign out and back in, then enable with:")
    print("gnome-extensions enable", UUID)


if __name__ == "__main__":
    main()
