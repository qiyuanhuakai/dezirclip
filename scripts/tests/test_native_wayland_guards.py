import hashlib
import importlib.util
import runpy
import zipfile
from pathlib import Path
import tempfile
import unittest
import json
import os
import subprocess
import sys
from unittest import mock

ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("native_wayland", ROOT / "test-native-wayland.py")
MODULE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MODULE)


class NativeWaylandGuards(unittest.TestCase):
    def test_startup_isolates_cold_launches_and_preserves_the_shared_budget(self):
        command = ["/usr/bin/dbus-run-session", "--", "desktop-startup.py"]
        for layer_shell in (False, True):
            with self.subTest(layer_shell=layer_shell), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                cases = ["history", "search"]
                if layer_shell:
                    cases.extend(["privacy", "settings", "ring"])
                    (root / "wtype").touch()
                sessions = []

                def run(label, args, env, timeout):
                    sessions.append(args)
                    expected_budget = (150 if layer_shell else 95) - len(sessions)
                    self.assertEqual(timeout, 30 if args[-1] == "sequence" else expected_budget)
                    MODULE.save(root / (label + ".json"), {args[-1]: args[-2]})

                with mock.patch.object(MODULE.time, "monotonic", side_effect=range(12)):
                    result = MODULE.verify_desktop_startup(root, run, command, {}, layer_shell)
                expected = [[*command, "--startup", app, case]
                            for app in ("dezirclip", "dzc-desktop") for case in cases]
                if layer_shell:
                    expected.append([*command, "--startup", "dzc-desktop", "sequence"])
                    self.assertEqual(result["dzc-desktop"]["sequence"], "dzc-desktop")
                self.assertEqual(sessions, expected)
                self.assertEqual(json.loads((root / "desktop-startup.json").read_text()), result)
                for app in ("dezirclip", "dzc-desktop"):
                    self.assertEqual(result[app]["history"], app)
                    self.assertEqual(result[app]["system_search_launcher"], {"search": app})
                    if layer_shell:
                        self.assertEqual(result[app]["quick_ring_docking"], {"ring": app})

    def test_profile_migrations_have_separate_sessions_and_both_are_required(self):
        command = ["/usr/bin/dbus-run-session", "--", "desktop-startup.py"]
        good = {"backup_picker_cancel": True, "profile_restart": True}
        editions = ("dezirclip", "dzc-desktop")
        for failed in (None, *editions):
            with self.subTest(failed=failed), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                sessions = []

                def run(label, args, env, timeout):
                    sessions.append(args)
                    status = good if args[-1] != failed else {**good, "profile_restart": False}
                    MODULE.save(root / (label + ".json"), status)

                if failed:
                    with self.assertRaisesRegex(RuntimeError, failed):
                        MODULE.verify_profile_migrations(root, run, command, {})
                    self.assertFalse((root / "profile-migration.json").exists())
                else:
                    result = MODULE.verify_profile_migrations(root, run, command, {})
                    self.assertEqual(result, dict.fromkeys(editions, good))
                    self.assertEqual(sessions, [[*command, "--profile-migration", app] for app in editions])

    def load_startup(self):
        spec = importlib.util.spec_from_file_location(
            "wayland_startup", ROOT / "native-wayland-fixture/desktop-startup.py")
        startup = importlib.util.module_from_spec(spec)
        repo = mock.MagicMock()
        repo.GLib.Error = RuntimeError
        repo.GLib.MainContext.default.return_value.pending.return_value = False
        with mock.patch.dict(sys.modules, {"gi": mock.Mock(), "gi.repository": repo}):
            spec.loader.exec_module(startup)

        return startup

    def test_tray_registration_and_settling_do_not_attach_the_parent_observer(self):
        startup = self.load_startup()
        resident = mock.Mock()
        resident.poll.return_value = None
        items = []
        startup.time = mock.Mock()
        startup.time.sleep.side_effect = lambda _: items.append("tray")
        startup.time.monotonic.return_value = 0
        self.assertEqual(startup.wait_for_tray(resident, items, "dzc-desktop"), ["tray"])
        startup.native_history_mapped = mock.Mock(side_effect=[True, False, True, True, True])
        startup.time.monotonic.side_effect = [0, 0, 0, .1, .2, .2, .3, .3, .5, .5]
        startup.wait_for_native_frame(resident, "trace", "not mapped")
        self.assertEqual(startup.native_history_mapped.call_count, 5)
        startup.Atspi.get_desktop.assert_not_called()
        startup.Atspi.init.assert_not_called()

    def test_native_history_observer_disables_child_caching_before_enumeration(self):
        startup = self.load_startup()
        desktop = startup.Atspi.get_desktop.return_value
        app = mock.Mock()
        def child_count():
            desktop.set_cache_mask.assert_called_once_with(startup.Atspi.Cache.NONE)
            desktop.clear_cache.assert_called_once_with()
            return 1
        desktop.get_child_count.side_effect = child_count
        desktop.get_child_at_index.return_value = app
        startup.connect_accessibility(live_tree=True)
        app.set_cache_mask.assert_called_once_with(startup.Atspi.Cache.NONE)
        app.clear_cache.assert_called_once_with()

    def test_cold_observer_requires_real_history_and_hides_once(self):
        startup = self.load_startup()
        trace = startup.FIXTURE / "dzc-desktop-startup.log"
        original = {"pid": 82, "surface_role": "xdg-toplevel"}
        startup.connect_accessibility = mock.Mock()
        startup.history_surface = mock.Mock(return_value=original)
        startup.activate_mapped_native = mock.Mock()
        startup.main_window = mock.Mock(return_value=None)
        startup.mapped_layers = mock.Mock(return_value=[])
        startup.visible_control = mock.Mock(return_value=None)
        self.assertEqual(startup.observe_and_hide_native("pointer"), (original, 0, 0))
        startup.connect_accessibility.assert_called_once_with(live_tree=True)
        startup.activate_mapped_native.assert_called_once_with(None, "Hide", trace, "pointer")
        startup.visible_control.assert_called_once_with(startup.MARKER)
        startup.history_surface.assert_called_once_with(trace)

    def test_native_history_ignores_pointer_probe_and_waits_for_a_committed_buffer(self):
        startup = self.load_startup()
        startup.main_window = mock.Mock(return_value=None)
        trace = mock.Mock()
        create = ('zwlr_layer_shell_v1@35.get_layer_surface(new id zwlr_layer_surface_v1@48, '
                  'wl_surface@36, nil, 3, "DezirClip MyGo")\n')
        commit = "wl_surface@36.attach(wl_buffer@66, 0, 0)\nwl_surface@36.commit()\n"
        history = create + "zwlr_layer_surface_v1@48.set_anchor(5)\n"
        probe = create + "zwlr_layer_surface_v1@48.set_anchor(15)\n" + commit
        destroyed = "zwlr_layer_surface_v1@48.destroy()\n"
        previous = history + commit + destroyed
        for pending in (previous, previous + probe, previous + probe + destroyed + history):
            trace.read_text.return_value = pending
            self.assertFalse(startup.native_history_mapped(trace))
        trace.read_text.return_value = previous + probe + destroyed + history + commit
        self.assertTrue(startup.native_history_mapped(trace))

    def test_remapped_history_requires_live_marker_beyond_retired_sibling(self):
        startup = self.load_startup()
        desktop = startup.Atspi.get_desktop.return_value
        app = mock.Mock()
        desktop.get_child_count.return_value = 2
        desktop.get_child_at_index.side_effect = [RuntimeError("retired popup"), app]
        startup.mapped_layers = mock.Mock(return_value=["DezirClip MyGo"])
        startup.main_window = mock.Mock(return_value=None)
        row = mock.Mock()
        row.get_application.return_value.get_process_id.return_value = 92
        startup.visible_control = mock.Mock(side_effect=[None, row])
        resident = mock.Mock()
        resident.poll.return_value = None
        result = startup.wait(resident, lambda: startup.history_surface("trace"), "History unavailable")
        app.clear_cache.assert_called_once_with()
        self.assertEqual(result["pid"], 92)
        self.assertEqual(startup.visible_control.call_args_list, [mock.call(startup.MARKER)] * 2)

    def test_native_back_reacquires_a_replaced_node_only_until_dispatch(self):
        startup = self.load_startup()
        resident = mock.Mock()
        resident.poll.return_value = None
        stale, current = mock.Mock(), mock.Mock()
        for node in (stale, current):
            node.get_interfaces.return_value = ["Component"]
        startup.visible_control = mock.Mock(side_effect=[stale, current])
        startup.click_native_control = mock.Mock(side_effect=[False, True])
        self.assertTrue(startup.activate_mapped_native(resident, "Back", "trace", "pointer"))
        self.assertEqual(startup.click_native_control.call_args_list, [
            mock.call(stale, "trace", "pointer", origin=None), mock.call(current, "trace", "pointer", origin=None)])

        current.get_interfaces.return_value = ["Action"]
        startup.visible_control = mock.Mock(return_value=current)
        startup.Atspi.Action.do_action.return_value = False
        with self.assertRaisesRegex(RuntimeError, "Native action rejected"):
            startup.activate_mapped_native(resident, "Back", "trace", "pointer")
        startup.Atspi.Action.do_action.assert_called_once_with(current, 0)

    def test_wait_for_mapping_does_not_initialize_the_accessibility_client(self):
        startup = self.load_startup()
        resident = mock.Mock()
        resident.poll.return_value = None
        mapped = mock.Mock(side_effect=[False, True])
        self.assertTrue(startup.wait(resident, mapped, "full ring", accessibility=False))
        startup.Atspi.get_desktop.assert_not_called()
        startup.connect_accessibility()
        startup.Atspi.init.assert_called_once_with()
        startup.Atspi.get_desktop.assert_called_once_with(0)
        resident.poll.return_value = 1
        with self.assertRaisesRegex(RuntimeError, "desktop exited"):
            startup.wait(resident, mapped, "full ring", accessibility=False)

    def test_ring_rechecks_full_geometry_after_replacing_an_unclicked_row(self):
        startup = self.load_startup()
        resident = mock.Mock()
        resident.poll.return_value = None
        full = (420, 140, 440, 440)
        startup.quick_ring_geometry = mock.Mock(side_effect=[full, (0, 140, 224, 440), full])
        stale, live = mock.Mock(), mock.Mock()
        for node in (stale, live):
            node.get_interfaces.return_value = ["Component"]
        startup.visible_control = mock.Mock(side_effect=[stale, live])
        startup.click_native_control = mock.Mock(side_effect=[False, True])
        self.assertTrue(startup.activate_mapped_native(resident, "row", "trace", "pointer", ring_rect=full))
        self.assertEqual(startup.quick_ring_geometry.call_count, 3)
        self.assertEqual(startup.click_native_control.call_args_list, [
            mock.call(node, "trace", "pointer", origin=full[:2]) for node in (stale, live)])

    def test_native_keyboard_only_activates_the_live_focused_control_once(self):
        startup = self.load_startup()
        old, new = mock.Mock(), mock.Mock()
        old.get_state_set.return_value.contains.return_value = False
        new.get_state_set.return_value.contains.return_value = True
        resolve = mock.Mock(side_effect=[old, None, new])
        with mock.patch.object(startup, "subprocess") as commands:
            self.assertTrue(startup.activate_native_keyboard(resolve, {}))
        self.assertEqual([call.args[0][4] for call in commands.run.call_args_list], ["Tab", "Return"])
        commands.Popen.return_value.terminate.assert_called_once()

    def test_drag_helper_is_pointer_only_without_touching_the_tested_renderer(self):
        startup = self.load_startup()
        env = {"GTK_A11Y": "atspi", "GTK_MODULES": "gail:atk-bridge", "WAYLAND_DEBUG": "client",
               "WAYLAND_DISPLAY": "wayland-fixture"}
        original = env.copy()
        helper = startup.drag_source_environment(env)
        self.assertEqual(env, original)
        self.assertEqual(helper["WAYLAND_DISPLAY"], env["WAYLAND_DISPLAY"])
        self.assertEqual((helper["NO_AT_BRIDGE"], helper["GTK_MODULES"], helper["GTK_A11Y"]), ("1", "", "none"))

    def test_native_favorites_targets_the_renderer_tab_before_file_drag(self):
        startup = self.load_startup()
        resident = mock.Mock()
        resident.poll.return_value = None
        emoji, other, tab, add = [mock.Mock() for _ in range(4)]
        renderer = emoji.get_application.return_value
        renderer.get_process_id.return_value = 82
        other.get_application.return_value.get_process_id.return_value = 83
        tab.get_application.return_value = renderer
        startup.visible_control = mock.Mock(side_effect=[emoji, emoji, other, tab, add])
        startup.native_component = mock.Mock(return_value=True)
        startup.click_native_control = mock.Mock(return_value=True)
        startup.history_origin = mock.Mock(return_value=(674, 228))
        startup.open_native_favorites(resident, "trace", "pointer")
        startup.visible_control.assert_any_call("Favorites", exact=True, role=startup.Atspi.Role.PAGE_TAB,
                                                root=renderer, limit=400)
        self.assertEqual([call.args[0] for call in startup.click_native_control.call_args_list], [emoji, tab])
        startup.visible_control.assert_called_with("Add emoji", exact=True, root=renderer, limit=400)

    def test_ocr_waits_for_history_after_one_committed_back_press(self):
        startup = self.load_startup()
        resident = mock.Mock()
        resident.poll.return_value = None
        startup.point_at = mock.Mock()
        startup.wait_for_native_frame = mock.Mock()
        startup.history_origin = mock.Mock(return_value=(674, 228))
        startup.history_surface = mock.Mock(side_effect=[None, {"pid": 82}])
        back = mock.Mock()
        startup.visible_control = mock.Mock(side_effect=[back, back, None, None, None])
        startup.click_native_control = mock.Mock(return_value=True)
        startup.return_from_native_quick_settings(resident, "trace", "pointer")
        startup.wait_for_native_frame.assert_called_once()
        startup.history_origin.assert_called_once_with("trace", committed=True)
        startup.click_native_control.assert_called_once_with(back, "trace", "pointer", origin=(674, 228))
        self.assertEqual(startup.history_surface.call_count, 2)

        startup.visible_control = mock.Mock(return_value=None)
        startup.history_surface = mock.Mock(return_value={"pid": 82})
        startup.return_from_native_quick_settings(resident, "trace", "pointer")
        startup.click_native_control.assert_called_once()

    def test_ocr_toggle_rechecks_position_before_switching_to_keyboard(self):
        startup = self.load_startup()
        resident = mock.Mock()
        resident.poll.return_value = None
        resolve = mock.Mock(return_value="new")
        startup.history_origin = mock.Mock(side_effect=[(0, 0), (10, 20)])
        startup.click_native_control = mock.Mock(side_effect=[False, True])
        startup.activate_native_keyboard = mock.Mock(return_value=True)
        args = (resident, "old", resolve, "trace", "pointer", {})
        self.assertTrue(startup.activate_ocr_toggle(*args))
        self.assertEqual(startup.click_native_control.call_args_list, [
            mock.call("old", "trace", "pointer", origin=(0, 0)),
            mock.call("new", "trace", "pointer", origin=(10, 20))])
        startup.activate_native_keyboard.assert_not_called()
        startup.history_origin = mock.Mock(return_value=(10, 20))
        startup.click_native_control = mock.Mock(return_value=False)
        self.assertTrue(startup.activate_ocr_toggle(*args))
        startup.activate_native_keyboard.assert_called_once_with(resolve, {})

    def test_retired_ocr_control_requires_reacquisition_and_a_live_desktop(self):
        startup = self.load_startup()
        retired = RuntimeError("atspi_error: Process is defunct (1)")
        retired.domain, retired.message = "atspi_error", "Process is defunct"
        node = mock.Mock()
        node.get_interfaces.return_value = ["Component"]
        node.get_application.return_value.get_process_id.side_effect = retired
        self.assertFalse(startup.click_native_control(node, None, None))
        resident = mock.Mock()
        resident.poll.return_value = 1
        lookup = mock.Mock()
        with self.assertRaisesRegex(RuntimeError, "desktop exited"):
            startup.wait(resident, lookup, "Missing OCR toggle")
        lookup.assert_not_called()

        retired.message = "Unexpected transport failure"
        with self.assertRaises(RuntimeError):
            startup.click_native_control(node, None, None)

    def test_focused_editor_proof_requires_both_actions_from_each_desktop(self):
        editions = ("dezirclip", "dzc-desktop")
        cases = ("sequential_paste_into_focused_editor", "history_paste_into_focused_editor")
        MODULE.require_focused_editor_results({edition: dict.fromkeys(cases, "passed") for edition in editions})
        for edition in editions:
            for case in cases:
                with self.subTest(edition=edition, case=case):
                    report = {key: dict.fromkeys(cases, "passed") for key in editions}
                    del report[edition][case]
                    with self.assertRaisesRegex(RuntimeError, f"{edition} must pass {case}"):
                        MODULE.require_focused_editor_results(report)
                    report[edition][case] = "skipped"
                    with self.assertRaisesRegex(RuntimeError, f"{edition} must pass {case}"):
                        MODULE.require_focused_editor_results(report)

    def private_prefix(self, parent):
        prefix = parent / "dezirclip-private-runtime"
        prefix.mkdir()
        (prefix / "lib").mkdir()
        (prefix / "dezirclip-isolated-compositor-prefix").write_text(MODULE.MARKER)
        return prefix

    def symlink(self, link, target, directory=False):
        try:
            link.symlink_to(target, target_is_directory=directory)
        except OSError as error:
            self.skipTest("Symlink creation is unavailable on this host: " + str(error))

    def test_runtime_directory_links_are_checked_before_regular_files(self):
        for nested in (False, True):
            with self.subTest(nested=nested), tempfile.TemporaryDirectory() as directory:
                parent = Path(directory).resolve(strict=True)
                prefix = self.private_prefix(parent)
                outside = parent / "outside-library"
                outside.mkdir()
                (outside / "synthetic.so").write_bytes(b"must not be read")
                link = prefix / "lib/alias" if nested else prefix / "lib"
                if not nested:
                    link.rmdir()
                self.symlink(link, outside, directory=True)
                actual_digest = MODULE.digest
                def confined_digest(path):
                    if not Path(path).resolve().is_relative_to(prefix):
                        raise AssertionError("escape must fail before hashing its bytes")
                    return actual_digest(path)
                with mock.patch.object(MODULE, "PRIVATE_RUNTIME_PARENT", parent), \
                     mock.patch.object(MODULE, "digest", side_effect=confined_digest):
                    with self.assertRaisesRegex(ValueError, "escapes"):
                        MODULE.private_libraries(prefix)

    def test_in_tree_directory_links_are_explicitly_rejected_instead_of_omitted(self):
        with tempfile.TemporaryDirectory() as directory:
            parent = Path(directory).resolve(strict=True)
            prefix = self.private_prefix(parent)
            actual = prefix / "actual"
            actual.mkdir()
            (actual / "synthetic.so").write_bytes(b"same namespace")
            self.symlink(prefix / "lib/alias", actual, directory=True)
            with mock.patch.object(MODULE, "PRIVATE_RUNTIME_PARENT", parent), \
                 self.assertRaisesRegex(ValueError, "directory symlinks"):
                MODULE.private_libraries(prefix)

    def test_allowed_file_links_hash_bytes_and_retargeting_while_escape_is_rejected(self):
        with tempfile.TemporaryDirectory() as directory:
            parent = Path(directory).resolve(strict=True)
            prefix = self.private_prefix(parent)
            actual = prefix / "lib/synthetic.so.1"
            actual.write_bytes(b"first bytes")
            link = prefix / "lib/synthetic.so"
            self.symlink(link, Path("synthetic.so.1"))
            with mock.patch.object(MODULE, "PRIVATE_RUNTIME_PARENT", parent):
                _, first = MODULE.private_libraries(prefix)
                actual.write_bytes(b"second bytes")
                _, second = MODULE.private_libraries(prefix)
                self.assertNotEqual(first, second)
                other = prefix / "lib/synthetic.so.2"
                other.write_bytes(b"second bytes")
                _, before_retarget = MODULE.private_libraries(prefix)
                link.unlink()
                self.symlink(link, Path("synthetic.so.2"))
                _, after_retarget = MODULE.private_libraries(prefix)
                self.assertNotEqual(before_retarget, after_retarget)
                key = "runtime/" + str(link.relative_to(prefix))
                self.assertEqual(after_retarget[key]["resolved_path"], str(other.resolve()))
                outside = parent / "outside.so"
                outside.write_bytes(b"outside bytes")
                link.unlink()
                self.symlink(link, outside)
                with self.assertRaisesRegex(ValueError, "escapes"):
                    MODULE.private_libraries(prefix)

    def test_library_link_guards_reach_their_assertions_under_a_temporary_root_alias(self):
        temporary_directory = tempfile.TemporaryDirectory
        with temporary_directory() as directory:
            root = Path(directory).resolve(strict=True)
            actual = root / "actual-temporary-root"
            actual.mkdir()
            alias = root / "alias-temporary-root"
            self.symlink(alias, actual, directory=True)
            self.assertNotEqual(alias, alias.resolve(strict=True))
            def under_alias(*args, **kwargs):
                return temporary_directory(*args, dir=alias, **kwargs)
            # Exercise the original three test bodies, including confinement
            # before hashing, byte changes, retargeting and directory rejection.
            with mock.patch.object(tempfile, "TemporaryDirectory", side_effect=under_alias):
                self.test_runtime_directory_links_are_checked_before_regular_files()
                self.test_in_tree_directory_links_are_explicitly_rejected_instead_of_omitted()
                self.test_allowed_file_links_hash_bytes_and_retargeting_while_escape_is_rejected()

    def test_disconnect_wait_timeout_keeps_partial_output_case_and_stops_owned_children(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            runtime = root / "runtime"
            runtime.mkdir()
            compositor = subprocess.Popen([sys.executable, "-c", "import time; time.sleep(30)"],
                                          stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            command = [sys.executable, "-c", "import sys,time,pathlib; pathlib.Path(sys.argv[1]).write_text('ready'); print('disconnect stdout',flush=True); print('disconnect stderr',file=sys.stderr,flush=True); time.sleep(30)", str(runtime / "disconnect-ready")]
            cases = []
            try:
                with self.assertRaises(subprocess.TimeoutExpired):
                    MODULE.run_disconnect(root, runtime, command, compositor, dict(os.environ), cases, timeout=.1, ready_timeout=5)
            finally:
                MODULE.stop_owned(compositor)
            record = json.loads((root / "disconnect.result.json").read_text())
            self.assertEqual(cases, [record])
            self.assertEqual(record["status"], "timeout")
            self.assertEqual(record["phase"], "disconnect_wait")
            self.assertEqual(record["command"], command)
            self.assertEqual(record["timeout_seconds"], .1)
            self.assertIsNone(record["exit_code"])
            self.assertIsNotNone(record["final_exit_code"])
            self.assertIsNotNone(compositor.poll())
            self.assertIn(b"disconnect stdout", (root / "disconnect.stdout.log").read_bytes())
            self.assertIn(b"disconnect stderr", (root / "disconnect.stderr.log").read_bytes())

    def test_disconnect_early_exit_is_also_a_structured_failure(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            command = [sys.executable, "-c", "import sys; print('early failure',flush=True); sys.exit(7)"]
            cases = []
            with self.assertRaisesRegex(RuntimeError, "without private owner readiness"):
                MODULE.run_disconnect(root, root, command, None, dict(os.environ), cases, ready_timeout=5)
            self.assertEqual(cases[0]["status"], "failed")
            self.assertEqual(cases[0]["phase"], "readiness")
            self.assertEqual(cases[0]["exit_code"], 7)
            self.assertEqual(cases[0]["final_exit_code"], 7)
            self.assertIn(b"early failure", (root / "disconnect.stdout.log").read_bytes())

    def test_disconnect_success_keeps_its_exact_command_and_completed_status(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            command = [sys.executable, "-c", "import pathlib,sys,time;pathlib.Path(sys.argv[1]).write_text('ready');time.sleep(.05)", str(root / "disconnect-ready")]
            cases = []
            MODULE.run_disconnect(root, root, command, None, dict(os.environ), cases, ready_timeout=5)
            self.assertEqual(cases[0]["status"], "completed")
            self.assertEqual(cases[0]["command"], command)
            self.assertEqual(cases[0]["exit_code"], 0)
            self.assertEqual(cases[0]["final_exit_code"], 0)

    def test_inner_and_outer_timeouts_preserve_real_partial_output_and_case(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            command = [sys.executable, "-c", "import sys,time; print('synthetic stdout',flush=True); print('synthetic stderr',file=sys.stderr,flush=True); time.sleep(10)"]
            for label in ["inner-case", "outer"]:
                cases = []
                with self.assertRaises(subprocess.TimeoutExpired):
                    MODULE.run_logged(root, label, command, dict(os.environ), timeout=1, cases=cases)
                self.assertIn(b"synthetic stdout", (root / (label + ".stdout.log")).read_bytes())
                self.assertIn(b"synthetic stderr", (root / (label + ".stderr.log")).read_bytes())
                receipt = json.loads((root / (label + ".result.json")).read_text())
                self.assertEqual(receipt, cases[0])
                self.assertEqual(receipt["status"], "timeout")
                self.assertEqual(receipt["command"], command)
                self.assertEqual(receipt["timeout_seconds"], 1)
                self.assertIsNone(receipt["exit_code"])

    def test_timeout_output_accepts_text_bytes_and_missing_streams(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            error = subprocess.TimeoutExpired(["synthetic-command"], .05, output="text output", stderr=b"byte error")
            with mock.patch.object(MODULE.subprocess, "run", side_effect=error), self.assertRaises(subprocess.TimeoutExpired):
                MODULE.run_logged(root, "mixed", ["synthetic-command"], None, timeout=.05)
            self.assertEqual((root / "mixed.stdout.log").read_bytes(), b"text output")
            self.assertEqual((root / "mixed.stderr.log").read_bytes(), b"byte error")
            error = subprocess.TimeoutExpired(["synthetic-command"], .05)
            with mock.patch.object(MODULE.subprocess, "run", side_effect=error), self.assertRaises(subprocess.TimeoutExpired):
                MODULE.run_logged(root, "empty", ["synthetic-command"], None, timeout=.05)
            self.assertEqual((root / "empty.stdout.log").read_bytes(), b"")
            self.assertEqual((root / "empty.stderr.log").read_bytes(), b"")

    def test_unmarked_or_broad_runtime_mount_is_rejected(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "lib").mkdir()
            with self.assertRaises(ValueError):
                MODULE.private_libraries(root)
        with self.assertRaises((ValueError, FileNotFoundError)):
            MODULE.private_libraries(Path("/"))

    def test_directory_is_not_an_executable_input(self):
        with tempfile.TemporaryDirectory() as directory:
            with self.assertRaises(ValueError):
                MODULE.checked_file(directory)

    def test_prepare_never_launches_a_process_or_creates_output(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            binary = root / "synthetic-input"
            binary.write_bytes(b"not executed")
            output = root / "must-not-exist"
            arguments = ["tool", "--test-binary", str(binary), "--cli", str(binary), "--compositor", str(binary),
                         "--swaymsg", str(binary), "--protocol-fixture", str(binary), "--expected-protocol", "ext", "--output", str(output)]
            with mock.patch("sys.argv", arguments), mock.patch.object(MODULE.subprocess, "run", side_effect=AssertionError("no process in preparation")), mock.patch("builtins.print"):
                MODULE.main()
            self.assertFalse(output.exists())

    def test_output_overwrite_is_rejected_before_any_subprocess(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            binary = root / "synthetic-input"
            binary.write_bytes(b"not executed")
            arguments = ["tool", "--test-binary", str(binary), "--cli", str(binary), "--compositor", str(binary),
                         "--swaymsg", str(binary), "--protocol-fixture", str(binary), "--expected-protocol", "wlr", "--output", str(root), "--execute"]
            with mock.patch("sys.argv", arguments), mock.patch.object(MODULE.subprocess, "run", side_effect=AssertionError("guard before launch")):
                with self.assertRaises(ValueError):
                    MODULE.main()


class GnomeExtensionPackaging(unittest.TestCase):
    def setUp(self):
        self.source = ROOT.parent / "integrations/gnome-shell"
        self.install = runpy.run_path(str(self.source / "install.py"))

    def test_linux_resources_form_an_installable_offline_extension(self):
        tauri = ROOT.parent / "src-tauri"
        resources = json.loads((tauri / "tauri.linux.conf.json").read_text(encoding="utf-8"))["bundle"]["resources"]
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            for relative, target in resources.items():
                if target.startswith("gnome-shell/"):
                    destination = root / target
                    destination.parent.mkdir(parents=True, exist_ok=True)
                    destination.write_bytes((tauri / relative).read_bytes())
            installer = runpy.run_path(str(root / "gnome-shell/install.py"))
            first, second = root / "first.zip", root / "second.zip"
            with mock.patch("subprocess.run", side_effect=AssertionError("archive cannot register an extension")):
                installer["pack"](first)
                self.install["pack"](second)
                self.assertEqual(first.read_bytes(), second.read_bytes())
                with self.assertRaises(FileExistsError):
                    installer["pack"](first)
            with zipfile.ZipFile(first) as extension:
                self.assertEqual(sorted(extension.namelist()), ["extension.js", "metadata.json"])
                metadata = json.loads(extension.read("metadata.json"))
                self.assertEqual(metadata["uuid"], "dezirclip@qiyuanhuakai.github.io")
                self.assertNotIn("dezirclip-clients", metadata)

    def test_appimage_registration_only_pins_the_selected_build(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            appdir = root / "image"
            appdir.mkdir()
            archive = root / "extension.zip"
            with self.assertRaises(ValueError):
                self.install["pack"](archive, appdir)
            clients = {}
            for relative in ("usr/bin/dezirclip", "usr/lib/DezirClip-MyGo/dzc-service", "usr/bin/unrelated"):
                path = appdir / relative
                path.parent.mkdir(exist_ok=True, parents=True)
                path.write_bytes(relative.encode())
                if path.name != "unrelated":
                    clients["/" + relative] = hashlib.sha256(path.read_bytes()).hexdigest()
            self.install["pack"](archive, appdir)
            with zipfile.ZipFile(archive) as extension:
                self.assertEqual(json.loads(extension.read("metadata.json"))["dezirclip-clients"], clients)


if __name__ == "__main__":
    unittest.main()
