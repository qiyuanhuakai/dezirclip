from pathlib import Path
import io
import json
import os
import re
import runpy
import tempfile
import unittest
from unittest.mock import patch

from scripts import ci_policy

SHA = "1" * 40
RUN = 217
ATTEMPT = 2


class ExecutionContractTests(unittest.TestCase):
    driver = runpy.run_path(str(Path(__file__).resolve().parents[1] / "check-ci-executions.py"))

    def test_rust_receipts_reject_empty_skipped_duplicate_and_diagnostic_output(self):
        check = self.driver["require_rust_successes"]
        required = self.driver["LEASES"]
        results = [f"test {case} ... ok" for case in required]
        check(required, "running 2 tests\n" + "\n".join(results) + "\nsuccesses:\n")
        for output in (
            "running 0 tests",
            results[0] + f"\ntest {required[1]} ... ignored",
            "\n".join([*results, results[0]]),
            results[0] + "\nsuccesses:\n" + results[1],
        ):
            with self.subTest(output=output), self.assertRaisesRegex(RuntimeError, "one successful execution"):
                check(required, output)

    def test_unittest_receipts_count_executed_passes_and_reject_successful_skips(self):
        class Fixture(unittest.TestCase):
            def test_runs(self):
                pass

            @unittest.skip("the command reports success even if this case never ran")
            def test_skips(self):
                self.fail("the runner should skip this test")

        tests = unittest.defaultTestLoader.loadTestsFromTestCase(Fixture)
        result = unittest.TextTestRunner(stream=io.StringIO(), resultclass=self.driver["RecordedResult"]).run(tests)
        self.assertTrue(result.wasSuccessful())
        ran, skipped = Fixture("test_runs").id(), Fixture("test_skips").id()
        check = self.driver["require_named_successes"]
        check((ran,), result.passed)
        with self.assertRaisesRegex(RuntimeError, "test_skips"):
            check((ran, skipped), result.passed)


class GoDesktopCaseTests(unittest.TestCase):
    def test_required_go_scenarios_must_run_and_pass_exactly_once(self):
        for groups in (ci_policy.GO_CONTROLLER_CASES, ci_policy.GO_LIBRARY_CASES):
            all_passed = {
                (f"{ci_policy.GO_DESKTOP_MODULE}/{package}", case): ["pass"]
                for package, cases in groups.items()
                for case in cases
            }
            required = next(iter(all_passed))
            ci_policy.validate_go_cases(all_passed, groups)
            with self.assertRaisesRegex(ValueError, "missing"):
                ci_policy.validate_go_cases({}, groups)
            for statuses in ([], ["skip"], ["fail"], ["pass", "pass"]):
                with self.subTest(statuses=statuses), self.assertRaises(ValueError):
                    ci_policy.validate_go_cases({**all_passed, required: statuses}, groups)


def finished(mode, *, legacy_installer=False, prefix=""):
    return [
        dict(name=prefix + name, head_sha=SHA, run_id=RUN, run_attempt=ATTEMPT,
             status="completed", conclusion="success",
             steps=[dict(name=step, status="completed", conclusion="success") for step in steps])
        for name, steps in ci_policy.job_requirements(mode, legacy_installer).items()
    ]


class ModeTests(unittest.TestCase):
    def test_automatic_and_reusable_defaults(self):
        for event in ("push", "pull_request"):
            self.assertEqual(ci_policy.resolve_mode(event, {}), ("development", "release"))
        self.assertEqual(ci_policy.resolve_mode("push", {"source_acceptance": True, "full_validation": False}),
                         ("source-acceptance", "release"))
        for event in ("push", "workflow_dispatch"):
            self.assertEqual(ci_policy.resolve_mode(event, {
                "mode": "source-acceptance", "full_validation": True, "source_acceptance": False,
            }), ("source-acceptance", "release"))
        self.assertEqual(ci_policy.resolve_mode("workflow_dispatch", {}), ("full", "release"))
        self.assertEqual(ci_policy.resolve_mode("workflow_dispatch", {"full_validation": False}),
                         ("development", "release"))

    def test_focused_requests_override_the_legacy_full_default(self):
        for flag, mode in ci_policy.LEGACY_MODES.items():
            for full in (True, False):
                with self.subTest(flag=flag, full=full):
                    self.assertEqual(ci_policy.resolve_mode("workflow_dispatch", {flag: True, "full_validation": full}),
                                     (mode, "release"))

    def test_all_named_modes_and_windows_targets(self):
        for mode in ci_policy.NAMED_MODES - {"windows-crash"}:
            with self.subTest(mode=mode):
                self.assertEqual(ci_policy.resolve_mode("workflow_dispatch", {"mode": mode}), (mode, "release"))
        for target in ("service-startup", "surface"):
            self.assertEqual(ci_policy.resolve_mode("workflow_dispatch", {
                "mode": "windows-crash", "windows_crash_target": target,
            }), (f"windows-{target}" if target == "service-startup" else "windows-surface-crash", "release"))
        self.assertEqual(ci_policy.resolve_mode("workflow_dispatch", {
            "mode": "windows-crash", "windows_crash_target": "surface", "windows_crash_build_profile": "debug",
        }), ("windows-surface-crash", "debug"))

    def test_conflicts_are_rejected_before_selecting_jobs(self):
        for invalid in (
            {"mode": "surprise"},
            {"mode": "full", "macos_native_probe": True},
            {"source_acceptance": True, "windows_x64_mygo_test_package": True},
            {"windows_surface_performance": True, "windows_surface_crash_diagnostics": True},
            {"mode": "windows-crash"},
            {"mode": "windows-performance", "windows_crash_build_profile": "debug"},
            {"mode": "windows-crash", "windows_crash_target": "service-startup", "windows_crash_build_profile": "debug"},
            {"mode": "darwin-native", "windows_crash_target": "surface"},
        ):
            with self.subTest(invalid=invalid), self.assertRaises(ValueError):
                ci_policy.resolve_mode("workflow_dispatch", invalid)

    def test_desktop_matrix_is_the_exact_requested_slice(self):
        targets = {
            "full": ["linux-x86_64", "linux-aarch64", "windows-x86_64", "windows-aarch64"],
            "source-acceptance": ["linux-x86_64", "windows-x86_64"],
            "mygo-package": ["windows-x86_64"],
            "linux-release-inputs": ["linux-x86_64"],
        }
        for mode in ci_policy.ALL_MODES:
            self.assertEqual([row["name"] for row in ci_policy.desktop_targets(mode)], targets.get(mode, []))
        self.assertFalse(ci_policy.desktop_targets("full")[-1]["can_test"])

    def test_web_build_is_required_for_embedded_frontend_consumers(self):
        for mode, expected in {
            "full": ["linux-x86_64", "windows-x86_64"],
            "source-acceptance": ["linux-x86_64", "windows-x86_64"],
            "mygo-package": ["windows-x86_64"],
            "linux-release-inputs": ["linux-x86_64"],
        }.items():
            with self.subTest(mode=mode):
                rows = ci_policy.desktop_targets(mode)
                self.assertEqual([row["name"] for row in rows if row["build_web"]], expected)
                jobs = ci_policy.job_requirements(mode, False)
                self.assertEqual([row["name"] for row in rows if "Prepare actual frontend for native Surface acceptance"
                                  in jobs[f"Tauri backend ({row['name']})"]], expected)

    def test_desktop_focused_requests_keep_the_portable_tooling_contract_only(self):
        for mode in ("mygo-package", "linux-release-inputs"):
            jobs = ci_policy.job_requirements(mode, False)
            self.assertEqual(jobs["Frontend"], ("Test portable tooling and release contracts",))
            self.assertFalse(any(name.startswith(("Go development", "Rust development")) for name in jobs))

    def test_legacy_installer_is_conservative_with_no_reliable_diff(self):
        self.assertFalse(ci_policy.requires_legacy_installer("source-acceptance", "push", ""))
        self.assertTrue(ci_policy.requires_legacy_installer("development", "push", ""))
        with patch("scripts.ci_policy.subprocess.run") as git:
            git.return_value.returncode = 0
            self.assertFalse(ci_policy.requires_legacy_installer("development", "pull_request", SHA))
            self.assertEqual(git.call_args_list[-1].args[0][:5], ["git", "diff", "--quiet", SHA, "HEAD"])
            git.return_value.returncode = 128
            self.assertTrue(ci_policy.requires_legacy_installer("development", "pull_request", SHA))

    def test_manual_development_and_historical_installer_can_run_independently(self):
        event = "workflow_dispatch"
        for name, expected in (("development", False), ("legacy-mygo-installer", True), ("full", True)):
            with self.subTest(mode=name):
                mode, _ = ci_policy.resolve_mode(event, {"mode": name})
                installer = ci_policy.requires_legacy_installer(mode, event, "")
                self.assertEqual(installer, expected)
                requirements = ci_policy.job_requirements(mode, installer)
                self.assertEqual("MyGo installer acceptance" in requirements, expected)
                if name == "legacy-mygo-installer":
                    self.assertEqual(set(requirements), {"Select desktop acceptance targets", "MyGo installer acceptance"})


class AcceptanceTests(unittest.TestCase):
    def test_every_required_step_is_declared_in_a_workflow(self):
        workflows = Path(__file__).resolve().parents[2] / ".github" / "workflows"
        declared = {
            name
            for filename in ("ci.yml", "standalone-cli.yml", "flatpak.yml")
            for name in re.findall(r"^      - name: (.+)$", (workflows / filename).read_text(encoding="utf-8"), re.MULTILINE)
        }
        for mode in ci_policy.ALL_MODES:
            for profile in ("release", "debug"):
                for steps in ci_policy.job_requirements(mode, mode == "full", profile).values():
                    self.assertTrue(set(steps) <= declared, set(steps) - declared)

    def test_incomplete_github_job_pages_cannot_approve_ci(self):
        env = dict(GITHUB_REPOSITORY="test/ci", GITHUB_RUN_ID=str(RUN), GITHUB_RUN_ATTEMPT=str(ATTEMPT))
        for pages in (
            [{"total_count": 2, "jobs": [{"id": 1}]}],
            [{"total_count": 2, "jobs": [{"id": 1}, {"id": 1}]}],
        ):
            with self.subTest(pages=pages):
                with patch("scripts.ci_policy.subprocess.check_output", return_value=json.dumps(pages)):
                    with self.assertRaisesRegex(ValueError, "incomplete or duplicated"):
                        ci_policy.workflow_jobs(env, exact_attempt=True)

    def test_each_mode_passes_its_exact_job_set(self):
        for mode in ci_policy.ALL_MODES:
            with self.subTest(mode=mode):
                legacy = mode == "full"
                jobs = finished(mode, legacy_installer=legacy)
                report = ci_policy.evaluate(mode, legacy, jobs, SHA, RUN, ATTEMPT)
                self.assertTrue(all(row[-1] for row in report), report)

    def test_full_requires_each_nsis_scenario_and_current_mygo_package(self):
        jobs = finished("full", legacy_installer=True)
        jobs = [row for row in jobs if row["name"] != "Native NSIS (DeniedGuiUpgrade)"]
        windows = next(row for row in jobs if row["name"] == "Tauri backend (windows-x86_64)")
        windows["steps"][-1]["conclusion"] = "skipped"
        report = ci_policy.evaluate("full", True, jobs, SHA, RUN, ATTEMPT)
        self.assertIn(("Native NSIS (DeniedGuiUpgrade)", "required", "missing", False), report)
        self.assertIn("MyGo installer acceptance", ci_policy.job_requirements("full", False))
        self.assertIn(("Tauri backend (windows-x86_64) / Upload Windows x64 MyGo test installer",
                       "required", "skipped", False), report)

    def test_actual_failure_skip_and_cancellation_fail_the_requested_job(self):
        for status in ("failure", "skipped", "cancelled"):
            jobs = finished("darwin-native")
            jobs[-1]["conclusion"] = status
            report = ci_policy.evaluate("darwin-native", False, jobs, SHA, RUN, ATTEMPT)
            self.assertIn(("Darwin native foundations", "required", status, False), report)

    def test_source_checks_reject_previous_attempt_and_missing_matrix_row(self):
        prefix = "Source acceptance / "
        jobs = finished("source-acceptance", prefix=prefix)
        jobs[-1]["run_attempt"] -= 1
        jobs.pop(-2)
        report = ci_policy.evaluate("source-acceptance", False, jobs, SHA, RUN, ATTEMPT, prefix)
        self.assertIn(("Tauri backend (linux-x86_64)", "required", "missing", False), report)
        self.assertIn(("Tauri backend (windows-x86_64)", "required", "wrong run, attempt or source", False), report)

    def test_release_retry_uses_latest_jobs_and_binds_their_original_ids(self):
        mode, prefix = "source-acceptance", "Source acceptance / "
        needs = {key: {"result": "success"} for key in ci_policy.SOURCE_JOBS}
        needs["ci-desktop-plan"]["outputs"] = {
            "mode": mode, "legacy_installer": "false", "crash_profile": "release",
            "matrix": json.dumps({"include": ci_policy.desktop_targets(mode)}),
        }
        jobs = finished(mode, prefix=prefix)
        retained = jobs[0]
        retained.update(run_attempt=1, id=918)
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory)
            env = dict(DEPENDENCIES=json.dumps(needs), GITHUB_SHA=SHA, CI_REPORTED_SOURCE=SHA,
                       GITHUB_RUN_ID=str(RUN), GITHUB_RUN_ATTEMPT=str(ATTEMPT), RUNNER_TEMP=directory,
                       GITHUB_EVENT_NAME="push", GITHUB_REF_TYPE="tag", GITHUB_STEP_SUMMARY=str(path / "summary"),
                       GITHUB_OUTPUT=str(path / "output"),
                       GITHUB_WORKFLOW_REF="owner/repo/.github/workflows/release.yml@refs/tags/v1.0.0")
            with patch.dict(os.environ, env, clear=True), \
                    patch.object(ci_policy.subprocess, "check_output", return_value=SHA + "\n"), \
                    patch.object(ci_policy, "workflow_jobs", return_value=jobs) as read_jobs:
                ci_policy.summarize()
                self.assertEqual(read_jobs.call_args.kwargs, {"exact_attempt": True, "tag_retry": True})
                receipt = json.loads((path / "source-acceptance.json").read_text(encoding="utf-8"))
                self.assertEqual(receipt["reused_jobs"], {retained["name"]: {"id": 918, "run_attempt": 1}})
        for change in (dict(run_id=RUN + 1), dict(run_attempt=ATTEMPT + 1), dict(head_sha="f" * 40),
                       dict(conclusion="failure"), dict(conclusion="skipped")):
            with self.subTest(change=change):
                report = ci_policy.evaluate(mode, False, [{**retained, **change}, *jobs[1:]], SHA, RUN, ATTEMPT,
                                            prefix, tag_retry=True)
                self.assertFalse(all(row[-1] for row in report), report)

    def test_source_acceptance_requires_built_cli_contracts_on_native_runners(self):
        step = "Verify the built CLI identity and Schema 24 writes"
        jobs = finished("source-acceptance")
        for platform, conclusion in (("linux-x86_64", "missing"), ("windows-x86_64", "skipped")):
            name = f"Tauri backend ({platform})"
            job = next(row for row in jobs if row["name"] == name)
            cli_step = next(row for row in job["steps"] if row["name"] == step)
            if conclusion == "missing":
                job["steps"].remove(cli_step)
            else:
                cli_step["conclusion"] = conclusion
            report = ci_policy.evaluate("source-acceptance", False, jobs, SHA, RUN, ATTEMPT)
            self.assertIn((f"{name} / {step}", "required", conclusion, False), report)
        self.assertNotIn(step, ci_policy.job_requirements("full", True)["Tauri backend (windows-aarch64)"])

    def test_wayland_compositor_is_required_on_linux_for_release_source_and_full_ci(self):
        name = "Rust development (ubuntu-24.04, core-tests)"
        step = "Verify native Wayland clipboard against an isolated compositor"
        for mode in ("source-acceptance", "full"):
            for conclusion in ("missing", "skipped"):
                with self.subTest(mode=mode, conclusion=conclusion):
                    legacy = mode == "full"
                    jobs = finished(mode, legacy_installer=legacy)
                    job = next(row for row in jobs if row["name"] == name)
                    recorded = next(row for row in job["steps"] if row["name"] == step)
                    if conclusion == "missing":
                        job["steps"].remove(recorded)
                    else:
                        recorded["conclusion"] = conclusion
                    report = ci_policy.evaluate(mode, legacy, jobs, SHA, RUN, ATTEMPT)
                    self.assertIn((f"{name} / {step}", "required", conclusion, False), report)
        self.assertNotIn(step, ci_policy.job_requirements("development", False)[name])

    def test_linux_desktop_ci_requires_native_wayland_interaction_and_evidence(self):
        name = "Tauri backend (linux-x86_64)"
        steps = ("Build the private Wayland virtual pointer fixture",
                 "Verify Tauri and MyGo Native on an isolated Wayland desktop",
                 "Preserve Wayland desktop acceptance evidence")
        for mode in ci_policy.ALL_MODES:
            required = mode in ("full", "source-acceptance")
            with self.subTest(mode=mode):
                selected = [row["name"] for row in ci_policy.desktop_targets(mode) if row["wayland_desktop"]]
                self.assertEqual(selected, ["linux-x86_64"] if required else [])
            if not required:
                self.assertTrue(set(steps).isdisjoint(ci_policy.job_requirements(mode, False).get(name, ())))
                continue
            legacy = mode == "full"
            for step in steps:
                for conclusion in ("missing", "skipped"):
                    with self.subTest(mode=mode, step=step, conclusion=conclusion):
                        jobs = finished(mode, legacy_installer=legacy)
                        job = next(row for row in jobs if row["name"] == name)
                        recorded = next(row for row in job["steps"] if row["name"] == step)
                        if conclusion == "missing":
                            job["steps"].remove(recorded)
                        else:
                            recorded["conclusion"] = conclusion
                        report = ci_policy.evaluate(mode, legacy, jobs, SHA, RUN, ATTEMPT)
                        self.assertIn((f"{name} / {step}", "required", conclusion, False), report)

    def test_manual_source_acceptance_binds_both_release_and_direct_ci(self):
        mode = "source-acceptance"
        targets = ci_policy.desktop_targets(mode)
        needs = {key: {"result": "success"} for key in ci_policy.SOURCE_JOBS}
        needs["ci-desktop-plan"]["outputs"] = {
            "mode": mode, "legacy_installer": "false", "crash_profile": "release",
            "matrix": json.dumps({"include": targets}),
        }
        for file, prefix in (("release.yml", "Source acceptance / "), ("ci.yml", "")):
            with self.subTest(file=file), tempfile.TemporaryDirectory() as directory:
                path = Path(directory)
                env = dict(DEPENDENCIES=json.dumps(needs), GITHUB_SHA=SHA, CI_REPORTED_SOURCE=SHA,
                           GITHUB_RUN_ID=str(RUN), GITHUB_RUN_ATTEMPT=str(ATTEMPT), RUNNER_TEMP=directory,
                           GITHUB_EVENT_NAME="workflow_dispatch", GITHUB_STEP_SUMMARY=str(path / "summary"),
                           GITHUB_OUTPUT=str(path / "output"),
                           GITHUB_WORKFLOW_REF=f"owner/repo/.github/workflows/{file}@refs/heads/candidate")
                pending = finished(mode, prefix=prefix)
                linux = next(job for job in pending if job["name"] == prefix + "Tauri backend (linux-x86_64)")
                for step in linux["steps"]:
                    if step["name"] in ("Build standalone CLI and Service for desktop acceptance",
                                        "Verify MyGo Native history and clipboard on X11"):
                        step.update(status="pending", conclusion=None)
                self.assertTrue(any(step["status"] == "pending" for step in linux["steps"]))
                complete = finished(mode, prefix=prefix)
                with patch.dict(os.environ, env, clear=True), \
                        patch.object(ci_policy.subprocess, "check_output", return_value=SHA + "\n"), \
                        patch.object(ci_policy, "workflow_jobs", side_effect=[pending, complete]) as read_jobs, \
                        patch.object(ci_policy.time, "sleep") as wait_for_steps:
                    ci_policy.summarize()
                self.assertEqual(read_jobs.call_count, 2)
                wait_for_steps.assert_called_once_with(3)
                receipt = json.loads((path / "source-acceptance.json").read_text(encoding="utf-8"))
                self.assertEqual((receipt["source_revision"], receipt["run_id"], receipt["run_attempt"]),
                                 (SHA, RUN, ATTEMPT))
                self.assertEqual(receipt["desktop_targets"], ["linux-x86_64", "windows-x86_64"])

    def test_surface_crash_debug_mode_requires_the_debug_artifact(self):
        mode = "windows-surface-crash"
        report = ci_policy.evaluate(mode, False, finished(mode), SHA, RUN, ATTEMPT, crash_profile="debug")
        self.assertIn(("Windows Surface comparison or crash diagnostics / Build the exact debug Desktop and retain its symbol receipt",
                       "required", "missing", False), report)

    def test_development_accepts_an_unchanged_job_reused_by_github(self):
        jobs = finished("development")
        jobs[-1]["run_attempt"] -= 1
        report = ci_policy.evaluate("development", False, jobs, SHA, RUN, ATTEMPT)
        self.assertTrue(all(row[-1] for row in report), report)
        jobs[-1]["run_id"] -= 1
        report = ci_policy.evaluate("development", False, jobs, SHA, RUN, ATTEMPT)
        self.assertIn(("Rust development (windows-latest, desktop-check)", "required", "wrong run, attempt or source", False), report)

    def test_focused_modes_reject_accidentally_scheduled_full_jobs(self):
        jobs = finished("windows-performance") + [finished("full")[-1]]
        report = ci_policy.evaluate("windows-performance", False, jobs, SHA, RUN, ATTEMPT)
        self.assertIn(("Tauri backend (windows-aarch64)", "not_applicable", "success", False), report)
        jobs[-1]["conclusion"] = "skipped"
        self.assertTrue(all(row[-1] for row in ci_policy.evaluate("windows-performance", False, jobs, SHA, RUN, ATTEMPT)))


if __name__ == "__main__":
    unittest.main()
