import ctypes
import importlib.util
import json
import os
from pathlib import Path
from types import SimpleNamespace
import unittest
from unittest.mock import patch


SPEC = importlib.util.spec_from_file_location('surface_target', Path(__file__).with_name('native-windows-surface-target.py'))
TARGET = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(TARGET)


class Mouse(ctypes.Structure):
    _fields_ = [('dx', ctypes.c_long), ('dy', ctypes.c_long), ('mouseData', ctypes.c_ulong),
                ('dwFlags', ctypes.c_ulong), ('time', ctypes.c_ulong), ('dwExtraInfo', ctypes.c_size_t)]


class Input(ctypes.Structure):
    _fields_ = [('type', ctypes.c_ulong), ('mi', Mouse)]


class Keyboard(ctypes.Structure):
    _fields_ = [('wVk', ctypes.c_ushort), ('wScan', ctypes.c_ushort), ('dwFlags', ctypes.c_ulong),
                ('time', ctypes.c_ulong), ('dwExtraInfo', ctypes.c_size_t)]


class KeyboardInput(ctypes.Structure):
    _fields_ = [('type', ctypes.c_ulong), ('ki', Keyboard)]


class FakeUser:
    def __init__(self):
        self.pid, self.thread, self.parent, self.hit = os.getpid(), 7, 10, 20
        self.exists, self.visible, self.enabled, self.iconic = True, True, True, False
        self.sent, self.focus_received, self.calls, self.input = 3, True, 0, []
        self.foreground, self.focus = 30, 0
        self.point_probes = []

    def GetWindowThreadProcessId(self, window, pid):
        pid._obj.value = 100 if window == 30 else self.pid
        return 8 if window == 30 else self.thread

    def IsWindow(self, window): return self.exists
    def IsWindowVisible(self, window): return self.visible
    def IsWindowEnabled(self, window): return self.enabled
    def IsIconic(self, window): return self.iconic
    def GetForegroundWindow(self): return self.foreground
    def GetParent(self, window): return self.parent if window == 20 else 0
    def GetAncestor(self, window, flag): return self.parent if window == 20 else window
    def GetWindow(self, window, flag): return 0

    def GetClassNameW(self, window, name, length):
        name.value = {10: 'Static', 20: 'Edit', 30: 'MyGoWindow'}.get(window, 'Other')
        return len(name.value)

    def GetWindowRect(self, window, rect):
        rect._obj.left, rect._obj.top, rect._obj.right, rect._obj.bottom = 0, 0, 100, 100
        return True

    def GetClientRect(self, window, rect):
        rect._obj.left, rect._obj.top, rect._obj.right, rect._obj.bottom = 0, 0, 560, 42
        return True

    def ClientToScreen(self, window, point):
        point._obj.x += -1800
        point._obj.y += 400
        return True

    def GetSystemMetrics(self, index):
        return {76: -1920, 77: 0, 78: 3840, 79: 1080}[index]

    def WindowFromPoint(self, point):
        self.point_probes.append((point.x, point.y))
        return self.hit

    def SendInput(self, count, inputs, size):
        self.calls += 1
        self.input = [(item.type, item.mi.dx, item.mi.dy, item.mi.dwFlags) for item in inputs]
        if self.focus_received:
            self.foreground, self.focus = 10, 20
        return self.sent


def fixture():
    # Bypass Native.__init__: these tests never load user32 or execute native input.
    native = TARGET.Native.__new__(TARGET.Native)
    native.user, native.kernel = FakeUser(), SimpleNamespace(GetCurrentThreadId=lambda: 7)
    native.desktop, native.window_thread_id, native.alternate, native.alternate_edit = 50, 7, 10, 20
    native.root = Path(__file__).parent / 'synthetic-native-root'
    surface = {'pid': 100, 'image': str(native.root / 'candidate/dzc-surface.exe'), 'running': True,
               'creation_time_100ns': '123', 'original_handle_retained': True}
    native.tree = lambda: [surface]
    native.process = lambda pid: surface
    native.Input, native.Mouse = Input, Mouse
    native.pump_messages = lambda: None
    native.focus_snapshot = lambda: {'foreground_hwnd': native.user.foreground, 'own_thread_focus_hwnd': native.user.focus}
    return native


class AlternateClickTests(unittest.TestCase):
    def test_one_batch_click_prefers_original_left_point_and_real_focus_result(self):
        native = fixture()
        receipt = native.click_alternate()
        self.assertEqual(native.user.calls, 1)
        self.assertEqual(receipt['screen_point'], [-1792, 421])
        self.assertEqual(receipt['hit_hwnd'], 20)
        self.assertEqual(receipt['after'], {'foreground_hwnd': 10, 'own_thread_focus_hwnd': 20})
        self.assertEqual([item[0] for item in native.user.input], [0, 0, 0])
        self.assertEqual([item[3] for item in native.user.input], [0xC001, 2, 4])
        self.assertEqual(list(native.user.input[0][1:3]), receipt['absolute_point'])
        self.assertEqual(len(native.user.point_probes), 4)
        self.assertEqual(receipt['click_plan']['selected_index'], 0)
        self.assertEqual(receipt['click_plan']['recheck']['hit']['parent_hwnd'], 10)
        self.assertNotIn('title', receipt['click_plan']['recheck']['hit'])

    def test_readonly_right_candidate_is_used_when_only_original_left_is_covered(self):
        native = fixture()
        def hit(point):
            native.user.point_probes.append((point.x, point.y))
            return 99 if point.x == -1792 else 20
        native.user.WindowFromPoint = hit
        receipt = native.click_alternate()
        self.assertEqual(receipt['screen_point'], [-1248, 421])
        self.assertEqual(receipt['click_plan']['selected_index'], 1)
        self.assertEqual((len(native.user.point_probes), native.user.calls), (4, 1))

    def test_changed_foreground_during_probes_never_sends_or_replans(self):
        native = fixture()
        def hit(point):
            native.user.point_probes.append((point.x, point.y))
            if len(native.user.point_probes) == 3:
                native.user.foreground = 99
            return 20
        native.user.WindowFromPoint = hit
        with self.assertRaisesRegex(RuntimeError, 'changed before input'):
            native.click_alternate()
        self.assertEqual((len(native.user.point_probes), native.user.calls), (4, 0))

    def test_changed_selected_hit_identity_during_recheck_never_sends(self):
        native = fixture()
        def hit(point):
            native.user.point_probes.append((point.x, point.y))
            if len(native.user.point_probes) == 4:
                native.user.parent = 99
            return 20
        native.user.WindowFromPoint = hit
        with self.assertRaisesRegex(RuntimeError, 'changed before input'):
            native.click_alternate()
        self.assertEqual((len(native.user.point_probes), native.user.calls), (4, 0))

    def test_unbound_or_wrong_caller_thread_never_sends_input(self):
        for change in ('unbound', 'wrong-thread'):
            with self.subTest(change=change):
                native = fixture()
                if change == 'unbound': native.desktop = None
                else: native.kernel.GetCurrentThreadId = lambda: 8
                with self.assertRaises(RuntimeError): native.click_alternate()
                self.assertEqual(native.user.calls, 0)

    def test_foreground_requires_the_retained_original_surface_process(self):
        for field, value in (('original_handle_retained', False), ('running', False), ('image', 'unrelated.exe')):
            with self.subTest(field=field):
                native = fixture()
                native.process(100)[field] = value
                with self.assertRaisesRegex(RuntimeError, 'not foreground'):
                    native.click_alternate()
                self.assertEqual((len(native.user.point_probes), native.user.calls), (0, 0))

    def test_changed_window_identity_or_unavailable_editor_never_sends_input(self):
        for field, value in [('pid', os.getpid() + 1), ('thread', 8), ('parent', 99), ('exists', False),
                             ('visible', False), ('enabled', False), ('iconic', True), ('hit', 99), ('hit', 0)]:
            with self.subTest(field=field, value=value):
                native = fixture()
                setattr(native.user, field, value)
                with self.assertRaises(RuntimeError): native.click_alternate()
                self.assertEqual(native.user.calls, 0)

    def test_partial_input_is_not_retried(self):
        native = fixture()
        native.user.sent = 2
        with self.assertRaisesRegex(RuntimeError, 'incomplete'): native.click_alternate()
        self.assertEqual(native.user.calls, 1)

    def test_missing_focus_fails_without_extra_input_or_activation(self):
        native = fixture()
        native.user.focus_received = False
        with patch.object(TARGET.time, 'monotonic', side_effect=[0, 3]):
            with self.assertRaisesRegex(RuntimeError, 'did not focus'): native.click_alternate()
        self.assertEqual(native.user.calls, 1)

    def test_normalized_points_map_back_to_exact_pixels_with_negative_origin(self):
        for width, height in [(1, 1), (1920, 1080), (3840, 2160), (65536, 65536)]:
            for offset_x, offset_y in [(0, 0), (width // 2, height // 2), (width - 1, height - 1)]:
                x, y = TARGET.absolute_mouse_point(-1920 + offset_x, -1080 + offset_y, -1920, -1080, width, height)
                self.assertTrue(0 <= x <= 65535 and 0 <= y <= 65535)
                self.assertEqual((x * width // 65536, y * height // 65536), (offset_x, offset_y))

    def test_invalid_desktop_or_outside_point_is_rejected(self):
        for args in [(0, 0, 0, 0, 0, 100), (0, 0, 0, 0, 100, 65537),
                     (-1, 0, 0, 0, 100, 100), (100, 0, 0, 0, 100, 100),
                     (0, -1, 0, 0, 100, 100), (0, 100, 0, 0, 100, 100)]:
            with self.subTest(args=args), self.assertRaises(RuntimeError): TARGET.absolute_mouse_point(*args)


class KeyboardDiagnosticTests(unittest.TestCase):
    def fixture(self):
        native = fixture()
        native.target, native.edit, native.Input, native.Keyboard = 10, 20, KeyboardInput, Keyboard
        native.performance_mode = False
        native.user.GetFocus = lambda: native.user.focus
        native.observe = lambda: {'foreground': {'hwnd': 10}, 'processes': []}
        native.user.foreground, native.user.focus = 10, 20
        native.user.key_reads = []
        native.user.key_phase, native.user.key_accepted = 0, 8

        def key_state(vk):
            native.user.key_reads.append((native.user.key_phase, vk))
            return ({0x10: -32767, 0x11: 1} if native.user.key_phase == 0 else {0x2D: -32768, 0x79: 1}).get(vk, 0)

        def send(count, inputs, size):
            native.user.calls += 1
            native.user.input = [(item.ki.wVk, item.ki.wScan, item.ki.dwFlags) for item in inputs]
            native.user.key_phase = 1
            return native.user.key_accepted

        native.user.GetAsyncKeyState, native.user.SendInput = key_state, send
        return native

    def test_fixed_high_bit_snapshots_do_not_change_or_repeat_the_input_batch(self):
        native = self.fixture()
        with patch.object(TARGET.time, 'monotonic_ns', side_effect=[100, 110, 120, 130, 140, 150]):
            receipt = native.keys({'role': 'target', 'key': 'hotkey'})
        self.assertEqual(native.user.calls, 1)
        self.assertEqual(native.user.input, [(17, 0, 0), (18, 0, 0), (16, 0, 0), (121, 0, 0),
                                             (121, 0, 2), (16, 0, 2), (18, 0, 2), (17, 0, 2)])
        expected_keys = [16, 17, 18, 160, 161, 162, 163, 164, 165, 91, 92, 45, 121]
        self.assertEqual(native.user.key_reads, [(phase, vk) for phase in (0, 1) for vk in expected_keys])
        self.assertEqual((receipt['input_monotonic_ns'], receipt['input_returned_monotonic_ns']), ('120', '130'))
        self.assertEqual((receipt['keyboard_before']['began_monotonic_ns'], receipt['keyboard_before']['completed_monotonic_ns']), ('100', '110'))
        self.assertEqual((receipt['keyboard_after']['began_monotonic_ns'], receipt['keyboard_after']['completed_monotonic_ns']), ('140', '150'))
        self.assertTrue(receipt['keyboard_before']['down']['shift'])
        self.assertFalse(receipt['keyboard_before']['down']['control'], 'The low pressed-since bit is not down state')
        self.assertTrue(receipt['keyboard_after']['down']['insert'])
        self.assertFalse(receipt['keyboard_after']['down']['f10'])
        self.assertIn('not an atomic state or message-delivery acknowledgement', receipt['keyboard_before']['scope'])

    def test_performance_hotkey_waits_for_shift_release_then_sends_one_chord(self):
        native = self.fixture()
        native.performance_mode = True
        native.pump_messages = lambda: setattr(native.user, 'key_phase', 2)
        native.user.GetAsyncKeyState = lambda vk: -32768 if native.user.key_phase == 0 and vk == 0x10 else 0
        with patch.object(TARGET.time, 'sleep') as wait:
            receipt = native.keys({'role': 'target', 'key': 'hotkey'})
        wait.assert_called_once_with(.005)
        self.assertTrue(receipt['keyboard_initial']['down']['shift'])
        self.assertFalse(any(receipt['keyboard_before']['down'].values()))
        self.assertEqual((native.user.calls, receipt['sent']), (1, 8))

    def test_performance_hotkey_stops_before_input_if_keys_or_focus_are_unsafe(self):
        for stalled in (True, False):
            with self.subTest(stalled=stalled):
                native = self.fixture()
                native.performance_mode = True
                if not stalled:
                    native.user.focus = 0
                    native.user.GetAsyncKeyState = lambda vk: 0
                with patch.object(TARGET.time, 'monotonic', side_effect=[0, 1]):
                    with self.assertRaisesRegex(RuntimeError, 'did not release' if stalled else 'lost focus'):
                        native.keys({'role': 'target', 'key': 'hotkey'})
                self.assertEqual(native.user.calls, 0)

    def test_partial_input_preserves_failure_and_never_retries_or_inserts_releases(self):
        native = self.fixture()
        native.user.key_accepted = 7
        with self.assertRaisesRegex(RuntimeError, 'complete original input'):
            native.keys({'role': 'target', 'key': 'hotkey'})
        self.assertEqual(native.user.calls, 1)
        self.assertEqual(len(native.user.input), 8)
        self.assertEqual(len(native.user.key_reads), 26)

    def test_unowned_or_empty_input_does_not_read_keyboard_state(self):
        for request in ({'role': 'unowned', 'key': 'hotkey'}, {'role': 'target'}):
            native = self.fixture()
            with self.assertRaises(RuntimeError): native.keys(request)
            self.assertEqual(native.user.calls, 0)
            self.assertEqual(native.user.key_reads, [])

    def test_owned_key_message_timestamps_preserve_bounded_capture_and_original_procedure(self):
        native = self.fixture()
        native.window_procedures, native.focus_messages = {}, TARGET.deque(maxlen=64)
        native.callback_errors, native.window_callback = TARGET.deque(maxlen=8), lambda callback: callback
        native.user.GetFocus = lambda: native.user.focus
        native.user.GetWindowLongPtrW = lambda window, index: 40
        native.user.SetWindowLongPtrW = lambda window, index, address: 40
        delegated = []
        native.user.CallWindowProcW = lambda *args: delegated.append(args) or 42
        with patch.object(TARGET.ctypes, 'cast', return_value=SimpleNamespace(value=41)):
            native.install_window_procedure(20, 'target-edit')
        callback = native.window_procedures[20]['callback']
        with patch.object(TARGET.time, 'monotonic_ns', side_effect=range(100, 166)):
            for message in [0x0100, 0x0101, 0x0104, 0x0105, 0x0302, *([0x0100] * 61)]:
                self.assertEqual(callback(20, message, 16, 0), 42)
        self.assertEqual(len(native.focus_messages), 64)
        self.assertEqual(len(delegated), 66)
        self.assertEqual(native.focus_messages[-1]['observed_monotonic_ns'], '165')
        self.assertEqual(native.focus_messages[0]['message'], 0x0104)
        self.assertTrue(all(item['role'] == 'target-edit' and item['hwnd'] == 20 for item in native.focus_messages))
        self.assertEqual(list(native.callback_errors), [])


class OwnershipCleanupTests(unittest.TestCase):
    def fixture(self, failure=None):
        class Memory(ctypes.Structure):
            _fields_ = [('cb', ctypes.c_ulong), ('WorkingSetSize', ctypes.c_size_t), ('PrivateUsage', ctypes.c_size_t)]
        native = TARGET.Native.__new__(TARGET.Native)
        native.root, native.desktop, native.target, native.alternate = Path('fake-root'), None, 0, 0
        native.Memory, native.handles, native.identities, native.validated_owned_handles = Memory, {}, {}, {}
        native.read_only_candidates = set()
        native.binding_attempted_pid, native.binding_error = None, None
        calls, live = [], {500: True, 600: True, 700: True}
        expected = str((native.root / 'candidate/dezirclip.exe').resolve())

        def times(handle, created, exited, kernel, user):
            if failure == 'times': return False
            created._obj.dwLowDateTime = handle
            return True

        def code(handle, output):
            calls.append(('exit', handle))
            output._obj.value = 259 if live[handle] else 1
            return True

        def image(handle, flags, name, size):
            if failure == 'image': return False
            name.value = expected if failure != 'wrong-image' and handle == 500 else 'unvalidated-image'
            return True

        def terminate(handle, code):
            calls.append(('terminate', handle, code)); live[handle] = False; return True

        native.kernel = SimpleNamespace(OpenProcess=lambda access, inherit, pid: pid * 10,
            GetProcessTimes=times, GetExitCodeProcess=code, QueryFullProcessImageNameW=image,
            TerminateProcess=terminate, WaitForSingleObject=lambda handle, milliseconds: 0,
            CloseHandle=lambda handle: calls.append(('close', handle)) or True)
        native.psapi = SimpleNamespace(GetProcessMemoryInfo=lambda *args: True)
        native.user = SimpleNamespace(IsWindow=lambda window: False)
        native.tree = lambda: []
        return native, calls

    def test_wrong_image_bind_is_close_only_and_cannot_claim_cleanup_or_restore(self):
        native, calls = self.fixture('wrong-image')
        with self.assertRaisesRegex(RuntimeError, 'Desktop original image differs'): native.bind(50)
        self.assertIsNone(native.desktop)
        self.assertEqual(native.validated_owned_handles, {})
        saved = []
        with patch.object(TARGET, 'save', side_effect=lambda path, value: saved.append(value)):
            with self.assertRaisesRegex(RuntimeError, 'Unvalidated'): native.cleanup()
        self.assertFalse(any(call[0] == 'terminate' for call in calls))
        self.assertIn(('close', 500), calls)
        self.assertIsNone(saved[0]['remaining_owned_processes'])
        self.assertFalse(saved[0]['discovery_complete'])
        self.assertEqual(saved[0]['unvalidated_handles_closed'], [50])

    def test_incomplete_first_identity_is_never_authorized_to_terminate(self):
        for failure, message in [('times', 'process times unavailable'), ('image', 'Owned image unavailable')]:
            with self.subTest(failure=failure):
                native, calls = self.fixture(failure)
                with patch.object(TARGET.ctypes, 'get_last_error', return_value=5, create=True):
                    with self.assertRaisesRegex(RuntimeError, message): native.bind(50)
                self.assertEqual(native.identities, {})
                self.assertEqual(native.validated_owned_handles, {})
                with patch.object(TARGET, 'save') as saved:
                    with self.assertRaisesRegex(RuntimeError, 'Unvalidated'): native.cleanup()
                self.assertFalse(any(call[0] == 'terminate' for call in calls))
                self.assertIn(('close', 500), calls)
                self.assertIsNone(saved.call_args.args[1]['remaining_owned_processes'])

    def test_image_failure_records_first_error_without_another_native_query(self):
        native, calls = self.fixture('image')
        order = []
        original_times, original_exit = native.kernel.GetProcessTimes, native.kernel.GetExitCodeProcess
        native.kernel.GetProcessTimes = lambda *args: order.append('times') or original_times(*args)
        native.kernel.GetExitCodeProcess = lambda *args: order.append('exit') or original_exit(*args)
        native.kernel.QueryFullProcessImageNameW = lambda *args: order.append('image') or False
        native.psapi.GetProcessMemoryInfo = lambda *args: self.fail('Memory must not follow incomplete identity')
        with patch.object(TARGET.ctypes, 'get_last_error', side_effect=lambda: order.append('last-error') or 87, create=True):
            with self.assertRaisesRegex(RuntimeError, 'Owned image unavailable: ') as raised:
                native.process(50, phase='tree')
        detail = json.loads(str(raised.exception).split(': ', 1)[1])
        self.assertEqual(order, ['times', 'exit', 'image', 'last-error'])
        self.assertEqual(detail, {'pid': 50, 'phase': 'tree', 'api': 'QueryFullProcessImageNameW',
            'winerror': 87, 'buffer_capacity_chars': 32768, 'observed_exit_code': 259,
            'creation_time_100ns': '500', 'had_retained_handle': False,
            'had_cached_identity': False, 'validated_certificate_matches': False})
        self.assertEqual(calls, [('exit', 500)])
        self.assertEqual(native.identities, {})
        self.assertEqual(native.validated_owned_handles, {})

    def test_running_cached_identity_still_fails_without_exit_reread_or_reauthentication(self):
        native, calls = self.fixture()
        native.bind(50)
        identity = dict(native.identities[50])
        certificate = dict(native.validated_owned_handles[50])
        calls.clear()
        native.kernel.QueryFullProcessImageNameW = lambda *args: False
        with patch.object(TARGET.ctypes, 'get_last_error', return_value=6, create=True):
            with self.assertRaisesRegex(RuntimeError, 'Owned image unavailable: ') as raised:
                native.process(50, phase='authenticated-tree')
        detail = json.loads(str(raised.exception).split(': ', 1)[1])
        self.assertTrue(detail['had_retained_handle'])
        self.assertTrue(detail['had_cached_identity'])
        self.assertTrue(detail['validated_certificate_matches'])
        self.assertEqual(detail['observed_exit_code'], 259)
        self.assertEqual(calls, [('exit', 500)])
        self.assertEqual(native.identities[50], identity)
        self.assertEqual(native.validated_owned_handles[50], certificate)

    def test_new_terminal_candidate_image_failure_remains_uncertified_and_close_only(self):
        native, calls = self.fixture('image')
        native.kernel.GetExitCodeProcess = lambda handle, output: setattr(output._obj, 'value', 1) or True
        with patch.object(TARGET.ctypes, 'get_last_error', return_value=5, create=True):
            with self.assertRaisesRegex(RuntimeError, 'Owned image unavailable: ') as raised:
                native.process(50, phase='tree' * 1000)
        detail = json.loads(str(raised.exception).split(': ', 1)[1])
        self.assertEqual(detail['observed_exit_code'], 1)
        self.assertEqual(len(detail['phase']), 64)
        self.assertLess(len(str(raised.exception).encode()), 1024)
        self.assertFalse(detail['had_cached_identity'])
        self.assertFalse(detail['validated_certificate_matches'])
        with patch.object(TARGET, 'save') as saved:
            with self.assertRaisesRegex(RuntimeError, 'Unvalidated'): native.cleanup()
        self.assertEqual(saved.call_args.args[1]['unvalidated_handles_closed'], [50])
        self.assertIsNone(saved.call_args.args[1]['remaining_owned_processes'])
        self.assertFalse(any(call[0] == 'terminate' for call in calls))

    def test_existing_terminal_cached_image_fallback_retains_its_original_behavior(self):
        native, calls = self.fixture()
        original = native.bind(50)
        native.kernel.GetExitCodeProcess = lambda handle, output: setattr(output._obj, 'value', 1) or True
        native.kernel.QueryFullProcessImageNameW = lambda *args: False
        with patch.object(TARGET.ctypes, 'get_last_error', return_value=5, create=True):
            observed = native.process(50)
        self.assertFalse(observed['running'])
        self.assertEqual(observed['exit_code'], 1)
        self.assertEqual(observed['image'], original['image'])
        self.assertEqual(observed['creation_time_100ns'], original['creation_time_100ns'])

    def test_diagnostic_handles_incomplete_certificate_without_masking_original_image_error(self):
        native, calls = self.fixture('image')
        native.identities[50] = {'image': 'cached-image'}
        native.validated_owned_handles[50] = {'handle': 500}
        with patch.object(TARGET.ctypes, 'get_last_error', return_value=87, create=True):
            with self.assertRaisesRegex(RuntimeError, 'Owned image unavailable: ') as raised:
                native.process(50, phase=None)
        detail = json.loads(str(raised.exception).split(': ', 1)[1])
        self.assertEqual(detail['winerror'], 87)
        self.assertEqual(detail['phase'], 'invalid_phase')
        self.assertFalse(detail['validated_certificate_matches'])
        self.assertEqual(calls, [('exit', 500)])

    def test_failed_open_retains_failed_binding_even_without_any_opened_handle(self):
        native, calls = self.fixture()
        native.kernel.OpenProcess = lambda *args: 0
        with patch.object(TARGET.ctypes, 'get_last_error', return_value=5, create=True):
            with self.assertRaisesRegex(RuntimeError, 'Cannot retain'): native.bind(50)
        self.assertEqual(native.handles, {})
        with patch.object(TARGET, 'save') as saved:
            with self.assertRaisesRegex(RuntimeError, 'ownership validation failed'): native.cleanup()
        self.assertIsNone(saved.call_args.args[1]['remaining_owned_processes'])
        self.assertFalse(saved.call_args.args[1]['discovery_complete'])
        self.assertFalse(any(call[0] == 'terminate' for call in calls))
        with self.assertRaisesRegex(RuntimeError, 'One original Desktop binding'): native.bind(50)

    def test_full_original_bind_authenticates_the_exact_handle_and_identity(self):
        native, calls = self.fixture()
        original = native.bind(50)
        self.assertEqual(native.validated_owned_handles[50], {'handle': 500,
            'identity': {'image': original['image'], 'creation_time_100ns': original['creation_time_100ns']}})
        with patch.object(TARGET, 'save'):
            receipt = native.cleanup()
        self.assertIn(('terminate', 500, 1), calls)
        self.assertEqual(receipt['remaining_owned_processes'], [])
        self.assertEqual(receipt['unvalidated_pids'], [])

    def test_mixed_authenticated_and_pending_handles_only_terminate_the_authenticated_object(self):
        native, calls = self.fixture()
        native.bind(50)
        native.process(60, phase='tree')
        native.tree = lambda: (_ for _ in ()).throw(RuntimeError('discovery failed'))
        with patch.object(TARGET, 'save') as saved:
            with self.assertRaisesRegex(RuntimeError, 'discovery failed'): native.cleanup()
        self.assertIn(('terminate', 500, 1), calls)
        self.assertNotIn(('terminate', 600, 1), calls)
        self.assertIn(('close', 600), calls)
        receipt = saved.call_args.args[1]
        self.assertEqual(receipt['forced_cleanup_pids'], [50])
        self.assertEqual(receipt['unvalidated_pids'], [60])
        self.assertIsNone(receipt['remaining_owned_processes'])

    def test_a_changed_handle_does_not_inherit_an_earlier_authentication(self):
        native, calls = self.fixture()
        native.bind(50)
        native.handles[50] = 600
        with patch.object(TARGET, 'save'):
            with self.assertRaisesRegex(RuntimeError, 'Unvalidated'): native.cleanup()
        self.assertFalse(any(call[0] == 'terminate' for call in calls))
        self.assertIn(('close', 600), calls)

    def attach_tree(self, native, snapshots=None):
        class Entry(ctypes.Structure):
            _fields_ = [('dwSize', ctypes.c_ulong), ('th32ProcessID', ctypes.c_ulong), ('th32ParentProcessID', ctypes.c_ulong)]
        native.ProcessEntry = Entry
        native.test_snapshot_calls = 0
        snapshots = snapshots or [[(50, 1), (60, 50)]]
        entries, cursor, snapshot_index = [[]], [0], [-1]
        def fill(output):
            if cursor[0] >= len(entries[0]): return False
            output._obj.th32ProcessID, output._obj.th32ParentProcessID = entries[0][cursor[0]]
            return True
        def first(snapshot, output): cursor[0] = 0; return fill(output)
        def next_entry(snapshot, output): cursor[0] += 1; return fill(output)
        def snapshot(*args):
            native.test_snapshot_calls += 1
            snapshot_index[0] += 1
            entries[0] = snapshots[min(snapshot_index[0], len(snapshots) - 1)]
            return 900
        native.kernel.CreateToolhelp32Snapshot = snapshot
        native.kernel.Process32FirstW, native.kernel.Process32NextW = first, next_entry
        native.test_snapshot_error = 18
        original_snapshot = TARGET.Native.parent_snapshot.__get__(native)
        def parent_snapshot():
            with patch.object(TARGET.ctypes, 'get_last_error', side_effect=lambda: native.test_snapshot_error, create=True):
                return original_snapshot()
        native.parent_snapshot = parent_snapshot
        native.tree = TARGET.Native.tree.__get__(native)

    def change_creation(self, native, values):
        original = native.kernel.GetProcessTimes
        def times(handle, created, *args):
            result = original(handle, created, *args)
            if handle in values: created._obj.dwLowDateTime = values[handle]
            return result
        native.kernel.GetProcessTimes = times

    def test_candidate_before_all_original_roots_is_closed_without_authentication_or_termination(self):
        native, calls = self.fixture()
        native.bind(50)
        self.attach_tree(native)
        self.change_creation(native, {600: 100})
        self.assertEqual([item['pid'] for item in native.tree()], [50])
        self.assertEqual(set(native.validated_owned_handles), {50})
        self.assertNotIn(60, native.handles)
        self.assertTrue(native.preexisting_exclusions[0]['close_confirmed'])
        self.assertEqual(native.last_tree_scope['candidate_pids'], [50, 60])
        with patch.object(TARGET, 'save') as saved:
            native.cleanup()
        self.assertIn(('terminate', 500, 1), calls)
        self.assertNotIn(('terminate', 600, 1), calls)
        self.assertIn(('close', 600), calls)
        self.assertEqual(saved.call_args.args[1]['remaining_owned_processes'], [])

    def test_generation_is_checked_on_each_edge_not_just_against_the_root(self):
        native, calls = self.fixture()
        native.bind(50)
        self.attach_tree(native, [[(50, 1), (60, 50), (70, 60)]])
        self.change_creation(native, {700: 550})
        with self.assertRaisesRegex(RuntimeError, 'Parent PID generation'): native.tree()
        self.assertEqual(set(native.validated_owned_handles), {50})
        with patch.object(TARGET, 'save'):
            with self.assertRaises(RuntimeError): native.cleanup()
        self.assertFalse(any(call[0] == 'terminate' and call[1] in (600, 700) for call in calls))

    def test_first_snapshot_entry_cannot_authenticate_a_reused_pid_opened_afterwards(self):
        native, calls = self.fixture()
        native.bind(50)
        self.attach_tree(native, [[(50, 1), (60, 50)], [(50, 1), (60, 99)]])
        with self.assertRaisesRegex(RuntimeError, 'parent PID changed'): native.tree()
        self.assertEqual(set(native.validated_owned_handles), {50})
        native.tree = lambda: (_ for _ in ()).throw(RuntimeError('ownership unconfirmed'))
        with patch.object(TARGET, 'save') as saved:
            with self.assertRaisesRegex(RuntimeError, 'ownership unconfirmed'): native.cleanup()
        self.assertNotIn(('terminate', 600, 1), calls)
        self.assertEqual(saved.call_args.args[1]['unvalidated_handles_closed'], [60])

    def test_missing_second_snapshot_candidate_cannot_be_promoted(self):
        native, _ = self.fixture()
        native.bind(50)
        self.attach_tree(native, [[(50, 1), (60, 50)], [(50, 1)]])
        with self.assertRaisesRegex(RuntimeError, 'disappeared'): native.tree()
        self.assertEqual(set(native.validated_owned_handles), {50})

    def test_second_snapshot_confirmation_is_bound_to_the_captured_handle_and_identity(self):
        for changed in ('handle', 'identity'):
            with self.subTest(changed=changed):
                native, _ = self.fixture()
                native.bind(50)
                self.attach_tree(native)
                original = native.kernel.CreateToolhelp32Snapshot
                def snapshot(*args):
                    result = original(*args)
                    if native.test_snapshot_calls == 2:
                        if changed == 'handle': native.handles[60] = 700
                        else: native.identities[60] = {**native.identities[60], 'creation_time_100ns': '700'}
                    return result
                native.kernel.CreateToolhelp32Snapshot = snapshot
                with self.assertRaisesRegex(RuntimeError, 'retained handle or identity changed'): native.tree()
                self.assertEqual(set(native.validated_owned_handles), {50})

    def test_later_bad_generation_preserves_only_previously_authenticated_objects(self):
        native, calls = self.fixture()
        native.bind(50)
        self.attach_tree(native)
        native.tree()
        self.attach_tree(native, [[(50, 1), (60, 50), (70, 60)]])
        self.change_creation(native, {700: 550})
        with self.assertRaisesRegex(RuntimeError, 'Parent PID generation'): native.tree()
        self.assertEqual(set(native.validated_owned_handles), {50, 60})
        with patch.object(TARGET, 'save'):
            with self.assertRaisesRegex(RuntimeError, 'Parent PID generation'): native.cleanup()
        self.assertIn(('terminate', 500, 1), calls)
        self.assertIn(('terminate', 600, 1), calls)
        self.assertNotIn(('terminate', 700, 1), calls)

    def terminal_exit(self, native, handle, exit_code=0):
        original = native.kernel.GetExitCodeProcess
        original_times = native.kernel.GetProcessTimes
        def code(current, output):
            if current == handle:
                output._obj.value = exit_code
                return True
            return original(current, output)
        def times(current, created, exited, kernel, user):
            result = original_times(current, created, exited, kernel, user)
            if current == handle:
                kernel._obj.dwLowDateTime, user._obj.dwLowDateTime = 41, 59
            return result
        native.kernel.GetExitCodeProcess = code
        native.kernel.GetProcessTimes = times

    def test_authenticated_terminal_original_keeps_counters_without_a_current_parent_edge(self):
        for second in ([ (50, 1) ], [ (50, 1), (60, 99) ]):
            for exit_code in (0, 17):
                with self.subTest(second=second, exit_code=exit_code):
                    native, calls = self.fixture()
                    native.bind(50)
                    self.attach_tree(native)
                    native.tree()
                    authenticated = dict(native.validated_owned_handles[60])
                    self.terminal_exit(native, 600, exit_code)
                    terminal = native.process(60)
                    self.attach_tree(native, [[(50, 1), (60, 50)], second])
                    values = native.tree()
                    self.assertEqual(next(item for item in values if item['pid'] == 60), terminal)
                    self.assertFalse(terminal['running'])
                    self.assertEqual(terminal['exit_code'], exit_code)
                    self.assertEqual((terminal['cpu_kernel_100ns'], terminal['cpu_user_100ns']), (41, 59))
                    self.assertEqual(native.validated_owned_handles[60], authenticated)
                    self.assertEqual(native.test_snapshot_calls, 2)
                    self.assertFalse(any(call[0] == 'terminate' for call in calls))

    def test_new_terminal_candidate_is_not_authorized_by_disappearing_or_changed_parent(self):
        for second in ([ (50, 1) ], [ (50, 1), (60, 99) ]):
            with self.subTest(second=second):
                native, calls = self.fixture()
                native.bind(50)
                self.terminal_exit(native, 600)
                self.attach_tree(native, [[(50, 1), (60, 50)], second])
                with self.assertRaisesRegex(RuntimeError, 'parent PID changed or disappeared'): native.tree()
                self.assertEqual(set(native.validated_owned_handles), {50})
                native.tree = lambda: (_ for _ in ()).throw(RuntimeError('ownership unconfirmed'))
                with patch.object(TARGET, 'save') as saved:
                    with self.assertRaisesRegex(RuntimeError, 'ownership unconfirmed'): native.cleanup()
                self.assertNotIn(('terminate', 600, 1), calls)
                self.assertIn(('close', 600), calls)
                self.assertEqual(saved.call_args.args[1]['unvalidated_handles_closed'], [60])

    def test_authenticated_live_original_keeps_current_state_when_parent_snapshots_change(self):
        for second in ([ (50, 1) ], [ (50, 1), (60, 99) ]):
            with self.subTest(second=second):
                native, _ = self.fixture()
                native.bind(50)
                self.attach_tree(native)
                native.tree()
                self.attach_tree(native, [[(50, 1), (60, 50)], second])
                observed = next(item for item in native.tree() if item['pid'] == 60)
                self.assertTrue(observed['running'])
                self.assertEqual(observed['creation_time_100ns'], '600')
                self.assertEqual(native.validated_owned_handles[60]['handle'], 600)
                self.assertEqual(native.test_snapshot_calls, 2)

    def test_terminal_original_never_bypasses_changed_handle_identity_or_authentication_slot(self):
        for changed in ('handle', 'identity', 'authentication'):
            with self.subTest(changed=changed):
                native, _ = self.fixture()
                native.bind(50)
                self.attach_tree(native)
                native.tree()
                self.terminal_exit(native, 600)
                self.attach_tree(native, [[(50, 1), (60, 50)], [(50, 1)]])
                original = native.kernel.CreateToolhelp32Snapshot
                def snapshot(*args):
                    result = original(*args)
                    if native.test_snapshot_calls == 2:
                        if changed == 'handle': native.handles[60] = 700
                        elif changed == 'identity': native.identities[60] = {**native.identities[60], 'creation_time_100ns': '700'}
                        else: native.validated_owned_handles[60] = {'handle': 700, 'identity': dict(native.identities[60])}
                    return result
                native.kernel.CreateToolhelp32Snapshot = snapshot
                with self.assertRaisesRegex(RuntimeError, 'Authenticated retained handle, identity or certificate changed'): native.tree()

    def test_authenticated_terminal_parent_does_not_promote_a_new_bad_generation(self):
        native, calls = self.fixture()
        native.bind(50)
        self.attach_tree(native)
        native.tree()
        self.terminal_exit(native, 600)
        self.change_creation(native, {700: 550})
        self.attach_tree(native, [[(50, 1), (60, 50), (70, 60)], [(50, 1), (70, 60)]])
        with self.assertRaisesRegex(RuntimeError, 'Parent PID generation'): native.tree()
        self.assertEqual(set(native.validated_owned_handles), {50, 60})
        native.tree = lambda: (_ for _ in ()).throw(RuntimeError('ownership unconfirmed'))
        with patch.object(TARGET, 'save'):
            with self.assertRaisesRegex(RuntimeError, 'ownership unconfirmed'): native.cleanup()
        self.assertNotIn(('terminate', 700, 1), calls)
        self.assertNotIn(('terminate', 600, 1), calls)
        self.assertIn(('terminate', 500, 1), calls)

    def test_authenticated_live_absence_in_first_or_second_snapshot_preserves_current_counters(self):
        native, _ = self.fixture()
        native.bind(50)
        self.attach_tree(native)
        native.tree()
        original = native.kernel.GetProcessTimes
        counter = [0]
        def times(handle, created, exited, kernel, user):
            result = original(handle, created, exited, kernel, user)
            if handle == 600:
                counter[0] += 1
                kernel._obj.dwLowDateTime = counter[0] * 11
            return result
        native.kernel.GetProcessTimes = times
        for first in ([(50, 1)], [(50, 1), (60, 50)]):
            self.attach_tree(native, [first, [(50, 1)]])
            observed = next(p for p in native.tree() if p['pid'] == 60)
            self.assertTrue(observed['running'])
            self.assertEqual(observed['cpu_kernel_100ns'], counter[0] * 11)
            self.assertEqual(native.test_snapshot_calls, 2)
        self.assertEqual(counter[0], 2)

    def test_retained_terminal_parent_anchors_new_descendants_with_strict_generation_checks(self):
        for child_creation in (550, 700):
            with self.subTest(child_creation=child_creation):
                native, _ = self.fixture()
                native.bind(50)
                self.attach_tree(native)
                native.tree()
                self.terminal_exit(native, 600)
                self.change_creation(native, {700: child_creation})
                self.attach_tree(native, [[(50, 1), (70, 60)]])
                if child_creation == 550:
                    with self.assertRaisesRegex(RuntimeError, 'Parent PID generation'): native.tree()
                    self.assertEqual(set(native.validated_owned_handles), {50, 60})
                else:
                    values = native.tree()
                    self.assertEqual([p['pid'] for p in values], [50, 60, 70])
                    self.assertFalse(next(p for p in values if p['pid'] == 60)['running'])
                    self.assertEqual(native.validated_owned_handles[70]['handle'], 700)
                    self.assertEqual(native.test_snapshot_calls, 2)

    def test_authenticated_query_failures_are_fatal_even_without_a_snapshot_entry(self):
        for failure in ('times', 'exit', 'image', 'identity'):
            with self.subTest(failure=failure):
                native, _ = self.fixture()
                native.bind(50)
                self.attach_tree(native)
                native.tree()
                self.attach_tree(native, [[(50, 1)]])
                if failure == 'identity':
                    self.change_creation(native, {600: 700})
                else:
                    name = {'times': 'GetProcessTimes', 'exit': 'GetExitCodeProcess', 'image': 'QueryFullProcessImageNameW'}[failure]
                    original = getattr(native.kernel, name)
                    setattr(native.kernel, name, lambda handle, *args: False if handle == 600 else original(handle, *args))
                with patch.object(TARGET.ctypes, 'get_last_error', return_value=5, create=True):
                    with self.assertRaises(RuntimeError): native.tree()
                self.assertEqual(set(native.validated_owned_handles), {50, 60})

    def test_live_certificate_drift_is_fatal_during_queries_or_stable_parent_confirmation(self):
        for phase in ('query', 'confirmation'):
            for changed in ('handle', 'identity', 'certificate', 'extra-certificate'):
                with self.subTest(phase=phase, changed=changed):
                    native, _ = self.fixture()
                    native.bind(50)
                    self.attach_tree(native)
                    native.tree()
                    self.attach_tree(native)
                    def mutate():
                        if changed == 'handle': native.handles[60] = 700
                        elif changed == 'identity': native.identities[60] = {**native.identities[60], 'creation_time_100ns': '700'}
                        elif changed == 'certificate': native.validated_owned_handles[60] = {'handle': 700, 'identity': dict(native.identities[60])}
                        else: native.validated_owned_handles[70] = {'handle': 700, 'identity': dict(native.identities[60])}
                    if phase == 'query':
                        original = native.kernel.GetProcessTimes
                        def times(handle, *args):
                            result = original(handle, *args)
                            if handle == 600: mutate()
                            return result
                        native.kernel.GetProcessTimes = times
                    else:
                        original = native.kernel.CreateToolhelp32Snapshot
                        def snapshot(*args):
                            handle = original(*args)
                            if native.test_snapshot_calls == 2: mutate()
                            return handle
                        native.kernel.CreateToolhelp32Snapshot = snapshot
                    with self.assertRaises(RuntimeError): native.tree()

    def test_terminated_root_and_parent_certificates_can_anchor_a_still_live_descendant(self):
        native, _ = self.fixture()
        native.bind(50)
        self.attach_tree(native)
        native.tree()
        self.terminal_exit(native, 500)
        self.terminal_exit(native, 600)
        self.attach_tree(native, [[(70, 60)]])
        values = native.tree()
        self.assertEqual([p['pid'] for p in values], [50, 60, 70])
        self.assertEqual([p['pid'] for p in values if p['running']], [70])
        self.assertEqual(set(native.validated_owned_handles), {50, 60, 70})

    def test_pending_external_window_is_never_returned_or_read_as_owned_and_remains_close_only(self):
        native, calls = self.fixture()
        native.bind(50)
        native.process(60)
        self.attach_tree(native, [[(50, 1)]])
        reads = []
        def pid(window, output): output._obj.value = 60; return 7
        def title(*args): reads.append('pending caption read'); return 0
        native.enum_callback = lambda callback: callback
        native.edit, native.focus_snapshot = 0, lambda: {}
        native.user = SimpleNamespace(EnumWindows=lambda callback, argument: callback(12345, argument),
            GetWindowThreadProcessId=pid, GetWindowTextW=title, GetForegroundWindow=lambda: 0,
            IsWindow=lambda window: False)
        observed = native.observe()
        self.assertEqual([p['pid'] for p in observed['processes']], [50])
        self.assertEqual(observed['windows'], [])
        self.assertEqual(reads, [])
        self.assertIn(60, native.handles)
        self.assertNotIn(60, native.validated_owned_handles)
        with patch.object(TARGET, 'save') as saved:
            with self.assertRaisesRegex(RuntimeError, 'Unvalidated'): native.cleanup()
        self.assertIn(('close', 600), calls)
        self.assertNotIn(('terminate', 600, 1), calls)
        self.assertIsNone(saved.call_args.args[1]['remaining_owned_processes'])

    def test_new_parent_confirmation_failure_records_bounded_identity_diagnostics(self):
        native, _ = self.fixture()
        native.bind(50)
        self.terminal_exit(native, 600)
        self.attach_tree(native, [[(50, 1), (60, 50)], [(50, 1)]])
        with self.assertRaisesRegex(RuntimeError, 'parent PID changed or disappeared') as caught: native.tree()
        import json
        diagnostic = json.loads(str(caught.exception).split(': ', 1)[1])
        self.assertEqual(diagnostic, {'pid': 60, 'first_parent': 50, 'confirmed_parent': None,
            'running': False, 'previously_authenticated': False})
        self.assertEqual(set(native.validated_owned_handles), {50})

    def test_second_snapshot_error_is_fatal_even_with_only_lifetime_certificates(self):
        native, _ = self.fixture()
        native.bind(50)
        self.attach_tree(native)
        native.tree()
        self.attach_tree(native, [[(50, 1)]])
        original = native.kernel.CreateToolhelp32Snapshot
        def snapshot(*args):
            handle = original(*args)
            if native.test_snapshot_calls == 2:
                native.test_snapshot_error = 5
                native.kernel.Process32NextW = lambda *args: False
            return handle
        native.kernel.CreateToolhelp32Snapshot = snapshot
        with self.assertRaisesRegex(RuntimeError, 'Process snapshot enumeration failed'): native.tree()
        self.assertEqual(set(native.validated_owned_handles), {50, 60})

    def test_anchored_fully_read_tree_authenticates_descendants_before_known_cleanup(self):
        native, calls = self.fixture()
        native.bind(50)
        self.attach_tree(native)
        self.assertEqual([item['pid'] for item in native.tree()], [50, 60])
        self.assertEqual(native.test_snapshot_calls, 2)
        self.assertEqual(native.validated_owned_handles[60], {'handle': 600, 'identity': dict(native.identities[60])})
        native.tree = lambda: (_ for _ in ()).throw(RuntimeError('later discovery failed'))
        with patch.object(TARGET, 'save') as saved:
            with self.assertRaisesRegex(RuntimeError, 'later discovery failed'): native.cleanup()
        self.assertIn(('terminate', 500, 1), calls)
        self.assertIn(('terminate', 600, 1), calls)
        self.assertEqual(saved.call_args.args[1]['unvalidated_pids'], [])
        self.assertIsNone(saved.call_args.args[1]['remaining_owned_processes'])

    def test_incomplete_descendant_identity_stays_pending_and_close_only(self):
        native, calls = self.fixture()
        native.bind(50)
        self.attach_tree(native)
        original = native.kernel.GetProcessTimes
        native.kernel.GetProcessTimes = lambda handle, *args: False if handle == 600 else original(handle, *args)
        with self.assertRaisesRegex(RuntimeError, 'process times unavailable'): native.tree()
        self.assertEqual(set(native.validated_owned_handles), {50})
        native.tree = lambda: (_ for _ in ()).throw(RuntimeError('discovery still failed'))
        with patch.object(TARGET, 'save') as saved:
            with self.assertRaisesRegex(RuntimeError, 'discovery still failed'): native.cleanup()
        self.assertIn(('terminate', 500, 1), calls)
        self.assertNotIn(('terminate', 600, 1), calls)
        self.assertIn(('close', 600), calls)
        self.assertEqual(saved.call_args.args[1]['unvalidated_pids'], [60])


class SnapshotEnumerationTests(unittest.TestCase):
    def fixture(self):
        support = OwnershipCleanupTests()
        native, calls = support.fixture()
        native.bind(50)
        support.attach_tree(native)
        return native, calls

    def test_normal_error18_eof_preserves_complete_parent_entries_and_closes_each_snapshot(self):
        native, calls = self.fixture()
        self.assertEqual(native.parent_snapshot(), {50: 1, 60: 50})
        self.assertEqual(calls.count(('close', 900)), 1)
        self.assertEqual([item['pid'] for item in native.tree()], [50, 60])
        self.assertEqual(calls.count(('close', 900)), 3)

    def test_empty_first_error18_is_the_explicit_eof_path_and_closes_snapshot(self):
        native, calls = self.fixture()
        native.kernel.Process32FirstW = lambda *args: False
        self.assertEqual(native.parent_snapshot(), {})
        self.assertEqual(calls.count(('close', 900)), 1)

    def test_non_eof_first_and_partial_next_fail_with_original_phase_and_error_before_close(self):
        for phase in ('first', 'next'):
            with self.subTest(phase=phase):
                native, calls = self.fixture()
                native.test_snapshot_error = 5
                if phase == 'first': native.kernel.Process32FirstW = lambda *args: False
                else: native.kernel.Process32NextW = lambda *args: False
                original_close = native.kernel.CloseHandle
                def close(handle):
                    native.test_snapshot_error = 6
                    return original_close(handle)
                native.kernel.CloseHandle = close
                with self.assertRaisesRegex(RuntimeError, 'Process snapshot enumeration failed') as caught:
                    native.parent_snapshot()
                self.assertIn('"phase": "' + phase + '"', str(caught.exception))
                self.assertIn('"winerror": 5', str(caught.exception))
                self.assertEqual(calls.count(('close', 900)), 1)

    def test_enumeration_failure_never_certifies_discovery_or_promotes_an_unseen_child(self):
        for phase in ('first', 'next'):
            with self.subTest(phase=phase):
                native, calls = self.fixture()
                native.test_snapshot_error = 5
                if phase == 'first': native.kernel.Process32FirstW = lambda *args: False
                else: native.kernel.Process32NextW = lambda *args: False
                with self.assertRaisesRegex(RuntimeError, 'Process snapshot enumeration failed'): native.tree()
                self.assertEqual(set(native.validated_owned_handles), {50})
                with patch.object(TARGET, 'save') as saved:
                    with self.assertRaisesRegex(RuntimeError, 'Process snapshot enumeration failed'): native.cleanup()
                receipt = saved.call_args.args[1]
                self.assertFalse(receipt['discovery_complete'])
                self.assertIsNone(receipt['remaining_owned_processes'])
                self.assertTrue(receipt['errors'])
                self.assertIn(('terminate', 500, 1), calls)
                self.assertNotIn(('terminate', 600, 1), calls)

    def test_second_snapshot_error_keeps_new_candidate_pending_and_close_only(self):
        native, calls = self.fixture()
        original = native.kernel.CreateToolhelp32Snapshot
        def snapshot(*args):
            handle = original(*args)
            if native.test_snapshot_calls == 2:
                native.test_snapshot_error = 5
                native.kernel.Process32NextW = lambda *args: False
            return handle
        native.kernel.CreateToolhelp32Snapshot = snapshot
        with self.assertRaisesRegex(RuntimeError, 'Process snapshot enumeration failed'): native.tree()
        self.assertEqual(set(native.validated_owned_handles), {50})
        with patch.object(TARGET, 'save') as saved:
            with self.assertRaisesRegex(RuntimeError, 'Process snapshot enumeration failed'): native.cleanup()
        self.assertFalse(saved.call_args.args[1]['discovery_complete'])
        self.assertEqual(saved.call_args.args[1]['unvalidated_handles_closed'], [60])
        self.assertIn(('close', 600), calls)
        self.assertNotIn(('terminate', 600, 1), calls)


class CleanupTests(unittest.TestCase):
    def test_process_opens_only_required_rights_and_reuses_the_original_handle(self):
        class Memory(ctypes.Structure):
            _fields_ = [('cb', ctypes.c_ulong), ('WorkingSetSize', ctypes.c_size_t), ('PrivateUsage', ctypes.c_size_t)]
        native = TARGET.Native.__new__(TARGET.Native)
        native.Memory, native.handles, native.identities, native.validated_owned_handles = Memory, {}, {}, {}
        native.read_only_candidates = set()
        calls = []
        def opened(access, inherit, pid):
            calls.append((access, inherit, pid))
            return 500 if access == 0x101001 else 0
        def times(handle, created, exited, kernel, user):
            self.assertEqual(handle, 500)
            created._obj.dwLowDateTime = 123
            kernel._obj.dwLowDateTime = 456
            user._obj.dwLowDateTime = 789
            return True
        def code(handle, result):
            self.assertEqual(handle, 500)
            result._obj.value = 259
            return True
        def image(handle, flags, text, size):
            self.assertEqual((handle, flags), (500, 0))
            text.value = 'synthetic-original-image'
            return True
        def memory(handle, result, size):
            self.assertEqual(handle, 500)
            result._obj.WorkingSetSize, result._obj.PrivateUsage = 1000, 2000
            return True
        native.kernel = SimpleNamespace(OpenProcess=opened, GetProcessTimes=times,
            GetExitCodeProcess=code, QueryFullProcessImageNameW=image)
        native.psapi = SimpleNamespace(GetProcessMemoryInfo=memory)
        first = native.process(8123, phase='tree')
        self.assertEqual(native.process(8123, phase='authenticated-tree'), first)
        self.assertEqual(calls, [(0x101001, False, 8123)])
        self.assertEqual(native.handles, {8123: 500})
        self.assertEqual(native.identities[8123], {'creation_time_100ns': '123', 'image': 'synthetic-original-image'})
        self.assertEqual(native.validated_owned_handles, {})
        self.assertTrue(first['original_handle_retained'])
        self.assertEqual(first['cpu_kernel_100ns'], 456)
        self.assertEqual(first['cpu_user_100ns'], 789)
        self.assertEqual((first['working_set_bytes'], first['private_commit_bytes']), (1000, 2000))

    def test_owned_open_failure_reports_pid_access_error_and_phase_without_retry(self):
        for denied in (0x00100000, 0x1000, 1):
            with self.subTest(denied_required_right=hex(denied)):
                native = TARGET.Native.__new__(TARGET.Native)
                native.handles, native.identities, native.validated_owned_handles, calls = {}, {}, {}, []
                def opened(access, inherit, pid):
                    calls.append((access, inherit, pid))
                    return 0 if access & denied else 500
                native.kernel = SimpleNamespace(OpenProcess=opened)
                with patch.object(TARGET.ctypes, 'get_last_error', return_value=5, create=True):
                    with self.assertRaisesRegex(RuntimeError, 'Cannot retain') as caught:
                        native.process(8123, phase='authenticated-tree')
                self.assertIn('"pid": 8123', str(caught.exception))
                self.assertIn('"winerror": 5', str(caught.exception))
                self.assertIn('"phase": "authenticated-tree"', str(caught.exception))
                self.assertIn('"requested_access": "0x101001"', str(caught.exception))
                self.assertIn('"had_retained_handle": false', str(caught.exception))
                self.assertEqual(calls, [(0x101001, False, 8123)])
                self.assertEqual(native.handles, {})
                self.assertEqual(native.identities, {})
                self.assertEqual(native.validated_owned_handles, {})

    def test_failed_memory_read_is_null_with_its_original_error(self):
        class Memory(ctypes.Structure):
            _fields_ = [('cb', ctypes.c_ulong), ('WorkingSetSize', ctypes.c_size_t), ('PrivateUsage', ctypes.c_size_t)]
        native = TARGET.Native.__new__(TARGET.Native)
        native.Memory, native.handles, native.identities = Memory, {50: 500}, {}
        native.read_only_candidates = set()
        def times(handle, created, exited, kernel, user):
            created._obj.dwLowDateTime = 123
            return True
        def code(handle, result): result._obj.value = 259; return True
        def image(handle, flags, text, size): text.value = 'owned-image'; return True
        native.kernel = SimpleNamespace(GetProcessTimes=times, GetExitCodeProcess=code, QueryFullProcessImageNameW=image)
        native.psapi = SimpleNamespace(GetProcessMemoryInfo=lambda *args: False)
        with patch.object(TARGET.ctypes, 'get_last_error', return_value=299, create=True):
            receipt = native.process(50)
        self.assertIsNone(receipt['working_set_bytes'])
        self.assertIsNone(receipt['private_commit_bytes'])
        self.assertEqual(receipt['memory_query'], {'succeeded': False, 'winerror': 299})

    def fixture(self, discovery_failure=False, wait_result=0):
        native = TARGET.Native.__new__(TARGET.Native)
        native.root, native.desktop, native.target, native.alternate = Path('fake-root'), 50, 10, 20
        native.handles, native.identities = {50: 500}, {50: {'creation_time_100ns': '123', 'image': 'fake-desktop'}}
        native.validated_owned_handles = {50: {'handle': 500, 'identity': dict(native.identities[50])}}
        calls, live = [], {500: True}

        def exit_code(handle, code):
            calls.append(('exit', handle))
            code._obj.value = 259 if live[handle] else 1
            return True

        def terminate(handle, code):
            calls.append(('terminate', handle, code))
            if wait_result == 0: live[handle] = False
            return True

        native.kernel = SimpleNamespace(GetExitCodeProcess=exit_code, TerminateProcess=terminate,
            WaitForSingleObject=lambda handle, milliseconds: calls.append(('wait', handle, milliseconds)) or wait_result,
            CloseHandle=lambda handle: calls.append(('close', handle)) or True)
        windows = {10, 20}
        native.user = SimpleNamespace(IsWindow=lambda window: window in windows,
            DestroyWindow=lambda window: calls.append(('destroy', window)) or windows.remove(window) or True)

        def discover():
            calls.append(('discover',))
            if discovery_failure: raise RuntimeError('Cannot retain an owned original process handle')
            return []

        native.tree = discover
        return native, calls

    def test_discovery_failure_still_cleans_retained_handles_and_preserves_failure(self):
        native, calls = self.fixture(discovery_failure=True)
        saved = []
        with patch.object(TARGET, 'save', side_effect=lambda path, value: saved.append(value)), patch.object(TARGET.time, 'monotonic', return_value=100):
            with self.assertRaisesRegex(RuntimeError, 'Cannot retain an owned original process handle'):
                native.cleanup()
        self.assertIn(('terminate', 500, 1), calls)
        self.assertIn(('wait', 500, 5000), calls)
        self.assertIn(('destroy', 10), calls)
        self.assertIn(('destroy', 20), calls)
        self.assertIn(('close', 500), calls)
        self.assertFalse(saved[0]['discovery_complete'])
        self.assertIsNone(saved[0]['remaining_owned_processes'])
        self.assertEqual(saved[0]['forced_cleanup_pids'], [50])

    def test_unconfirmed_termination_stays_unknown_and_cannot_restore(self):
        native, calls = self.fixture(wait_result=258)
        saved = []
        with patch.object(TARGET, 'save', side_effect=lambda path, value: saved.append(value)), patch.object(TARGET.time, 'monotonic', return_value=100):
            with self.assertRaisesRegex(RuntimeError, 'has not exited'): native.cleanup()
        self.assertIsNone(saved[0]['remaining_owned_processes'])
        self.assertEqual(saved[0]['forced_cleanup_pids'], [])
        self.assertIn(('close', 500), calls)

    def test_success_retains_original_cleanup_contract(self):
        native, _ = self.fixture()
        with patch.object(TARGET, 'save'), patch.object(TARGET.time, 'monotonic', return_value=100):
            receipt = native.cleanup()
        self.assertEqual(receipt['remaining_owned_processes'], [])
        self.assertTrue(receipt['target_closed'] and receipt['alternate_target_closed'])
        self.assertEqual(receipt['errors'], [])


class PreexistingScopeTests(unittest.TestCase):
    def fixture(self, created=100, snapshots=None):
        support = OwnershipCleanupTests()
        native, calls = support.fixture()
        native.bind(50)
        support.attach_tree(native, snapshots)
        support.change_creation(native, {600: created})
        return support, native, calls

    def deny_full_candidate_handle(self, native, calls):
        open_process = native.kernel.OpenProcess
        def open_candidate(access, inherit, pid):
            if pid == 60:
                calls.append(('open', access, pid))
                if access != 0x1000:
                    return 0
            return open_process(access, inherit, pid)
        native.kernel.OpenProcess = open_candidate
        memory = native.psapi.GetProcessMemoryInfo
        def memory_query(handle, *args):
            self.assertNotEqual(handle, 600, 'limited candidate must not enter resource sampling')
            return memory(handle, *args)
        native.psapi.GetProcessMemoryInfo = memory_query

    def test_protected_process_preceding_all_roots_can_only_be_excluded(self):
        support, native, calls = self.fixture(100)
        self.deny_full_candidate_handle(native, calls)
        with patch.object(TARGET.ctypes, 'get_last_error', return_value=5, create=True):
            self.assertEqual([v['pid'] for v in native.tree()], [50])
        self.assertIn(('open', 0x101001, 60), calls)
        self.assertIn(('open', 0x1000, 60), calls)
        self.assertIn(('close', 600), calls)
        scope = native.last_tree_scope['excluded_candidates'][0]
        self.assertEqual(scope['query_access'], '0x1000')
        self.assertTrue(scope['close_confirmed'])
        self.assertFalse(native.read_only_candidates)
        self.assertNotIn(60, native.validated_owned_handles)

        # A later generation of this PID can only join through a fresh full handle.
        support.change_creation(native, {600: 700})
        native.kernel.OpenProcess = lambda access, inherit, pid: pid * 10
        native.psapi.GetProcessMemoryInfo = lambda *args: True
        self.assertEqual([v['pid'] for v in native.tree()], [50, 60])
        self.assertEqual(native.validated_owned_handles[60]['identity']['creation_time_100ns'], '700')

    def test_protected_process_at_or_after_root_floor_cannot_be_excluded_or_owned(self):
        for created in (500, 700):
            with self.subTest(created=created):
                _, native, calls = self.fixture(created)
                self.deny_full_candidate_handle(native, calls)
                with patch.object(TARGET.ctypes, 'get_last_error', return_value=5, create=True):
                    with self.assertRaisesRegex(RuntimeError, 'cannot prove a pre-existing candidate'):
                        native.tree()
                    with patch.object(TARGET, 'save'):
                        with self.assertRaises(RuntimeError):
                            native.cleanup()
                self.assertNotIn(60, native.validated_owned_handles)
                self.assertNotIn(('terminate', 600, 1), calls)
                self.assertIn(('close', 600), calls)

    def test_failed_limited_query_does_not_exclude_candidate(self):
        _, native, _ = self.fixture(100)
        opened = []
        open_process = native.kernel.OpenProcess
        def deny_candidate(access, inherit, pid):
            if pid == 60:
                opened.append(access)
                return 0
            return open_process(access, inherit, pid)
        native.kernel.OpenProcess = deny_candidate
        with patch.object(TARGET.ctypes, 'get_last_error', return_value=5, create=True):
            with self.assertRaisesRegex(RuntimeError, 'Cannot retain'):
                native.tree()
        self.assertEqual(opened, [0x101001, 0x1000, 0x1000])  # The last query is diagnostic.
        self.assertEqual(native.read_only_candidates, set())
        self.assertFalse(getattr(native, 'preexisting_exclusions', []))

    def observe_departure(self, native, calls, query_opens=False):
        original = native.kernel.OpenProcess
        def open_process(access, inherit, pid):
            if pid == 60:
                calls.append(('open', access, pid))
                if not query_opens or access != 0x1000:
                    return 0
            return original(access, inherit, pid)
        native.kernel.OpenProcess = open_process

    def test_disappearing_unretained_leaf_is_recorded_without_cleanup_authority(self):
        _, native, calls = self.fixture(100, [[(50, 1), (60, 50)], [(50, 1)]])
        self.observe_departure(native, calls)
        with patch.object(TARGET.ctypes, 'get_last_error', return_value=87, create=True):
            self.assertEqual([v['pid'] for v in native.tree()], [50])
        scope = native.last_tree_scope
        self.assertTrue(scope['complete'])
        self.assertEqual(scope['candidate_pids'], [50, 60])
        self.assertEqual(scope['departed_candidates'][0]['first_parent'], 50)
        self.assertEqual(scope['departed_candidates'][0]['winerror'], 87)
        self.assertEqual(set(native.validated_owned_handles), {50})
        self.assertNotIn(60, native.handles)
        self.assertNotIn(('terminate', 600, 1), calls)

    def test_still_present_candidate_or_queryable_pid_is_not_departed(self):
        for confirmed, query_opens, expected in [
            ([(50, 1), (60, 2)], False, 'still present'),
            ([(50, 1)], True, 'Cannot retain an owned original process handle'),
        ]:
            with self.subTest(confirmed=confirmed, query_opens=query_opens):
                _, native, calls = self.fixture(100, [[(50, 1), (60, 50)], confirmed])
                self.observe_departure(native, calls, query_opens)
                with patch.object(TARGET.ctypes, 'get_last_error', return_value=87, create=True):
                    with self.assertRaisesRegex(RuntimeError, expected):
                        native.tree()
                self.assertEqual(set(native.validated_owned_handles), {50})
                self.assertNotIn(('terminate', 600, 1), calls)
                if query_opens:
                    self.assertIn(('close', 600), calls)

    def test_retained_descendant_cannot_inherit_ownership_from_departed_parent(self):
        _, native, calls = self.fixture(100, [
            [(50, 1), (60, 50), (70, 60)], [(50, 1), (70, 60)],
        ])
        self.observe_departure(native, calls)
        with patch.object(TARGET.ctypes, 'get_last_error', return_value=87, create=True):
            with self.assertRaisesRegex(RuntimeError, 'parent PID changed or disappeared'):
                native.tree()
        self.assertEqual(set(native.validated_owned_handles), {50})
        self.assertNotIn(('terminate', 700, 1), calls)

    def test_protected_process_with_changed_parent_still_fails_confirmation(self):
        _, native, calls = self.fixture(100, [[(50, 1), (60, 50)], [(50, 1), (60, 2)]])
        self.deny_full_candidate_handle(native, calls)
        with patch.object(TARGET.ctypes, 'get_last_error', return_value=5, create=True):
            with self.assertRaisesRegex(RuntimeError, 'parent PID changed'):
                native.tree()
        self.assertNotIn(60, native.validated_owned_handles)
        self.assertFalse(getattr(native, 'preexisting_exclusions', []))

    def add_earlier_service_root(self, support, native):
        support.change_creation(native, {700: 300})
        native.process(70)
        native.validated_owned_handles[70] = {'handle': 700, 'identity': dict(native.identities[70])}
        native.authoritative_product_roots = lambda: {'desktop_original': 50, 'service_original': 70}

    def test_only_strictly_before_minimum_of_all_roots_can_be_excluded(self):
        for created, excluded in [(200, True), (300, False), (400, False)]:
            with self.subTest(created=created):
                support, native, calls = self.fixture(created, [[(50, 1), (70, 1), (60, 50)]])
                self.add_earlier_service_root(support, native)
                if excluded:
                    self.assertEqual([v['pid'] for v in native.tree()], [50, 70])
                    event = native.last_tree_scope
                    self.assertEqual(event['root_floor_creation_time_100ns'], '300')
                    self.assertEqual({r['pid'] for r in event['authoritative_roots']}, {50, 70})
                    self.assertIn(('close', 600), calls)
                else:
                    with self.assertRaisesRegex(RuntimeError, 'Parent PID generation'): native.tree()
                    self.assertNotIn(('close', 600), calls)
                self.assertNotIn(60, native.validated_owned_handles)

    def test_after_root_child_of_excluded_candidate_is_not_silently_removed(self):
        _, native, calls = self.fixture(100, [[(50, 1), (60, 50), (70, 60)]])
        with self.assertRaisesRegex(RuntimeError, 'parent is excluded'): native.tree()
        self.assertEqual(set(native.validated_owned_handles), {50})
        self.assertNotIn(('close', 600), calls)
        self.assertNotIn(('terminate', 700, 1), calls)
        self.assertFalse(getattr(native, 'preexisting_exclusions', []))

    def test_previously_authenticated_object_is_never_excluded_by_birth_floor(self):
        support, native, calls = self.fixture()
        native.process(60)
        native.validated_owned_handles[60] = {'handle': 600, 'identity': dict(native.identities[60])}
        support.attach_tree(native, [[(50, 1)]])
        self.assertEqual([v['pid'] for v in native.tree()], [50, 60])
        self.assertFalse(getattr(native, 'preexisting_exclusions', []))
        self.assertNotIn(('close', 600), calls)

    def test_old_authenticated_anchor_keeps_its_legal_new_child_before_product_roots(self):
        support, native, calls = self.fixture(100)
        native.process(60)
        native.validated_owned_handles[60] = {'handle': 600, 'identity': dict(native.identities[60])}
        support.change_creation(native, {700: 200})
        support.attach_tree(native, [[(50, 1), (60, 1), (70, 60)]])
        self.assertEqual([v['pid'] for v in native.tree()], [50, 60, 70])
        self.assertEqual(native.last_tree_scope['root_floor_creation_time_100ns'], '500')
        self.assertEqual(native.last_tree_scope['negative_floor_creation_time_100ns'], '100')
        self.assertEqual(set(native.validated_owned_handles), {50, 60, 70})
        self.assertFalse(native.preexisting_exclusions)
        self.assertNotIn(('close', 700), calls)

    def test_preexisting_classification_never_bypasses_query_or_snapshot_errors(self):
        for failed in ('times', 'image', 'memory', 'snapshot'):
            with self.subTest(failed=failed):
                _, native, calls = self.fixture()
                if failed == 'times':
                    original = native.kernel.GetProcessTimes
                    native.kernel.GetProcessTimes = lambda handle, *args: False if handle == 600 else original(handle, *args)
                elif failed == 'image':
                    original = native.kernel.QueryFullProcessImageNameW
                    native.kernel.QueryFullProcessImageNameW = lambda handle, *args: False if handle == 600 else original(handle, *args)
                elif failed == 'memory':
                    native.psapi.GetProcessMemoryInfo = lambda handle, *args: handle != 600
                else:
                    native.parent_snapshot = lambda: (_ for _ in ()).throw(RuntimeError('snapshot unavailable'))
                with patch.object(TARGET.ctypes, 'get_last_error', return_value=5, create=True):
                    with self.assertRaises(RuntimeError): native.tree()
                self.assertEqual(set(native.validated_owned_handles), {50})
                self.assertNotIn(('close', 600), calls)

    def test_zero_creation_or_missing_confirmation_is_not_negative_ownership_evidence(self):
        for created, snapshots in [(0, None), (100, [[(50, 1), (60, 50)], [(50, 1)]])]:
            _, native, calls = self.fixture(created, snapshots)
            with self.assertRaises(RuntimeError): native.tree()
            self.assertEqual(set(native.validated_owned_handles), {50})
            self.assertNotIn(('close', 600), calls)

    def test_preexisting_candidate_handle_and_identity_drift_still_fail_before_close(self):
        for changed in ('handle', 'identity'):
            with self.subTest(changed=changed):
                _, native, calls = self.fixture()
                original = native.kernel.CreateToolhelp32Snapshot
                def snapshot(*args):
                    result = original(*args)
                    if native.test_snapshot_calls == 2:
                        if changed == 'handle': native.handles[60] = 700
                        else: native.identities[60] = {**native.identities[60], 'creation_time_100ns': '200'}
                    return result
                native.kernel.CreateToolhelp32Snapshot = snapshot
                with self.assertRaisesRegex(RuntimeError, 'retained handle or identity changed'): native.tree()
                self.assertNotIn(('close', 600), calls)
                self.assertNotIn(60, native.validated_owned_handles)

    def test_root_membership_changes_during_confirmation_or_later_calls_are_fatal(self):
        for changed in ('missing', 'added', 'slot'):
            with self.subTest(changed=changed):
                support, native, calls = self.fixture()
                self.add_earlier_service_root(support, native)
                roots = {'desktop_original': 50, 'service_original': 70}
                native.authoritative_product_roots = lambda: dict(roots)
                original = native.kernel.CreateToolhelp32Snapshot
                def snapshot(*args):
                    result = original(*args)
                    if native.test_snapshot_calls == 2:
                        if changed == 'missing': roots.clear()
                        elif changed == 'added': roots['another_original'] = 60
                        else: native.handles[70] = 600
                    return result
                native.kernel.CreateToolhelp32Snapshot = snapshot
                with self.assertRaises(RuntimeError): native.tree()
                self.assertNotIn(('close', 600), calls)
        support, native, _ = self.fixture(600)
        native.tree()
        native.authoritative_product_roots = lambda: {'desktop_original': 50, 'service_original': 60}
        with self.assertRaisesRegex(RuntimeError, 'roots changed'): native.tree()

    def test_close_failure_is_permanent_and_never_promotes_or_restores_scope(self):
        _, native, calls = self.fixture()
        original = native.kernel.CloseHandle
        native.kernel.CloseHandle = lambda handle: False if handle == 600 else original(handle)
        with self.assertRaisesRegex(RuntimeError, 'close failed'): native.tree()
        self.assertFalse(native.preexisting_exclusions[0]['close_confirmed'])
        self.assertIn(60, native.handles)
        self.assertEqual(set(native.validated_owned_handles), {50})
        native.kernel.CloseHandle = original
        with self.assertRaisesRegex(RuntimeError, 'scope failed'): native.tree()
        with patch.object(TARGET, 'save') as saved:
            with self.assertRaisesRegex(RuntimeError, 'scope failed'): native.cleanup()
        self.assertIsNone(saved.call_args.args[1]['remaining_owned_processes'])
        self.assertNotIn(('terminate', 600, 1), calls)

    def test_same_pid_is_fully_requeried_when_a_later_generation_is_seen(self):
        support, native, calls = self.fixture()
        self.assertEqual([v['pid'] for v in native.tree()], [50])
        self.assertNotIn(60, native.handles)
        support.change_creation(native, {600: 700})
        self.assertEqual([v['pid'] for v in native.tree()], [50, 60])
        self.assertEqual(native.validated_owned_handles[60]['identity']['creation_time_100ns'], '700')
        self.assertEqual(len(native.preexisting_exclusions), 1)
        self.assertEqual(calls.count(('close', 600)), 1)

    def test_repeated_identity_is_fully_queried_and_closed_with_bounded_aggregation(self):
        _, native, calls = self.fixture()
        for _ in range(10):
            self.assertEqual([v['pid'] for v in native.tree()], [50])
            self.assertEqual(len(native.last_tree_scope['excluded_candidates']), 1)
            self.assertTrue(native.last_tree_scope['complete'])
        self.assertEqual(len(native.preexisting_exclusions), 1)
        self.assertEqual(native.preexisting_exclusions[0]['close_attempts'], 10)
        self.assertEqual(native.preexisting_exclusions[0]['close_confirmed_count'], 10)
        self.assertEqual(native.preexisting_close_attempts, 10)
        self.assertEqual(native.test_snapshot_calls, 20)
        self.assertEqual(calls.count(('exit', 600)), 10)
        self.assertEqual(calls.count(('close', 600)), 10)
        self.assertNotIn(60, native.handles)

    def test_new_identity_audit_limit_is_permanent_and_never_caches_an_ignore_pid(self):
        support, native, calls = self.fixture()
        for i in range(TARGET.MAX_PREEXISTING_IDENTITIES):
            support.change_creation(native, {600: 100 + i})
            native.tree()
        support.change_creation(native, {600: 100 + TARGET.MAX_PREEXISTING_IDENTITIES})
        with self.assertRaisesRegex(RuntimeError, 'identity audit bound'): native.tree()
        self.assertEqual(len(native.preexisting_exclusions), 64)
        self.assertEqual(calls.count(('close', 600)), 64)
        self.assertIn(60, native.handles)
        self.assertNotIn(60, native.validated_owned_handles)
        with self.assertRaisesRegex(RuntimeError, 'scope failed'): native.tree()

    def test_attempt_limit_stops_before_close_and_candidate_limit_before_new_queries(self):
        _, native, calls = self.fixture()
        native.preexisting_close_attempts = TARGET.MAX_PREEXISTING_CLOSE_ATTEMPTS
        with self.assertRaisesRegex(RuntimeError, 'close attempt audit bound'): native.tree()
        self.assertNotIn(('close', 600), calls)
        self.assertNotIn(60, native.validated_owned_handles)
        _, native, calls = self.fixture()
        native.parent_snapshot = lambda: {50: 1, **{pid: 50 for pid in range(100, 2148)}}
        with self.assertRaisesRegex(RuntimeError, 'Candidate scope exceeds'): native.tree()
        self.assertEqual(set(native.handles), {50})
        self.assertEqual(set(native.validated_owned_handles), {50})

    def test_audit_bound_counts_json_bytes_and_stops_before_close(self):
        _, native, calls = self.fixture()
        # One BMP character is escaped to six ASCII bytes in the actual serializer.
        native.preexisting_exclusions = [{'pid': 70, 'creation_time_100ns': '10',
            'image': '\u4e00' * (TARGET.MAX_SCOPE_AUDIT_BYTES // 6)}]
        with self.assertRaisesRegex(RuntimeError, 'audit byte bound'): native.tree()
        self.assertNotIn(('close', 600), calls)
        self.assertNotIn(60, native.validated_owned_handles)


class AccessibilityDiagnosticsTests(unittest.TestCase):
    def test_performance_uia_requires_the_original_visible_foreground_panel(self):
        native = TARGET.Native.__new__(TARGET.Native)
        native.desktop, native.performance_mode = 10, True
        native.process = lambda pid: {'running': pid == 10}
        panel = {'pid': 10, 'hwnd': 20, 'visible': True, 'class_name': 'Tauri Window', 'title': '',
                 'rect': {'width': 496, 'height': 369}, 'client_size': {'width': 480, 'height': 360}}
        observations = {'windows': [panel], 'foreground': {'hwnd': 20, 'pid': 10}, 'processes': []}
        native.observe = lambda: observations
        completed = SimpleNamespace(returncode=0, stdout=b'[]', stderr=b'')
        with patch.object(TARGET.subprocess, 'run', return_value=completed) as reader:
            self.assertEqual(native.accessibility(10, 20), {'pid': 10, 'hwnd': 20, 'elements': []})
            for hwnd, windows, foreground in [
                (None, [panel], observations['foreground']),
                (21, [panel], observations['foreground']),
                (20, [panel, {**panel, 'hwnd': 21}], observations['foreground']),
                (20, [{**panel, 'title': 'DezirClip'}], observations['foreground']),
                (20, [{**panel, 'client_size': {'width': 580, 'height': 360}}], observations['foreground']),
                (20, [{**panel, 'client_size': None}], observations['foreground']),
                (20, [panel], {'hwnd': 20, 'pid': 11}),
                (20, [panel], {'hwnd': 21, 'pid': 10}),
            ]:
                with self.subTest(hwnd=hwnd, windows=windows, foreground=foreground):
                    native.observe = lambda: {'windows': windows, 'foreground': foreground}
                    with self.assertRaises(RuntimeError):
                        native.accessibility(10, hwnd)
            native.observe = lambda: observations
            native.process = lambda pid: {'running': False}
            with self.assertRaises(RuntimeError):
                native.accessibility(10, 20)
            reader.assert_called_once()

    def test_missing_visible_owned_surface_window_has_a_fixed_error_without_a_uia_process(self):
        for windows in ([], [{'pid': 60, 'hwnd': 7, 'visible': False}],
                        [{'pid': 61, 'hwnd': 7, 'visible': True}]):
            native = TARGET.Native.__new__(TARGET.Native)
            observed = []
            def observe():
                observed.append(True)
                return {'windows': windows, 'processes': []}
            native.observe = observe
            with self.subTest(windows=windows), patch.object(TARGET.subprocess, 'run') as reader:
                with self.assertRaisesRegex(RuntimeError, 'No visible window for the original owned Surface UIA query'):
                    native.accessibility(60)
                reader.assert_not_called()
            self.assertEqual(observed, [True])

    def test_native_bootstrap_requires_manual_x64_performance_opt_in(self):
        args = ['fixture', '--root', 'synthetic', '--source', 'a' * 40, '--port', '12345', '--performance']
        opt_in = {'GITHUB_EVENT_NAME': 'workflow_dispatch', 'RUNNER_ARCH': 'X64',
                  'DZC_WINDOWS_PERFORMANCE_ENABLED': 'true'}
        guard = 'Explicit manual x64 performance opt-in required'
        for missing in opt_in:
            env = {key: value for key, value in opt_in.items() if key != missing}
            with self.subTest(missing=missing), patch.object(TARGET.sys, 'argv', args), \
                    patch.object(TARGET, 'guarded_root'), patch.object(TARGET, 'bootstrap') as bootstrap, \
                    patch.dict(TARGET.os.environ, env, clear=True):
                with self.assertRaisesRegex(RuntimeError, guard):
                    TARGET.main()
                bootstrap.assert_not_called()


class CandidateQueryDiagnosticTests(unittest.TestCase):
    def test_read_only_query_closes_without_retaining_or_granting_ownership(self):
        native = TARGET.Native.__new__(TARGET.Native)
        native.handles, native.identities, native.validated_owned_handles = {}, {}, {}
        calls = []
        def times(handle, created, *rest):
            created._obj.dwLowDateTime = 123
            return True
        def image(handle, flags, name, size):
            name.value = 'synthetic-candidate'
            return True
        native.kernel = SimpleNamespace(
            OpenProcess=lambda access, inherit, pid: calls.append(('open', access, inherit, pid)) or 900,
            GetProcessTimes=times, QueryFullProcessImageNameW=image,
            CloseHandle=lambda handle: calls.append(('close', handle)) or True)
        result = native.candidate_query_diagnostic(8123)
        self.assertEqual(calls, [('open', 0x1000, False, 8123), ('close', 900)])
        self.assertEqual(result['creation_time_100ns'], '123')
        self.assertEqual(result['image'], 'synthetic-candidate')
        self.assertTrue(result['close_confirmed'])
        self.assertFalse(result['ownership_granted'])
        self.assertEqual((native.handles, native.identities, native.validated_owned_handles), ({}, {}, {}))

    def test_denied_read_only_query_preserves_error_without_a_handle(self):
        native = TARGET.Native.__new__(TARGET.Native)
        native.kernel = SimpleNamespace(OpenProcess=lambda *args: 0)
        with patch.object(TARGET.ctypes, 'get_last_error', return_value=5, create=True):
            result = native.candidate_query_diagnostic(8123)
        self.assertEqual(result, {'requested_access': '0x1000', 'opened': False,
                                 'ownership_granted': False, 'winerror': 5})


if __name__ == '__main__':
    unittest.main()
