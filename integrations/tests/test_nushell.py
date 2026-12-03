"""Check direct loading of the shared Nushell widget."""

import json
import os
from pathlib import Path
import shutil
import subprocess
import unittest

NUSHELL = os.environ.get("DZC_TEST_NU") or shutil.which("nu")
WIDGET = Path(__file__).resolve().parents[1] / "shell" / "dzc.nu"


def nu_string(value):
    return json.dumps(str(value), ensure_ascii=False)


@unittest.skipUnless(NUSHELL, "Set DZC_TEST_NU or install Nushell to test its integration")
class NushellTests(unittest.TestCase):
    def test_source_defaults_modes_and_reloading_without_duplicate_bindings(self):
        environment = {key: value for key, value in os.environ.items()
                       if key not in ("DZC_BIN", "DZC_PICKER")}
        program = (
            f"source {nu_string(WIDGET)}; source {nu_string(WIDGET)}; "
            "{binary: $env.DZC_BIN, picker: $env.DZC_PICKER, "
            "bindings: ($env.config.keybindings | where name == dzc_insert)} | to json -r"
        )
        result = subprocess.run([NUSHELL, "-n", "--no-history", "-c", program],
                                env=environment, capture_output=True, timeout=10, check=True)
        config = json.loads(result.stdout)
        self.assertEqual(config["binary"], "dzc")
        self.assertEqual(config["picker"], "fzf")
        self.assertEqual(len(config["bindings"]), 1)
        binding = config["bindings"][0]
        self.assertEqual(binding["keycode"], "char_g")
        self.assertEqual(set(binding["mode"]), {"emacs", "vi_insert", "vi_normal"})
        self.assertEqual(binding["event"], {"send": "executehostcommand", "cmd": "dzc-insert"})


if __name__ == "__main__":
    unittest.main()
