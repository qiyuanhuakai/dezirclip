"""Bind the native Linux mount check to its original disposable runner setup."""

import argparse
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys


SYSCTL_KEY = Path("/proc/sys/kernel/apparmor_restrict_unprivileged_userns")
APPARMOR_LABEL = Path("/proc/self/attr/current")
IDENTITY_FIELDS = ("GITHUB_RUN_ID", "GITHUB_RUN_ATTEMPT", "GITHUB_JOB", "GITHUB_SHA", "RUNNER_NAME", "RUNNER_ARCH")


def receipt_context():
    if (sys.platform != "linux" or os.environ.get("GITHUB_ACTIONS") != "true"
            or os.environ.get("RUNNER_ENVIRONMENT") != "github-hosted"):
        raise ValueError("Only a disposable Actions Linux runner may check this prerequisite")
    identity = {name: os.environ.get(name, "") for name in IDENTITY_FIELDS}
    run = identity["GITHUB_RUN_ID"]
    attempt = identity["GITHUB_RUN_ATTEMPT"]
    job = identity["GITHUB_JOB"]
    if (not all(identity.values()) or not re.fullmatch(r"[1-9][0-9]*", run)
            or not re.fullmatch(r"[1-9][0-9]*", attempt) or not re.fullmatch(r"[A-Za-z0-9_-]+", job)
            or not re.fullmatch(r"[0-9a-f]{40}", identity["GITHUB_SHA"])):
        raise ValueError("Invalid native job identity")
    temporary = os.environ.get("RUNNER_TEMP")
    if not temporary or not Path(temporary).is_dir():
        raise ValueError("The disposable runner temporary directory is required")
    return identity, Path(temporary) / f"dezirclip-userns-{run}-{attempt}-{job}.json"


def configure():
    identity, receipt = receipt_context()
    key_exists = SYSCTL_KEY.exists()
    print("DEZIRCLIP_USERNS_PREREQUISITE", {
        "key_exists": key_exists, "apparmor_label": APPARMOR_LABEL.read_text().strip(),
    }, flush=True)
    before = after = None
    if key_exists:
        # Ubuntu 24.04 applies AppArmor restrictions to unprivileged user namespaces.
        before = SYSCTL_KEY.read_text().strip()
        if before not in ("0", "1"):
            raise ValueError("Unknown AppArmor userns restriction value")
        subprocess.run(
            ["sudo", "-n", "sysctl", "-w", "kernel.apparmor_restrict_unprivileged_userns=0"],
            check=True,
        )
        after = SYSCTL_KEY.read_text().strip()
        print("DEZIRCLIP_USERNS_PREREQUISITE", {"before": before, "after": after}, flush=True)
        if after != "0":
            raise ValueError("User namespace prerequisite readback failed")
    with receipt.open("x", encoding="utf-8") as output:
        json.dump({
            "schema_version": 1, "status": "passed", "identity": identity,
            "key_exists": key_exists, "before": before, "after": after,
        }, output)
        output.flush()
        os.fsync(output.fileno())


def verify():
    identity, receipt = receipt_context()
    if not shutil.which("bwrap"):
        raise ValueError("Actual bubblewrap execution on the disposable Linux runner is required")
    if receipt.is_symlink() or not receipt.is_file() or receipt.stat().st_size > 8192:
        raise ValueError("Original bounded userns receipt is missing")
    saved = json.loads(receipt.read_text(encoding="utf-8"))
    if (type(saved["schema_version"]) is not int or saved["schema_version"] != 1
            or saved["status"] != "passed" or saved["identity"] != identity):
        raise ValueError("Original userns receipt belongs to another run/attempt/job")
    key_exists = SYSCTL_KEY.exists()
    if type(saved["key_exists"]) is not bool or saved["key_exists"] != key_exists:
        raise ValueError("Userns prerequisite availability changed")
    current = SYSCTL_KEY.read_text().strip() if key_exists else None
    matches = (saved["before"] in ("0", "1") and saved["after"] == current == "0"
               if key_exists else saved["before"] is saved["after"] is current is None)
    if not matches:
        raise ValueError("Userns prerequisite no longer matches its original readback")
    print("DEZIRCLIP_USERNS_PREREQUISITE_RETAINED", {"original": saved, "current": current}, flush=True)
    subprocess.run([
        sys.executable, "-I", "-B", "scripts/tests/test_release_identities.py",
        "ReleaseIdentities.test_real_readonly_directory_requires_the_nested_file_mountpoint", "-v",
    ], check=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("operation", choices=("configure", "verify"))
    args = parser.parse_args()
    if args.operation == "configure":
        configure()
    else:
        verify()
