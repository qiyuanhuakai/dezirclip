"""Decode a synthetic H.264 clip with five blue frames followed by five red frames.

Regenerate two-colors.mp4 with ffmpeg using 160x120 blue/red lavfi color sources
(0.5 s each at 10 fps), the concat filter, libx264, yuv420p and +faststart.
"""
import argparse
import os
from pathlib import Path
import subprocess
import tempfile

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--prebuilt", type=Path, help="Directory containing the examples built for this desktop job")
args = parser.parse_args()
suffix = ".exe" if os.name == "nt" else ""

with tempfile.TemporaryDirectory(prefix="dzc-media-fixture-") as folder:
    root = Path(folder)
    video = Path(__file__).with_name("two-colors.mp4").resolve(strict=True)
    if args.prebuilt is None:
        command = ["cargo", "run", "--locked", "-p", "dzc-platform", "--example", "video_preview_fixture", "--"]
    else:
        command = [str((args.prebuilt / ("video_preview_fixture" + suffix)).resolve(strict=True))]
    subprocess.run([*command, str(video)], check=True)
    if os.name == "nt" and os.environ.get("GITHUB_ACTIONS") == "true":
        fixture_directory = args.prebuilt
        if fixture_directory is None:
            subprocess.run(["cargo", "build", "--locked", "-p", "dzc-platform", "--example", "native_crash_fixture"], check=True)
            fixture_directory = Path("target/debug/examples")
        executable = (fixture_directory / "native_crash_fixture.exe").resolve(strict=True)
        result = subprocess.run([str(executable), str(root)], timeout=20)
        assert result.returncode != 0, "native exception must not be swallowed"
        log = (root / "service-native-exit.log").read_text()
        assert "code=0xc0000005" in log and "module=" in log and "offset=" in log, log
        assert str(root) not in log, "diagnostics must not include user paths"
        print("Native exception module and address recording passed")
