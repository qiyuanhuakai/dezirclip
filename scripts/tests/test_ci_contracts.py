from collections import Counter
from contextlib import redirect_stderr
from io import StringIO
import unittest

from scripts import ci_contracts


class ToolingContractTests(unittest.TestCase):
    def test_archive_cases_live_in_one_suite_and_native_checks_stay_on_platform(self):
        counts = {}
        for group, platform in (("portable", "linux"), ("desktop", "linux"), ("desktop", "win32"), ("cli", "linux")):
            suite = ci_contracts.source_suite(group, platform)
            counts[group, platform] = Counter(case.id() for case in ci_contracts.test_cases(suite))

        portable = counts["portable", "linux"]
        linux = counts["desktop", "linux"]
        windows = counts["desktop", "win32"]
        cli = counts["cli", "linux"]
        self.assertIn("test_dzc_package.PackageTests.test_portable_packages_both_skills_and_failed_resource_copy_preserves_previous_archive",
                      windows)
        self.assertIn("test_dzc_package.PackageTests.test_flatpak_staging_has_both_skills_at_the_manifest_share_location",
                      linux)
        self.assertTrue(any(name.startswith("test_dzc_package.") for name in portable))
        self.assertFalse(portable.keys() & (linux.keys() | windows.keys()))
        self.assertFalse(cli.keys() & (portable.keys() | linux.keys() | windows.keys()))
        self.assertEqual(cli, Counter(ci_contracts.BUILT_CLI_CASES))
        for platform, suite_counts in (("linux", linux), ("win32", windows)):
            for name in ci_contracts.PLATFORM_CASES[platform]:
                self.assertEqual(suite_counts[name], 1)

    def test_missing_duplicate_and_skipped_required_contracts_cannot_pass(self):
        class Probe(unittest.TestCase):
            def test_pass(self):
                pass

            def test_skip(self):
                self.skipTest("missing host support")

        passed = Probe("test_pass")
        skipped = Probe("test_skip")
        with self.assertRaisesRegex(ValueError, "selected exactly once"):
            ci_contracts.run_contracts(unittest.TestSuite([passed]), {skipped.id()})
        with self.assertRaisesRegex(ValueError, "selected exactly once"):
            ci_contracts.run_contracts(unittest.TestSuite([passed, passed]), {passed.id()})
        with redirect_stderr(StringIO()) as stderr:
            self.assertEqual(ci_contracts.run_contracts(unittest.TestSuite([passed, skipped]), {skipped.id()}), 1)
            self.assertIn(skipped.id(), stderr.getvalue())
            self.assertEqual(ci_contracts.run_contracts(unittest.TestSuite([passed, skipped]), {passed.id()}), 0)
