"""Run the source tooling contracts at their owning CI entry points."""
import argparse
from collections import Counter
import os
from pathlib import Path
import sys
import unittest

TESTS = Path(__file__).resolve().parent / "tests"

# These modules need Rust or the desktop runner's versioned SQLite.
DESKTOP_MODULES = {"test_build_info.py", "test_sqlite_history_fixture.py"}
EXTERNAL_MODULES = DESKTOP_MODULES | {"test_ci_policy.py", "test_installer_hook.py"}
PLATFORM_CASES = {
    "linux": {
        "test_release_identities.ReleaseIdentities.test_real_readonly_directory_requires_the_nested_file_mountpoint",
        "test_release_identities.ReleaseIdentities.test_native_guard_is_inherited_by_a_child_with_only_safe_invalid_probes",
        "test_dzc_package.PackageTests.test_flatpak_staging_has_both_skills_at_the_manifest_share_location",
    },
    "win32": {
        "test_dzc_package.PackageTests.test_portable_packages_both_skills_and_failed_resource_copy_preserves_previous_archive",
    },
}
BUILT_CLI_CASES = {
    "test_build_info.CliBuildInfoTests.test_version_stays_compatible_and_build_info_never_creates_history",
    "test_sqlite_history_fixture.SchemaTwentyFourWriterTests.test_cli_and_external_writer_keep_search_view_and_fts_consistent",
    "test_sqlite_history_fixture.SyntheticSeederTests.test_direct_sqlite_fixture_stays_deterministic_for_legacy_and_schema24",
    # The image seeder's dependencies are installed with the built-CLI fixtures.
    "test_sqlite_history_fixture.SyntheticSeederTests.test_direct_sqlite_fixture_stays_deterministic_for_legacy_without_cli",
}


def test_cases(suite):
    for item in suite:
        if isinstance(item, unittest.TestSuite):
            yield from test_cases(item)
        else:
            yield item


def required_cases(group, platform):
    if group == "cli":
        return BUILT_CLI_CASES
    if group == "desktop":
        return PLATFORM_CASES.get(platform, set())
    return set()


def source_suite(group, platform):
    loader = unittest.TestLoader()
    required = required_cases(group, platform)
    if group == "portable":
        modules = {source.name for source in TESTS.glob("test_*.py")} - EXTERNAL_MODULES
        excluded = set().union(*PLATFORM_CASES.values())
    elif group == "desktop":
        modules = DESKTOP_MODULES | {name.split(".")[0] + ".py" for name in required}
        excluded = BUILT_CLI_CASES
    elif group == "cli":
        modules = DESKTOP_MODULES
        excluded = set()
    else:
        raise ValueError(f"Unknown tooling contract group {group!r}")
    suite = unittest.TestSuite()
    for module in sorted(modules):
        discovered = loader.discover(str(TESTS), pattern=module)
        if loader.errors or not discovered.countTestCases():
            raise ValueError(f"Unable to discover tooling contracts in {module}: {loader.errors}")
        include_remaining = group == "portable" or (group == "desktop" and module in DESKTOP_MODULES)
        for case in test_cases(discovered):
            name = case.id()
            if name in required or (include_remaining and name not in excluded):
                suite.addTest(case)
    return suite


class ContractResult(unittest.TextTestResult):
    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        self.passed = Counter()

    def addSuccess(self, test):
        super().addSuccess(test)
        self.passed[test.id()] += 1


def run_contracts(suite, required):
    selected = Counter(case.id() for case in test_cases(suite))
    missing = sorted(name for name in required if selected[name] != 1)
    if missing:
        raise ValueError("Required tooling contracts must be selected exactly once: " + ", ".join(missing))
    result = unittest.TextTestRunner(verbosity=2, resultclass=ContractResult).run(suite)
    incomplete = sorted(name for name in required if result.passed[name] != 1)
    if incomplete:
        print("Required tooling contracts did not pass exactly once: " + ", ".join(incomplete), file=sys.stderr)
    return 0 if result.wasSuccessful() and result.testsRun > 0 and not incomplete else 1


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("group", choices=("portable", "desktop", "cli"))
    parser.add_argument("--binary", type=Path)
    args = parser.parse_args()
    if (args.group == "cli") != (args.binary is not None):
        parser.error("--binary is required for the cli group and available only for that group")
    if args.binary is not None:
        if not args.binary.is_file():
            parser.error(f"Built CLI binary does not exist: {args.binary}")
        os.environ["DZC_TEST_BIN"] = str(args.binary.resolve(strict=True))
    group = args.group
    suite = source_suite(group, sys.platform)
    return run_contracts(suite, required_cases(group, sys.platform))


if __name__ == "__main__":
    sys.exit(main())
