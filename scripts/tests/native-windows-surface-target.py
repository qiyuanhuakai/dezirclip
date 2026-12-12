"""Disposable Windows CI target and observations; never imports a product database."""
import argparse
from collections import deque
import ctypes
from ctypes import wintypes as W
import hashlib
import json
import os
from pathlib import Path
import queue
import re
import stat
import subprocess
import sys
import threading
import time
import traceback


MAX_SCOPE_CANDIDATES = 2048
MAX_PREEXISTING_IDENTITIES = 64
MAX_PREEXISTING_CLOSE_ATTEMPTS = 65536
MAX_SCOPE_AUDIT_BYTES = 256 * 1024
PERFORMANCE_PANEL_CLIENT_SIZE = {'width': 480, 'height': 360}


def require(value, message):
    if not value:
        raise RuntimeError(message)


KEY_STATE_DIAGNOSTICS = (('shift', 0x10), ('control', 0x11), ('alt', 0x12),
                         ('left_shift', 0xA0), ('right_shift', 0xA1),
                         ('left_control', 0xA2), ('right_control', 0xA3),
                         ('left_alt', 0xA4), ('right_alt', 0xA5),
                         ('left_win', 0x5B), ('right_win', 0x5C),
                         ('insert', 0x2D), ('f10', 0x79))


def valid_seed_text(value):
    return isinstance(value, str) and re.fullmatch(r'nativeupgradefixturemarker[a-f0-9]{32}-native-[ab]', value) is not None


def absolute_mouse_point(x, y, left, top, width, height):
    require(0 < width <= 65536 and 0 < height <= 65536, 'Virtual desktop dimensions exceed the click bound')
    require(left <= x < left + width and top <= y < top + height, 'Owned click point is outside the virtual desktop')
    # Aim at the middle of the device pixel in SendInput's 16-bit coordinate space.
    return ((2 * (x - left) + 1) * 65536 // (2 * width),
            (2 * (y - top) + 1) * 65536 // (2 * height))


def alternate_click_candidates(rect):
    require(len(rect) == 4 and all(type(value) is int for value in rect), 'Invalid owned editor rectangle')
    left, top, right, bottom = rect
    require(left == 0 and top == 0 and right > 16 and bottom > 2, 'Owned editor client bounds differ')
    candidates, seen = [], set()
    for name, x in (('left', 8), ('right', right - 8), ('center', right // 2)):
        point = (x, bottom // 2)
        if point not in seen:
            seen.add(point)
            candidates.append({'id': name, 'client_point': list(point)})
    return candidates


def plan_alternate_click(rect, virtual, expected_edit, to_screen, inspect_point):
    require(type(expected_edit) is int and expected_edit > 0, 'An original editor HWND is required')
    require(len(virtual) == 4 and all(type(value) is int for value in virtual), 'Invalid virtual desktop')
    left, top, width, height = virtual
    require(0 < width <= 65536 and 0 < height <= 65536, 'Virtual desktop dimensions exceed the click bound')
    plan = {'client_rect': list(rect), 'virtual_desktop': list(virtual), 'probes': [], 'selected_index': None,
            'scope': 'Read-only point probes and recheck are not atomic with SendInput or window message delivery.'}
    for candidate in alternate_click_candidates(rect):
        probe = {**candidate, 'screen_point': None, 'in_virtual_desktop': False,
                 'absolute_point': None, 'hit': None, 'eligible': False}
        try:
            point = to_screen(candidate['client_point'])
            require(len(point) == 2 and all(type(value) is int for value in point), 'Invalid owned click screen point')
            inside = left <= point[0] < left + width and top <= point[1] < top + height
            probe.update(screen_point=list(point), in_virtual_desktop=inside)
            if inside:
                probe['absolute_point'] = list(absolute_mouse_point(*point, *virtual))
                probe['hit'] = inspect_point(point)
                require(isinstance(probe['hit'], dict), 'Missing read-only hit metadata')
                probe['eligible'] = probe['hit'].get('hwnd') == expected_edit and probe['hit'].get('exists') is True
        except BaseException as error:
            probe['error'] = str(error)
            plan['probes'].append(probe)
            raise RuntimeError('Owned alternate point planning failed: ' + json.dumps(plan)) from error
        if probe['eligible'] and plan['selected_index'] is None:
            plan['selected_index'] = len(plan['probes'])
        plan['probes'].append(probe)
    return plan


def send_planned_click(plan, recheck, send):
    index = plan.get('selected_index')
    if not (type(index) is int and 0 <= index < len(plan['probes'])):
        raise RuntimeError('Owned alternate click has no unoccluded predeclared point: ' + json.dumps(plan))
    selected = plan['probes'][index]
    plan['recheck'] = recheck(selected)
    if not (isinstance(plan['recheck'], dict) and plan['recheck'].get('unchanged') is True):
        raise RuntimeError('Owned alternate click changed before input: ' + json.dumps(plan))
    plan['sent'] = send(selected['absolute_point'])
    if plan['sent'] != 3:
        raise RuntimeError('Single owned mouse input was incomplete: ' + json.dumps(plan))
    return plan['sent']


def save(path, value):
    data = (json.dumps(value, indent=2, ensure_ascii=True) + '\n').encode()
    with path.open('xb') as stream:
        stream.write(data)
        stream.flush()
        os.fsync(stream.fileno())
    require(path.read_bytes() == data, 'Owned evidence readback differs')


def guarded_root(value, source):
    require(sys.platform == 'win32' and os.environ.get('GITHUB_ACTIONS') == 'true'
            and os.environ.get('RUNNER_ENVIRONMENT') == 'github-hosted'
            and os.environ.get('GITHUB_REPOSITORY') == 'qiyuanhuakai/dezirclip'
            and os.environ.get('GITHUB_SHA') == source,
            'Surface native QA requires the real disposable source-bound GitHub Windows job')
    temporary = Path(os.environ['RUNNER_TEMP']).resolve(strict=True)
    root = Path(value).absolute()
    require(root != temporary and root.resolve().is_relative_to(temporary), 'Owned runner fixture required')
    for path in (root, *root.parents):
        if path.exists():
            require(not path.is_symlink() and not path.is_junction(), 'Fixture cannot cross a reparse directory')
        if path == temporary:
            break
    require(root.is_dir(), 'Existing fresh fixture root required')
    return root


class ProcessOpenError(RuntimeError):
    def __init__(self, pid, access, winerror, phase):
        self.winerror = winerror
        self.details = {'pid': pid, 'requested_access': hex(access), 'winerror': winerror,
                        'had_retained_handle': False, 'phase': phase}
        super().__init__('Cannot retain an owned original process handle: ' + json.dumps(self.details))


class Native:
    performance_mode = False

    def __init__(self, root, *, performance_mode=False):
        self.root = root
        self.performance_mode = performance_mode
        self.user = ctypes.WinDLL('user32', use_last_error=True)
        self.kernel = ctypes.WinDLL('kernel32', use_last_error=True)
        self.psapi = ctypes.WinDLL('psapi', use_last_error=True)
        self.shell = ctypes.WinDLL('shell32', use_last_error=True)
        self.ole = ctypes.WinDLL('ole32', use_last_error=True)
        pointer = ctypes.c_size_t

        class ProcessEntry(ctypes.Structure):
            _fields_ = [('dwSize', W.DWORD), ('cntUsage', W.DWORD), ('th32ProcessID', W.DWORD),
                        ('th32DefaultHeapID', pointer), ('th32ModuleID', W.DWORD), ('cntThreads', W.DWORD),
                        ('th32ParentProcessID', W.DWORD), ('pcPriClassBase', W.LONG), ('dwFlags', W.DWORD),
                        ('szExeFile', W.WCHAR * 260)]

        class Memory(ctypes.Structure):
            _fields_ = [('cb', W.DWORD), ('PageFaultCount', W.DWORD)] + [
                (name, pointer) for name in ('PeakWorkingSetSize', 'WorkingSetSize', 'QuotaPeakPagedPoolUsage',
                'QuotaPagedPoolUsage', 'QuotaPeakNonPagedPoolUsage', 'QuotaNonPagedPoolUsage',
                'PagefileUsage', 'PeakPagefileUsage', 'PrivateUsage')]

        class Keyboard(ctypes.Structure):
            _fields_ = [('wVk', W.WORD), ('wScan', W.WORD), ('dwFlags', W.DWORD), ('time', W.DWORD), ('dwExtraInfo', pointer)]

        class Mouse(ctypes.Structure):
            _fields_ = [('dx', W.LONG), ('dy', W.LONG), ('mouseData', W.DWORD), ('dwFlags', W.DWORD), ('time', W.DWORD), ('dwExtraInfo', pointer)]

        class Union(ctypes.Union):
            _fields_ = [('ki', Keyboard), ('mi', Mouse)]

        class Input(ctypes.Structure):
            _anonymous_ = ('data',)
            _fields_ = [('type', W.DWORD), ('data', Union)]

        self.ProcessEntry, self.Memory, self.Input, self.Keyboard = ProcessEntry, Memory, Input, Keyboard
        self.Mouse = Mouse
        declarations = [
            (self.kernel, 'CreateToolhelp32Snapshot', [W.DWORD, W.DWORD], W.HANDLE),
            (self.kernel, 'Process32FirstW', [W.HANDLE, ctypes.POINTER(ProcessEntry)], W.BOOL),
            (self.kernel, 'Process32NextW', [W.HANDLE, ctypes.POINTER(ProcessEntry)], W.BOOL),
            (self.kernel, 'OpenProcess', [W.DWORD, W.BOOL, W.DWORD], W.HANDLE),
            (self.kernel, 'CloseHandle', [W.HANDLE], W.BOOL),
            (self.kernel, 'QueryFullProcessImageNameW', [W.HANDLE, W.DWORD, W.LPWSTR, ctypes.POINTER(W.DWORD)], W.BOOL),
            (self.kernel, 'GetProcessTimes', [W.HANDLE, *([ctypes.POINTER(W.FILETIME)] * 4)], W.BOOL),
            (self.kernel, 'GetExitCodeProcess', [W.HANDLE, ctypes.POINTER(W.DWORD)], W.BOOL),
            (self.kernel, 'TerminateProcess', [W.HANDLE, W.UINT], W.BOOL),
            (self.kernel, 'WaitForSingleObject', [W.HANDLE, W.DWORD], W.DWORD),
            (self.kernel, 'GetModuleHandleW', [W.LPCWSTR], W.HMODULE),
            (self.kernel, 'GetCurrentThreadId', [], W.DWORD),
            (self.user, 'CreateWindowExW', [W.DWORD, W.LPCWSTR, W.LPCWSTR, W.DWORD, ctypes.c_int, ctypes.c_int,
                                         ctypes.c_int, ctypes.c_int, W.HWND, W.HMENU, W.HINSTANCE, W.LPVOID], W.HWND),
            (self.user, 'GetForegroundWindow', [], W.HWND),
            (self.user, 'SetForegroundWindow', [W.HWND], W.BOOL),
            (self.user, 'SetFocus', [W.HWND], W.HWND),
            (self.user, 'GetFocus', [], W.HWND),
            (self.user, 'GetAsyncKeyState', [ctypes.c_int], ctypes.c_short),
            (self.user, 'GetWindowLongPtrW', [W.HWND, ctypes.c_int], ctypes.c_ssize_t),
            (self.user, 'SetWindowLongPtrW', [W.HWND, ctypes.c_int, ctypes.c_ssize_t], ctypes.c_ssize_t),
            (self.user, 'CallWindowProcW', [ctypes.c_void_p, W.HWND, W.UINT, W.WPARAM, W.LPARAM], ctypes.c_ssize_t),
            (self.user, 'ShowWindow', [W.HWND, ctypes.c_int], W.BOOL),
            (self.user, 'IsWindowVisible', [W.HWND], W.BOOL),
            (self.user, 'IsWindow', [W.HWND], W.BOOL),
            (self.user, 'IsWindowEnabled', [W.HWND], W.BOOL),
            (self.user, 'IsIconic', [W.HWND], W.BOOL),
            (self.user, 'GetParent', [W.HWND], W.HWND),
            (self.user, 'GetAncestor', [W.HWND, W.UINT], W.HWND),
            (self.user, 'GetWindow', [W.HWND, W.UINT], W.HWND),
            (self.user, 'GetClientRect', [W.HWND, ctypes.POINTER(W.RECT)], W.BOOL),
            (self.user, 'ClientToScreen', [W.HWND, ctypes.POINTER(W.POINT)], W.BOOL),
            (self.user, 'WindowFromPoint', [W.POINT], W.HWND),
            (self.user, 'GetSystemMetrics', [ctypes.c_int], ctypes.c_int),
            (self.user, 'GetWindowThreadProcessId', [W.HWND, ctypes.POINTER(W.DWORD)], W.DWORD),
            (self.user, 'GetWindowTextW', [W.HWND, W.LPWSTR, ctypes.c_int], ctypes.c_int),
            (self.user, 'GetClassNameW', [W.HWND, W.LPWSTR, ctypes.c_int], ctypes.c_int),
            (self.user, 'GetWindowRect', [W.HWND, ctypes.POINTER(W.RECT)], W.BOOL),
            (self.user, 'SetWindowTextW', [W.HWND, W.LPCWSTR], W.BOOL),
            (self.user, 'DestroyWindow', [W.HWND], W.BOOL),
            (self.user, 'PeekMessageW', [ctypes.POINTER(W.MSG), W.HWND, W.UINT, W.UINT, W.UINT], W.BOOL),
            (self.user, 'TranslateMessage', [ctypes.POINTER(W.MSG)], W.BOOL),
            (self.user, 'DispatchMessageW', [ctypes.POINTER(W.MSG)], ctypes.c_ssize_t),
            (self.user, 'SendInput', [W.UINT, ctypes.POINTER(Input), ctypes.c_int], W.UINT),
            (self.psapi, 'GetProcessMemoryInfo', [W.HANDLE, ctypes.POINTER(Memory), W.DWORD], W.BOOL),
        ]
        for library, name, args, result in declarations:
            function = getattr(library, name)
            function.argtypes, function.restype = args, result
        self.enum_callback = ctypes.WINFUNCTYPE(W.BOOL, W.HWND, W.LPARAM)
        self.user.EnumWindows.argtypes = [self.enum_callback, W.LPARAM]
        self.user.EnumWindows.restype = W.BOOL
        self.handles = {}
        self.read_only_candidates = set()
        self.identities = {}
        self.validated_owned_handles = {}
        self.binding_attempted_pid = None
        self.binding_error = None
        self.desktop = None
        self.authoritative_root_scope = None
        self.preexisting_exclusions = []
        self.preexisting_close_attempts = 0
        self.preexisting_scope_error = None
        self.last_tree_scope = None
        self.window_thread_id = self.kernel.GetCurrentThreadId()
        self.focus_messages = deque(maxlen=64)
        self.callback_errors = deque(maxlen=8)
        self.window_procedures = {}
        self.window_callback = ctypes.WINFUNCTYPE(ctypes.c_ssize_t, W.HWND, W.UINT, W.WPARAM, W.LPARAM)
        self.target = self.user.CreateWindowExW(0, 'STATIC', 'DezirClip Surface QA ' + root.name,
            0x10CF0000, 60, 60, 620, 260, None, None, self.kernel.GetModuleHandleW(None), None)
        require(self.target, 'Could not create the dedicated synthetic target')
        self.edit = self.user.CreateWindowExW(0x200, 'EDIT', '', 0x50000080,
            16, 48, 560, 42, self.target, None, self.kernel.GetModuleHandleW(None), None)
        require(self.edit, 'Could not create the synthetic edit control')
        self.alternate = self.user.CreateWindowExW(0, 'STATIC', 'DezirClip Surface QA alternate ' + root.name,
            0x00CF0000, 100, 360, 620, 260, None, None, self.kernel.GetModuleHandleW(None), None)
        require(self.alternate, 'Could not create the bounded alternate focus target')
        self.alternate_edit = self.user.CreateWindowExW(0x200, 'EDIT', '', 0x50000080,
            16, 48, 560, 42, self.alternate, None, self.kernel.GetModuleHandleW(None), None)
        require(self.alternate_edit, 'Could not create the alternate synthetic edit control')
        self.install_window_procedure(self.target, 'target', self.edit)
        self.install_window_procedure(self.alternate, 'alternate', self.alternate_edit)
        self.install_window_procedure(self.edit, 'target-edit')
        self.install_window_procedure(self.alternate_edit, 'alternate-edit')

    def install_window_procedure(self, window, role, editor=None):
        # STATIC has no editor-focus policy. A normal editor restores its own
        # child focus when Windows activates the top-level window.
        @self.window_callback
        def callback(hwnd, message, wparam, lparam):
            previous = self.window_procedures[int(hwnd)]['original']
            try:
                if message in (0x0006, 0x0007, 0x0008, 0x0100, 0x0101, 0x0104, 0x0105, 0x0302):
                    observed_monotonic_ns = time.monotonic_ns()
                    self.focus_messages.append({'role': role, 'hwnd': int(hwnd), 'message': message,
                                                'wparam': int(wparam), 'own_thread_focus': int(self.user.GetFocus() or 0),
                                                'observed_monotonic_ns': str(observed_monotonic_ns)})
                if message == 0x0007 and editor and self.user.IsWindow(editor):
                    self.user.SetFocus(editor)
                    return 0
            except BaseException as error:
                self.callback_errors.append(str(error))
            return self.user.CallWindowProcW(previous, hwnd, message, wparam, lparam)
        address = ctypes.cast(callback, ctypes.c_void_p).value
        original = self.user.GetWindowLongPtrW(window, -4)
        require(original, 'Owned target original window procedure unavailable')
        self.window_procedures[int(window)] = {'original': original, 'callback': callback}
        previous = self.user.SetWindowLongPtrW(window, -4, address)
        require(previous == original, 'Owned target window subclass failed or changed concurrently')

    def pump_messages(self):
        message = W.MSG()
        while self.user.PeekMessageW(ctypes.byref(message), None, 0, 0, 1):
            self.user.TranslateMessage(ctypes.byref(message))
            self.user.DispatchMessageW(ctypes.byref(message))

    def focus_snapshot(self):
        require(not self.callback_errors, 'Owned window callback failed: ' + '; '.join(self.callback_errors))
        return {'foreground_hwnd': int(self.user.GetForegroundWindow() or 0),
                'own_thread_focus_hwnd': int(self.user.GetFocus() or 0),
                'target_hwnd': int(self.target), 'edit_hwnd': int(self.edit),
                'messages': list(self.focus_messages)}

    def target_preflight(self, expected):
        require(self.desktop is None, 'Independent target calibration must precede Desktop binding')
        require(valid_seed_text(expected), 'Only the original synthetic clipboard seed may calibrate the target')
        require(self.target_text() == '', 'Calibration requires the original empty target')
        self.activate()
        self.activate(alternate=True)
        # Exercise the same top-level-only restoration used by the product.
        # No late SetFocus(edit), target reactivation, or extra paste repairs it.
        require(self.user.SetForegroundWindow(self.target), 'Target calibration restoration denied')
        deadline = time.monotonic() + 2
        while True:
            self.pump_messages()
            focus = self.focus_snapshot()
            if focus['foreground_hwnd'] == int(self.target) and focus['own_thread_focus_hwnd'] == int(self.edit):
                break
            require(time.monotonic() < deadline, 'Restored target did not regain its editor focus')
            time.sleep(.01)
        sent = self.keys({'role': 'target', 'key': 'paste'})
        deadline = time.monotonic() + 2
        while True:
            self.pump_messages()
            actual = self.target_text()
            if actual == expected:
                break
            require(time.monotonic() < deadline, 'Independent target Ctrl+V calibration failed')
            time.sleep(.01)
        receipt = {'focus_before_input': focus, 'input': sent, 'actual_target_text': actual,
                   'paste_attempts': 1, 'focus_after_input': self.focus_snapshot(),
                   'restoration': 'SetForegroundWindow(top-level), ordinary WM_SETFOCUS editor forwarding'}
        require(self.user.SetWindowTextW(self.edit, ''), 'Could not clear the calibration text')
        require(self.target_text() == '', 'Calibration text remained in the product target')
        return receipt

    def candidate_query_diagnostic(self, pid):
        # A separate read-only query is evidence only, never an owned handle.
        access = 0x1000
        handle = self.kernel.OpenProcess(access, False, pid)
        result = {'requested_access': hex(access), 'opened': bool(handle), 'ownership_granted': False}
        if not handle:
            result['winerror'] = ctypes.get_last_error()
            return result
        try:
            created, exited, kernel, user = W.FILETIME(), W.FILETIME(), W.FILETIME(), W.FILETIME()
            if self.kernel.GetProcessTimes(handle, ctypes.byref(created), ctypes.byref(exited), ctypes.byref(kernel), ctypes.byref(user)):
                result['creation_time_100ns'] = str((created.dwHighDateTime << 32) | created.dwLowDateTime)
            else:
                result['times_winerror'] = ctypes.get_last_error()
            size = W.DWORD(32768)
            name = ctypes.create_unicode_buffer(size.value)
            if self.kernel.QueryFullProcessImageNameW(handle, 0, name, ctypes.byref(size)):
                result['image'] = name.value[:512]
            else:
                result['image_winerror'] = ctypes.get_last_error()
        except BaseException as error:
            result['query_error'] = str(error)[:256]
        finally:
            result['close_confirmed'] = bool(self.kernel.CloseHandle(handle))
            if not result['close_confirmed']:
                result['close_winerror'] = ctypes.get_last_error()
        return result

    def process(self, pid, phase='observation'):
        had_retained_handle = pid in self.handles
        if pid not in self.handles:
            access = 0x00100000 | 0x1000 | 1
            handle = self.kernel.OpenProcess(access, False, pid)
            if not handle:
                error = ctypes.get_last_error()
                if phase == 'tree' and error == 5:  # ERROR_ACCESS_DENIED
                    # A reused parent PID can connect an older protected process.
                    # Retain its query handle through parent confirmation.
                    handle = self.kernel.OpenProcess(0x1000, False, pid)
                    if handle:
                        self.read_only_candidates.add(pid)
                if not handle:
                    raise ProcessOpenError(pid, access, error, phase)
            self.handles[pid] = handle
        handle = self.handles[pid]
        read_only = pid in self.read_only_candidates
        require(not read_only or phase == 'tree' and pid not in self.validated_owned_handles,
                'Limited process handle cannot be used for owned observations')
        created, exited, kernel, user = W.FILETIME(), W.FILETIME(), W.FILETIME(), W.FILETIME()
        require(self.kernel.GetProcessTimes(handle, ctypes.byref(created), ctypes.byref(exited), ctypes.byref(kernel), ctypes.byref(user)), 'Owned process times unavailable')
        code = W.DWORD()
        require(self.kernel.GetExitCodeProcess(handle, ctypes.byref(code)), 'Owned original process exit unavailable')
        size = W.DWORD(32768)
        name = ctypes.create_unicode_buffer(size.value)
        queried = bool(self.kernel.QueryFullProcessImageNameW(handle, 0, name, ctypes.byref(size)))
        image_error = None if queried else ctypes.get_last_error()
        value = lambda t: (t.dwHighDateTime << 32) | t.dwLowDateTime
        if not (queried or code.value != 259 and pid in self.identities):
            cached = self.identities.get(pid)
            certificate = self.validated_owned_handles.get(pid)
            certificate_matches = bool(isinstance(certificate, dict) and isinstance(cached, dict)
                and certificate.get('handle') == handle and certificate.get('identity') == cached
                and cached.get('creation_time_100ns') == str(value(created)))
            raise RuntimeError('Owned image unavailable: ' + json.dumps({
                'pid': pid, 'phase': phase[:64] if isinstance(phase, str) else 'invalid_phase',
                'api': 'QueryFullProcessImageNameW',
                'winerror': image_error, 'buffer_capacity_chars': 32768,
                'observed_exit_code': code.value, 'creation_time_100ns': str(value(created)),
                'had_retained_handle': had_retained_handle, 'had_cached_identity': cached is not None,
                'validated_certificate_matches': certificate_matches}))
        image = name.value if queried else self.identities[pid]['image']
        identity = {'creation_time_100ns': str(value(created)), 'image': image}
        require(pid not in self.identities or self.identities[pid] == identity, 'Original process identity changed')
        self.identities[pid] = identity
        if read_only:
            return {'pid': pid, **identity, 'running': code.value == 259, 'read_only_candidate': True}
        memory = self.Memory()
        memory.cb = ctypes.sizeof(memory)
        measured = bool(self.psapi.GetProcessMemoryInfo(handle, ctypes.byref(memory), memory.cb))
        memory_error = None if measured else ctypes.get_last_error()
        return {'pid': pid, **identity,
                'running': code.value == 259, 'exit_code': None if code.value == 259 else code.value,
                'cpu_kernel_100ns': value(kernel), 'cpu_user_100ns': value(user),
                'working_set_bytes': memory.WorkingSetSize if measured else None,
                'private_commit_bytes': memory.PrivateUsage if measured else None,
                'memory_query': {'succeeded': measured, 'winerror': memory_error},
                'original_handle_retained': True}

    def bind(self, pid):
        require(self.desktop is None and self.binding_attempted_pid is None and isinstance(pid, int) and pid > 0, 'One original Desktop binding required')
        self.binding_attempted_pid = pid
        try:
            info = self.process(pid)
            require(info['running'] and Path(info['image']).resolve() == (self.root / 'candidate/dezirclip.exe').resolve(), 'Desktop original image differs')
        except BaseException as error:
            self.binding_error = 'Desktop ownership validation failed: ' + str(error)
            raise
        self.desktop = pid
        self.validated_owned_handles[pid] = {'handle': self.handles[pid], 'identity': dict(self.identities[pid])}
        return info

    def parent_snapshot(self):
        snapshot = self.kernel.CreateToolhelp32Snapshot(2, 0)
        require(snapshot and snapshot != ctypes.c_void_p(-1).value, 'Process snapshot unavailable')
        parents = {}
        try:
            entry = self.ProcessEntry()
            entry.dwSize = ctypes.sizeof(entry)
            phase = 'first'
            found = self.kernel.Process32FirstW(snapshot, ctypes.byref(entry))
            while True:
                if not found:
                    error = ctypes.get_last_error()
                    require(error == 18, 'Process snapshot enumeration failed: ' + json.dumps({'phase': phase, 'winerror': error}))
                    break
                parents[entry.th32ProcessID] = entry.th32ParentProcessID
                phase = 'next'
                found = self.kernel.Process32NextW(snapshot, ctypes.byref(entry))
        finally:
            self.kernel.CloseHandle(snapshot)
        return parents

    def authoritative_product_roots(self):
        require(type(self.desktop) is int and self.desktop > 0
                and self.desktop == self.binding_attempted_pid, 'Original Desktop root binding changed')
        return {'desktop_original': self.desktop}

    def tree(self):
        require(self.desktop, 'Desktop binding required')
        require(not getattr(self, 'preexisting_scope_error', None),
                'Pre-existing candidate scope failed: ' + str(getattr(self, 'preexisting_scope_error', None)))
        self.last_tree_scope = None
        def scope_limit(value, message):
            if not value:
                self.preexisting_scope_error = message
                raise RuntimeError(message)
        certificates = {pid: {'handle': entry['handle'], 'identity': dict(entry['identity'])}
                        for pid, entry in self.validated_owned_handles.items()}
        require(self.desktop in certificates, 'Desktop original handle was not authenticated')
        def verify_certificate(pid, certificate):
            require(self.validated_owned_handles == certificates,
                    'Authenticated retained handle, identity or certificate changed: certificate map')
            require(self.handles.get(pid) == certificate['handle']
                    and self.identities.get(pid) == certificate['identity'],
                    'Authenticated retained handle, identity or certificate changed: pid=' + str(pid))
        def created_at(identity):
            value = identity.get('creation_time_100ns')
            require(type(value) is str and value.isascii() and value.isdecimal()
                    and 0 < int(value) < 1 << 64, 'Positive original process creation time required')
            return int(value)
        def root_scope():
            roots = self.authoritative_product_roots()
            require(type(roots) is dict and roots and set(roots) <= {'desktop_original', 'service_original'}
                    and all(type(pid) is int and pid > 0 for pid in roots.values())
                    and len(set(roots.values())) == len(roots), 'Complete distinct authoritative product roots required')
            result = []
            for role, pid in sorted(roots.items()):
                require(pid in certificates, 'Authoritative product root is not authenticated')
                certificate = certificates[pid]
                verify_certificate(pid, certificate)
                identity = certificate['identity']
                result.append((role, pid, certificate['handle'], created_at(identity), identity['image']))
            result = tuple(result)
            previous = getattr(self, 'authoritative_root_scope', None)
            require(previous is None or previous == result, 'Authoritative product roots changed')
            if previous is None:
                self.authoritative_root_scope = result
            return result
        observations = {}
        for pid, certificate in sorted(certificates.items()):
            verify_certificate(pid, certificate)
            observations[pid] = self.process(pid, phase='authenticated-tree')
            verify_certificate(pid, certificate)
        original_roots = root_scope()
        root_floor = min(root[3] for root in original_roots)
        anchor_floor = min(created_at(certificate['identity']) for certificate in certificates.values())
        negative_floor = min(root_floor, anchor_floor)
        parents = self.parent_snapshot()
        # These exact original objects remain owned while their handles are held,
        # including a parent that exited before one of its children was found.
        owned = set(certificates)
        scope_limit(len(owned) <= MAX_SCOPE_CANDIDATES, 'Candidate scope exceeds the audit bound')
        while True:
            more = {pid for pid, parent in parents.items() if parent in owned}
            if more <= owned:
                break
            owned |= more
            scope_limit(len(owned) <= MAX_SCOPE_CANDIDATES, 'Candidate scope exceeds the audit bound')
        departed = {}
        for pid in sorted(owned - set(certificates)):
            try:
                observations[pid] = self.process(pid, phase='tree')
            except RuntimeError as error:
                query = self.candidate_query_diagnostic(pid) if pid not in self.handles else None
                if (isinstance(error, ProcessOpenError) and error.winerror == 87  # ERROR_INVALID_PARAMETER
                        and query and query.get('winerror') == 87 and query['opened'] is False):
                    # A newly discovered PID may have already exited. The
                    # confirmation snapshot must independently prove absence.
                    departed[pid] = {**error.details, 'first_parent': parents[pid], 'read_only_query': query}
                    continue
                raise RuntimeError(str(error) + '; candidate ancestry: ' + json.dumps({
                    'pid': pid, 'parent_pid': parents.get(pid),
                    'read_only_query': query,
                    'candidate_parent_graph': [(item, parents.get(item)) for item in sorted(owned)],
                    'authenticated_pids': sorted(certificates),
                    'root_floor_creation_time_100ns': str(root_floor),
                    'negative_floor_creation_time_100ns': str(negative_floor)})) from error
        candidates = {pid: {'handle': self.handles[pid], 'identity': dict(self.identities[pid])}
                      for pid in observations}
        require(set(candidates) | set(departed) == owned, 'Candidate tree identities are incomplete')
        # A PID can change generation between the first snapshot and OpenProcess.
        # Retain live candidates while confirming ancestry and absence.
        confirmed = self.parent_snapshot()
        for pid in departed:
            require(pid not in confirmed and pid not in self.handles and pid not in self.identities,
                    'Candidate was still present after both process opens failed: pid=' + str(pid))
        for pid, certificate in certificates.items():
            verify_certificate(pid, certificate)
        require(root_scope() == original_roots, 'Authoritative product roots changed during confirmation')
        excluded = set()
        for pid, candidate in candidates.items():
            require(self.handles.get(pid) == candidate['handle'] and self.identities.get(pid) == candidate['identity'],
                    'Candidate retained handle or identity changed during parent confirmation')
            if pid in certificates:
                continue
            parent = parents.get(pid)
            if parent not in candidates or confirmed.get(pid) != parent:
                raise RuntimeError('Candidate parent PID changed or disappeared between snapshots: ' + json.dumps({
                        'pid': pid, 'first_parent': parent, 'confirmed_parent': confirmed.get(pid),
                        'running': observations[pid]['running'], 'previously_authenticated': False}))
            created = created_at(candidate['identity'])
            if observations[pid].get('read_only_candidate'):
                require(created < negative_floor and candidate['identity']['image'],
                        'Limited process handle cannot prove a pre-existing candidate: pid=' + str(pid))
                excluded.add(pid)
            elif created < negative_floor:
                require(observations[pid]['memory_query']['succeeded'] is True,
                        'Pre-existing candidate query failed: pid=' + str(pid))
                excluded.add(pid)
        eligible = {pid: candidate for pid, candidate in candidates.items() if pid not in excluded}
        for pid, candidate in eligible.items():
            if pid in certificates:
                continue
            parent = parents.get(pid)
            if parent not in eligible:
                raise RuntimeError('Candidate parent is excluded from the authenticated scope: ' + json.dumps({
                    'pid': pid, 'parent_pid': parent, 'parent_excluded': parent in excluded}))
            created = created_at(candidate['identity'])
            parent_created = created_at(eligible[parent]['identity'])
            if not 0 < parent_created <= created:
                raise RuntimeError('Parent PID generation does not bind this child: ' + json.dumps({
                'pid': pid, 'parent_pid': parent, 'creation_time_100ns': str(created),
                'parent_creation_time_100ns': str(parent_created)}))
        roots_receipt = [{'role': root[0], 'pid': root[1],
            'creation_time_100ns': str(root[3]), 'image': root[4]} for root in original_roots]
        scope = {'complete': False, 'candidate_pids': sorted(owned),
                 'root_floor_creation_time_100ns': str(root_floor), 'authoritative_roots': roots_receipt,
                 'authenticated_anchor_floor_creation_time_100ns': str(anchor_floor),
                 'negative_floor_creation_time_100ns': str(negative_floor),
                 'authenticated_anchor_pids': sorted(certificates),
                 'departed_candidates': list(departed.values()),
                 'excluded_candidates': []}
        graph = [(pid, parents.get(pid), confirmed.get(pid)) for pid in sorted(owned)]
        graph_sha256 = hashlib.sha256(json.dumps(graph, separators=(',', ':')).encode('utf-8')).hexdigest()
        scope['candidate_parent_graph_sha256'] = graph_sha256
        exclusions = [dict(item) for item in getattr(self, 'preexisting_exclusions', [])]
        attempts = getattr(self, 'preexisting_close_attempts', 0)
        scope_limit(attempts + len(excluded) <= MAX_PREEXISTING_CLOSE_ATTEMPTS,
                    'Pre-existing close attempt audit bound exceeded')
        for pid in sorted(excluded):
            candidate = candidates[pid]
            require(self.handles.get(pid) == candidate['handle'] and self.identities.get(pid) == candidate['identity']
                    and pid not in self.validated_owned_handles, 'Pre-existing original handle or identity changed')
            key = (pid, candidate['identity']['creation_time_100ns'], candidate['identity']['image'])
            index = next((i for i, item in enumerate(exclusions)
                if (item['pid'], item['creation_time_100ns'], item['image']) == key), None)
            if index is None:
                scope_limit(len(exclusions) < MAX_PREEXISTING_IDENTITIES,
                            'Pre-existing identity audit bound exceeded')
                index = len(exclusions)
                exclusions.append({'pid': pid, **candidate['identity'],
                    'classification': 'created_before_all_authoritative_product_roots',
                    'previously_authenticated': False, 'close_only': True,
                    'close_attempts': 0, 'close_confirmed_count': 0, 'close_confirmed': False,
                    'first_candidate_parent_graph_sha256': graph_sha256,
                    'last_candidate_parent_graph_sha256': graph_sha256})
            receipt = {'pid': pid, **candidate['identity'], 'first_parent': parents[pid],
                       'confirmed_parent': confirmed[pid], 'aggregate_index': index,
                       'previously_authenticated': False, 'close_only': True, 'close_confirmed': False}
            if pid in self.read_only_candidates:
                receipt['query_access'] = '0x1000'
                exclusions[index]['read_only_query_confirmed'] = True
            scope['excluded_candidates'].append(receipt)
        # Audit aggregation never decides ownership: every encounter above queried
        # the newly opened object and both snapshots before consulting this table.
        scope_limit(len(json.dumps(exclusions, ensure_ascii=True).encode('utf-8')) <= MAX_SCOPE_AUDIT_BYTES
                    and len(json.dumps(scope, ensure_ascii=True).encode('utf-8')) <= MAX_SCOPE_AUDIT_BYTES,
                    'Candidate scope audit byte bound exceeded')
        self.preexisting_exclusions = exclusions
        self.last_tree_scope = scope
        for receipt in scope['excluded_candidates']:
            pid = receipt['pid']
            candidate = candidates[pid]
            aggregate = exclusions[receipt['aggregate_index']]
            require(self.handles.get(pid) == candidate['handle'] and self.identities.get(pid) == candidate['identity']
                    and pid not in self.validated_owned_handles, 'Pre-existing original handle or identity changed')
            self.preexisting_close_attempts = getattr(self, 'preexisting_close_attempts', 0) + 1
            aggregate['close_attempts'] += 1
            aggregate['close_confirmed'] = False
            aggregate['last_candidate_parent_graph_sha256'] = graph_sha256
            try:
                require(self.kernel.CloseHandle(candidate['handle']), 'Pre-existing original handle close failed: pid=' + str(pid))
                receipt['close_confirmed'] = True
                aggregate['close_confirmed'] = True
                aggregate['close_confirmed_count'] += 1
                require(self.handles.get(pid) == candidate['handle'] and self.identities.get(pid) == candidate['identity']
                        and pid not in self.validated_owned_handles, 'Pre-existing slot changed during close')
            except BaseException as error:
                self.preexisting_scope_error = str(error)
                receipt['error'] = str(error)
                aggregate['error'] = str(error)
                raise
            del self.handles[pid]
            del self.identities[pid]
            self.read_only_candidates.discard(pid)
        for pid, certificate in certificates.items():
            verify_certificate(pid, certificate)
        require(root_scope() == original_roots, 'Authoritative product roots changed before promotion')
        scope_limit(len(json.dumps(exclusions, ensure_ascii=True).encode('utf-8')) <= MAX_SCOPE_AUDIT_BYTES
                    and len(json.dumps(scope, ensure_ascii=True).encode('utf-8')) <= MAX_SCOPE_AUDIT_BYTES,
                    'Candidate scope audit byte bound exceeded')
        for pid, candidate in eligible.items():
            require(self.handles.get(pid) == candidate['handle'] and self.identities.get(pid) == candidate['identity'],
                    'Candidate retained handle or identity changed before promotion')
        # A complete query alone is insufficient: every edge and original object
        # must validate before any newly opened candidate can be terminated.
        self.validated_owned_handles.update({pid: candidate for pid, candidate in eligible.items() if pid not in certificates})
        scope['complete'] = True
        return [observations[pid] for pid in sorted(eligible)]

    def observe(self):
        # Before Desktop starts, calibration may inspect only this fixture's
        # windows. Product observations still use the original bound tree.
        processes = self.tree() if self.desktop is not None else []
        owned = {p['pid'] for p in processes if p['running']} | {os.getpid()}
        windows = []
        @self.enum_callback
        def collect(window, _):
            pid = W.DWORD()
            thread = self.user.GetWindowThreadProcessId(window, ctypes.byref(pid))
            if pid.value not in owned:
                return True
            name, cls = ctypes.create_unicode_buffer(512), ctypes.create_unicode_buffer(256)
            self.user.GetWindowTextW(window, name, len(name))
            self.user.GetClassNameW(window, cls, len(cls))
            rect = W.RECT()
            ok = bool(self.user.GetWindowRect(window, ctypes.byref(rect)))
            item = {'hwnd': int(window), 'pid': pid.value, 'thread_id': thread, 'title': name.value,
                    'class_name': cls.value, 'visible': bool(self.user.IsWindowVisible(window)),
                    'rect': {'x': rect.left, 'y': rect.top, 'width': rect.right - rect.left,
                             'height': rect.bottom - rect.top} if ok else None}
            if self.performance_mode:
                client = W.RECT()
                item['client_size'] = ({'width': client.right, 'height': client.bottom}
                                       if self.user.GetClientRect(window, ctypes.byref(client)) else None)
            windows.append(item)
            return True
        require(self.user.EnumWindows(collect, 0), 'Owned window enumeration failed')
        fg = self.user.GetForegroundWindow()
        foreground = next((w for w in windows if w['hwnd'] == fg), None)
        observation = {'processes': processes, 'windows': windows, 'foreground': foreground or {'kind': 'other-uninspected'},
                       'ownership_scope': getattr(self, 'last_tree_scope', None),
                       'target_hwnd': int(self.target), 'edit_hwnd': int(self.edit),
                       'alternate_hwnd': int(self.alternate),
                       'target_focus': self.focus_snapshot(),
                       'memory_scope': 'All observed Desktop descendants; working set/private commit are not PSS or USS.'}
        if self.performance_mode:
            observation['observed_monotonic_ns'] = str(time.monotonic_ns())
        return observation

    def resource_observation(self, request):
        processes = self.tree()
        hwnd, pid = request.get('panel_hwnd'), request.get('panel_pid')
        require(isinstance(hwnd, int) and hwnd > 0 and isinstance(pid, int) and pid > 0,
                'Explicit owned panel identity required')
        require(any(item['pid'] == pid and item['running'] for item in processes),
                'The original measured panel process has exited')
        owner = W.DWORD()
        require(self.user.GetWindowThreadProcessId(hwnd, ctypes.byref(owner)) and owner.value == pid,
                'Measured panel no longer belongs to its original process')
        main = request.get('main_hwnd')
        require(isinstance(main, int) and main > 0
                and self.user.GetWindowThreadProcessId(main, ctypes.byref(owner)) and owner.value == self.desktop,
                'The measured retained main window must still belong to the original Desktop')
        foreground = self.user.GetForegroundWindow()
        return {'processes': processes, 'observed_monotonic_ns': str(time.monotonic_ns()),
                'ownership_scope': getattr(self, 'last_tree_scope', None),
                'panel': {'hwnd': hwnd, 'pid': pid, 'visible': bool(self.user.IsWindowVisible(hwnd)),
                          'foreground': foreground == hwnd},
                'main': {'hwnd': main, 'visible': bool(self.user.IsWindowVisible(main))},
                'foreground_target': foreground == self.target}

    def activate(self, alternate=False):
        window, edit = (self.alternate, self.alternate_edit) if alternate else (self.target, self.edit)
        before = self.focus_snapshot()
        self.user.ShowWindow(window, 5)
        activated = bool(self.user.SetForegroundWindow(window))
        require(activated, 'Synthetic target activation was denied: ' + json.dumps({
            'role': 'alternate' if alternate else 'target', 'requested_hwnd': int(window),
            'before': before, 'after': self.focus_snapshot()}))
        self.user.SetFocus(edit)
        require(self.user.GetForegroundWindow() == window, 'Synthetic target is not foreground')
        return {'foreground_target': True, 'hwnd': int(window), 'alternate': alternate, 'target_focus': self.focus_snapshot()}

    def click_window_metadata(self, window):
        window = int(window or 0)
        pid, cls, rect = W.DWORD(), ctypes.create_unicode_buffer(256), W.RECT()
        exists = bool(window and self.user.IsWindow(window))
        thread = self.user.GetWindowThreadProcessId(window, ctypes.byref(pid)) if exists else 0
        if exists:
            self.user.GetClassNameW(window, cls, len(cls))
        positioned = exists and bool(self.user.GetWindowRect(window, ctypes.byref(rect)))
        return {'hwnd': window, 'exists': exists, 'pid': pid.value, 'thread_id': thread, 'class_name': cls.value,
                'parent_hwnd': int(self.user.GetParent(window) or 0) if exists else 0,
                'root_hwnd': int(self.user.GetAncestor(window, 2) or 0) if exists else 0,
                'owner_hwnd': int(self.user.GetWindow(window, 4) or 0) if exists else 0,
                'visible': bool(exists and self.user.IsWindowVisible(window)),
                'enabled': bool(exists and self.user.IsWindowEnabled(window)),
                'iconic': bool(exists and self.user.IsIconic(window)),
                'rect': [rect.left, rect.top, rect.right, rect.bottom] if positioned else None}

    def click_alternate(self):
        require(self.desktop is not None, 'External click requires the original Desktop binding')
        require(self.kernel.GetCurrentThreadId() == self.window_thread_id, 'Owned click must run on the original window thread')

        def state():
            rect = W.RECT()
            require(self.user.GetClientRect(self.alternate_edit, ctypes.byref(rect)), 'Owned editor client rectangle unavailable')
            return {'alternate': self.click_window_metadata(self.alternate),
                    'editor': self.click_window_metadata(self.alternate_edit),
                    'foreground': self.click_window_metadata(self.user.GetForegroundWindow()),
                    'client_rect': [rect.left, rect.top, rect.right, rect.bottom],
                    'virtual_desktop': [self.user.GetSystemMetrics(index) for index in (76, 77, 78, 79)]}

        def screen_point(client_point):
            point = W.POINT(*client_point)
            require(self.user.ClientToScreen(self.alternate_edit, ctypes.byref(point)), 'Owned click screen coordinates unavailable')
            return [point.x, point.y]

        def hit_point(point):
            return self.click_window_metadata(self.user.WindowFromPoint(W.POINT(*point)))

        initial = state()
        for name, cls in (('alternate', 'static'), ('editor', 'edit')):
            window = initial[name]
            require(window['exists'] and window['pid'] == os.getpid() and window['thread_id'] == self.window_thread_id
                    and window['class_name'].casefold() == cls and window['visible'] and window['enabled']
                    and not window['iconic'] and window['rect'] is not None, 'Original alternate window identity unavailable: ' + json.dumps(initial))
        require(initial['editor']['parent_hwnd'] == int(self.alternate)
                and initial['editor']['root_hwnd'] == int(self.alternate)
                and initial['alternate']['root_hwnd'] == int(self.alternate), 'Original alternate editor parent changed: ' + json.dumps(initial))
        foreground = initial['foreground']
        surface = next((item for item in self.tree() if item['pid'] == foreground['pid'] and item['running']
                        and Path(item['image']).resolve() == (self.root / 'candidate/dzc-surface.exe').resolve()), None)
        require(surface is not None and surface.get('original_handle_retained') is True
                and foreground['exists'] and foreground['visible'] and foreground['class_name']
                and foreground['rect'] is not None, 'Original native Surface is not foreground before the external click: ' + json.dumps(initial))
        process_keys = ('pid', 'creation_time_100ns', 'image', 'running', 'original_handle_retained')
        surface_identity = {key: surface[key] for key in process_keys}
        before = self.focus_snapshot()
        require(before['foreground_hwnd'] == foreground['hwnd'], 'Foreground changed before point planning: ' + json.dumps(initial))
        plan = plan_alternate_click(initial['client_rect'], initial['virtual_desktop'], int(self.alternate_edit), screen_point, hit_point)
        plan.update(initial_state=initial, foreground_process=surface_identity, before=before)

        def recheck(selected):
            try:
                process = self.process(surface_identity['pid'])
                identity = {key: process[key] for key in process_keys}
                current = state()
                current_point = screen_point(selected['client_point'])
                focus = self.focus_snapshot()
                hit = hit_point(current_point)
                return {'state': current, 'screen_point': current_point, 'hit': hit, 'foreground_process': identity, 'focus': focus,
                        'unchanged': current == initial and current_point == selected['screen_point']
                        and hit == current['editor'] and identity == surface_identity
                        and focus['foreground_hwnd'] == foreground['hwnd']}
            except BaseException as error:
                return {'unchanged': False, 'error': str(error)}

        def send(absolute):
            inputs = (self.Input * 3)()
            inputs[0].mi = self.Mouse(*absolute, 0, 0x8000 | 0x4000 | 0x0001, 0, 0)
            inputs[1].mi = self.Mouse(0, 0, 0, 0x0002, 0, 0)
            inputs[2].mi = self.Mouse(0, 0, 0, 0x0004, 0, 0)
            return self.user.SendInput(3, inputs, ctypes.sizeof(self.Input))

        sent = send_planned_click(plan, recheck, send)
        selected = plan['probes'][plan['selected_index']]
        receipt = {'method': 'one-native-mouse-click', 'sent': sent, 'hwnd': int(self.alternate),
                   'edit_hwnd': int(self.alternate_edit), 'pid': os.getpid(), 'thread_id': self.window_thread_id,
                   'screen_point': selected['screen_point'], 'absolute_point': selected['absolute_point'],
                   'virtual_desktop': initial['virtual_desktop'], 'hit_hwnd': int(self.alternate_edit), 'before': before, 'click_plan': plan}
        deadline = time.monotonic() + 2
        while True:
            self.pump_messages()
            after = self.focus_snapshot()
            if after['foreground_hwnd'] == int(self.alternate) and after['own_thread_focus_hwnd'] == int(self.alternate_edit):
                return {**receipt, 'after': after}
            require(time.monotonic() < deadline, 'Single owned click did not focus its editor: ' + json.dumps({**receipt, 'after': after}))
            time.sleep(.01)

    def click_search(self, request):
        require(request.get('role') == 'search', 'Only search may be activated')
        if request.get('pid') != self.desktop:
            return self.click_surface_control(request)
        hwnd = request.get('panel_hwnd')
        panels = [w for w in self.observe()['windows'] if w['pid'] == self.desktop and w['visible']
                  and w['class_name'] == 'Tauri Window']
        require(len(panels) == 1 and panels[0]['hwnd'] == hwnd and panels[0]['title'] == ''
                and panels[0].get('client_size') == PERFORMANCE_PANEL_CLIENT_SIZE,
                'Only the original visible Quick Paste panel may be clicked')
        return self.click_desktop_point(hwnd, request)

    def click_surface_control(self, request):
        pid, hwnd = request.get('pid'), request.get('panel_hwnd')
        role, name = request.get('role'), request.get('name')
        require(type(pid) is int and pid > 0 and type(hwnd) is int and hwnd > 0, 'Observed Surface identity required')
        require(role in ('search', 'fixture-row'), 'Click requires a known Surface control')
        if role == 'fixture-row':
            require(isinstance(name, str) and name.startswith('Native Surface ') and name.endswith(' synthetic payload')
                    and len(name) <= 128, 'Only the original synthetic QA row can be clicked')
        else:
            name = 'Search\u2026'
        observed = self.accessibility(pid, hwnd, passive_search=role == 'search')
        require(observed['hwnd'] == hwnd, 'Observed Surface HWND changed')
        control_type = 'ControlType.Edit' if role == 'search' else 'ControlType.Button'
        matches = [item for item in observed['elements'] if item['name'] == name
                   and item['control_type'] == control_type and item['enabled'] and not item['offscreen']]
        require(len(matches) == 1, 'Exact accessible Surface control unavailable')
        bounds = matches[0]['bounds']
        require(bounds['width'] >= 2 and bounds['height'] >= 2, 'Accessible Surface control has no click area')
        point = [round(bounds['x'] + bounds['width'] / 2), round(bounds['y'] + bounds['height'] / 2)]
        return self.click_owned_panel(pid, hwnd, point, 'dzc-surface.exe')

    def click_main_control(self, request):
        hwnd = request.get('main_hwnd')
        require(type(hwnd) is int and hwnd > 0 and self.desktop, 'Original Desktop binding required')
        owned = [w for w in self.observe()['windows'] if w['pid'] == self.desktop and w['visible']
                 and w['title'] == 'DezirClip' and w['class_name'] == 'Tauri Window']
        require(len(owned) == 1 and owned[0]['hwnd'] == hwnd, 'Only the visible bound main window may be clicked')
        return self.click_desktop_point(hwnd, request)

    def click_desktop_point(self, hwnd, request):
        rect = W.RECT()
        require(self.user.GetClientRect(hwnd, ctypes.byref(rect)), 'Missing Desktop client rectangle')
        coords = [request.get(k) for k in ('x', 'y')]
        require(all(type(v) in (int, float) and 0 < v < 1 for v in coords), 'Invalid sampled control point')
        point = W.POINT(round(coords[0] * rect.right), round(coords[1] * rect.bottom))
        require(self.user.ClientToScreen(hwnd, ctypes.byref(point)), 'Missing Desktop screen coordinates')
        return self.click_owned_panel(self.desktop, hwnd, [point.x, point.y], 'dezirclip.exe')

    def click_owned_panel(self, pid, hwnd, point, executable):
        virtual = [self.user.GetSystemMetrics(index) for index in (76, 77, 78, 79)]
        absolute = absolute_mouse_point(*point, *virtual)
        process = self.process(pid)
        require(process['running'] and process.get('original_handle_retained') is True
                and Path(process['image']).resolve() == (self.root / 'candidate' / executable).resolve(),
                'Window process identity changed before the click')
        metadata = self.click_window_metadata(hwnd)
        hit = self.click_window_metadata(self.user.WindowFromPoint(W.POINT(*point)))
        before = self.focus_snapshot()
        require(metadata['pid'] == pid and metadata['visible'] and metadata['enabled'] and not metadata['iconic']
                and hit['root_hwnd'] == hwnd and (hit['pid'] == pid or pid == self.desktop and any(
                    p['pid'] == hit['pid'] and p['running'] for p in self.tree())), 'Pointer must hit the bound panel or its WebView child')
        require(before['foreground_hwnd'] == int(self.target) and before['own_thread_focus_hwnd'] == int(self.edit),
                'Click requires the actual original editor to retain focus before input')
        inputs = (self.Input * 3)()
        inputs[0].mi = self.Mouse(*absolute, 0, 0x8000 | 0x4000 | 0x0001, 0, 0)
        inputs[1].mi = self.Mouse(0, 0, 0, 0x0002, 0, 0)
        inputs[2].mi = self.Mouse(0, 0, 0, 0x0004, 0, 0)
        input_monotonic_ns = str(time.monotonic_ns())
        sent = self.user.SendInput(3, inputs, ctypes.sizeof(self.Input))
        require(sent == 3, 'Owned pointer click was incomplete')
        return {'before': before, 'hit': hit, 'point': point, 'sent': sent, 'input_monotonic_ns': input_monotonic_ns}

    def target_text(self):
        text = ctypes.create_unicode_buffer(4097)
        self.user.GetWindowTextW(self.edit, text, len(text))
        require(len(text.value) < 4096, 'Synthetic target text exceeded its bound')
        return text.value

    def keyboard_snapshot(self):
        began = time.monotonic_ns()
        down = {name: bool(self.user.GetAsyncKeyState(vk) & 0x8000) for name, vk in KEY_STATE_DIAGNOSTICS}
        return {'began_monotonic_ns': str(began), 'completed_monotonic_ns': str(time.monotonic_ns()),
                'down': down, 'scope': 'Fixed modifiers, Insert and F10 high-bit observations only; sequential reads, not an atomic state or message-delivery acknowledgement. Zero may also mean unavailable state.'}

    def keys(self, request):
        observation = self.observe()
        foreground = observation['foreground']
        role = request.get('role')
        if role == 'target':
            require(foreground.get('hwnd') == int(self.target), 'Input target is not the dedicated foreground target')
        elif role == 'surface':
            require(any(p['pid'] == foreground.get('pid') and Path(p['image']).resolve() == (self.root / 'candidate/dzc-surface.exe').resolve() for p in observation['processes']), 'Native Surface is not foreground')
        elif self.performance_mode and role == 'tauri':
            require(foreground.get('pid') == self.desktop and foreground.get('hwnd') == request.get('panel_hwnd')
                    and foreground.get('title') == '' and foreground.get('class_name') == 'Tauri Window'
                    and foreground.get('visible') and foreground.get('client_size') == PERFORMANCE_PANEL_CLIENT_SIZE,
                    'Input requires the exact observed foreground Tauri panel with a 480x360 client area')
            require(self.process(self.desktop)['running'], 'Original Desktop has exited')
        else:
            raise RuntimeError('Only explicit target/Surface input is permitted')
        inputs = []
        def key(vk, scan=0, flags=0):
            item = self.Input()
            item.type = 1
            item.ki = self.Keyboard(vk, scan, flags, 0, 0)
            inputs.append(item)
        chords = {'hotkey': [0x11, 0x12, 0x10, 0x79], 'select-all': [0x11, 0x41],
                  'escape': [0x1B], 'enter': [0x0D], 'down': [0x28], 'up': [0x26], 'paste': [0x11, 0x56]}
        if self.performance_mode:
            chords['backspace'] = [0x08]
        if request.get('key'):
            require(request['key'] in chords, 'Unrecognized bounded key command')
            if request['key'] == 'paste':
                require(role == 'target' and self.user.GetFocus() == self.edit, 'Calibration paste requires the owned foreground editor')
            keys = chords[request['key']]
            for vk in keys:
                key(vk)
            for vk in reversed(keys):
                key(vk, flags=2)
        if request.get('text') is not None:
            text = request['text']
            require(isinstance(text, str) and 0 < len(text) <= 128 and text.isascii() and text.isprintable(), 'Only bounded synthetic query text is allowed')
            for value in text.encode('utf-16-le')[::2]:
                key(0, value, 4)
                key(0, value, 6)
        require(inputs, 'Native input must not be empty')
        array = (self.Input * len(inputs))(*inputs)
        keyboard_before = self.keyboard_snapshot()
        initial_keyboard = keyboard_before
        if self.performance_mode and role == 'target' and request.get('key') == 'hotkey':
            # The previous Shift+Insert can deliver the pasted text before
            # releasing Shift. Start the next measured chord with clean keys.
            deadline = time.monotonic() + 1
            while any(keyboard_before['down'].values()):
                require(time.monotonic() < deadline, 'Previous synthetic input did not release its keys')
                self.pump_messages()
                time.sleep(.005)
                keyboard_before = self.keyboard_snapshot()
            require(self.user.GetForegroundWindow() == self.target and self.user.GetFocus() == self.edit,
                    'The owned editor lost focus before the comparison hotkey')
        input_monotonic_ns = time.monotonic_ns()
        sent = self.user.SendInput(len(inputs), array, ctypes.sizeof(self.Input))
        input_returned_monotonic_ns = time.monotonic_ns()
        keyboard_after = self.keyboard_snapshot()
        require(sent == len(inputs), 'SendInput did not accept the complete original input')
        return {'sent': sent, 'foreground_before': foreground, 'native_input': True, 'target_focus': self.focus_snapshot(),
                'input_monotonic_ns': str(input_monotonic_ns), 'input_returned_monotonic_ns': str(input_returned_monotonic_ns),
                'keyboard_initial': initial_keyboard, 'keyboard_before': keyboard_before, 'keyboard_after': keyboard_after}

    def accessibility(self, pid, panel_hwnd=None, *, passive_search=False):
        observation = self.observe()
        if self.performance_mode and pid == self.desktop:
            windows = [w for w in observation['windows'] if w['pid'] == self.desktop and w['visible'] and w['class_name'] == 'Tauri Window']
            require(isinstance(panel_hwnd, int) and len(windows) == 1, 'Explicit unique original Tauri panel required for UIA')
            window = windows[0]
            require(window['hwnd'] == panel_hwnd and window['title'] == ''
                    and window.get('client_size') == PERFORMANCE_PANEL_CLIENT_SIZE
                    and observation['foreground'].get('hwnd') == panel_hwnd
                    and observation['foreground'].get('pid') == self.desktop
                    and self.process(self.desktop)['running'],
                    'UIA requires the exact original foreground Tauri panel with a 480x360 client area')
        else:
            window = next((w for w in observation['windows'] if w['pid'] == pid and w['visible']), None)
            require(window is not None, 'No visible window for the original owned Surface UIA query')
            require(any(p['pid'] == pid and Path(p['image']).resolve() == (self.root / 'candidate/dzc-surface.exe').resolve() for p in observation['processes']), 'UIA is limited to the actual owned Surface')
            if self.performance_mode:
                foreground = int(self.target) if passive_search else panel_hwnd
                require(panel_hwnd == window['hwnd'] and observation['foreground'].get('hwnd') == foreground
                        and window.get('client_size') == PERFORMANCE_PANEL_CLIENT_SIZE,
                        'UIA requires the original Surface panel and expected foreground')
        script = r'''[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
Add-Type -AssemblyName UIAutomationClient
$root = [System.Windows.Automation.AutomationElement]::FromHandle([IntPtr]([long]$env:DZC_QA_UIA_HWND))
if (-not $root) { throw 'Owned UIA root unavailable' }
$items = $root.FindAll([System.Windows.Automation.TreeScope]::Descendants, [System.Windows.Automation.Condition]::TrueCondition)
if ($items.Count -gt 512) { throw 'Owned UIA tree exceeded bound' }
$rows = @()
foreach ($item in $items) {
  $name = $item.Current.Name
  if ($name.Length -gt 1024) { throw 'Owned UIA name exceeded bound' }
  $value = $null
  $pattern = $null
  if ($item.TryGetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern, [ref]$pattern)) {
    $value = $pattern.Current.Value
    if ($value.Length -gt 128) { throw 'Owned input value exceeded bound' }
  }
  $bounds = $item.Current.BoundingRectangle
  $rows += @{ name=$name; value=$value; control_type=$item.Current.ControlType.ProgrammaticName; enabled=$item.Current.IsEnabled; offscreen=$item.Current.IsOffscreen;
              bounds=@{ x=$bounds.X; y=$bounds.Y; width=$bounds.Width; height=$bounds.Height } }
}
ConvertTo-Json -InputObject $rows -Depth 5 -Compress
'''
        env = {**os.environ, 'DZC_QA_UIA_HWND': str(window['hwnd'])}
        result = subprocess.run(['powershell.exe', '-NoProfile', '-NonInteractive', '-Command', script],
            env=env, capture_output=True, timeout=8, creationflags=0x08000000)
        require(result.returncode == 0 and len(result.stdout) <= 256 * 1024, 'Actual owned UIA query failed: ' + result.stderr.decode(errors='replace')[:1000])
        return {'hwnd': window['hwnd'], 'pid': pid, 'elements': json.loads(result.stdout.decode('utf-8-sig') or '[]')}

    def cleanup(self):
        forced, errors, final_processes, unconfirmed, pending = [], [], [], [], []
        pending_closed = []
        discovery_complete = True
        deadline = time.monotonic() + 10
        if getattr(self, 'binding_error', None):
            discovery_complete = False
            errors.append(self.binding_error)
        if self.desktop:
            try:
                self.tree()
            except BaseException:
                discovery_complete = False
                errors.append(traceback.format_exc())
        # Discovery failure remains fatal, but cannot skip the original handles
        # already retained before that failure. Never reopen a snapshot-only PID.
        for pid, handle in reversed(list(self.handles.items())):
            authenticated = getattr(self, 'validated_owned_handles', {}).get(pid)
            if authenticated != {'handle': handle, 'identity': self.identities.get(pid)}:
                pending.append(pid)
                discovery_complete = False
                errors.append('Unvalidated opened process handle; close only, ownership unknown: pid=' + str(pid))
                continue
            try:
                code = W.DWORD()
                require(self.kernel.GetExitCodeProcess(handle, ctypes.byref(code)), 'Owned original exit state unavailable')
                if code.value == 259:
                    require(self.kernel.TerminateProcess(handle, 1), 'Owned cleanup termination failed')
                    remaining_ms = max(0, min(5000, int((deadline - time.monotonic()) * 1000)))
                    require(self.kernel.WaitForSingleObject(handle, remaining_ms) == 0, 'Owned original process has not exited')
                    forced.append(pid)
                require(self.kernel.GetExitCodeProcess(handle, ctypes.byref(code)), 'Owned final exit state unavailable')
                final_processes.append({'pid': pid, **self.identities.get(pid, {}),
                                        'original_handle_retained': True, 'running': code.value == 259,
                                        'exit_code': None if code.value == 259 else code.value})
            except BaseException:
                unconfirmed.append(pid)
                errors.append(traceback.format_exc())
        remaining = [item for item in final_processes if item['running']]
        if remaining:
            errors.append('Owned processes remain alive')
        for window in (self.target, self.alternate):
            try:
                if window and self.user.IsWindow(window):
                    require(self.user.DestroyWindow(window), 'Synthetic target close failed')
            except BaseException:
                errors.append(traceback.format_exc())
        for pid, handle in self.handles.items():
            try:
                require(self.kernel.CloseHandle(handle), 'Original owned process handle close failed')
                if pid in pending:
                    pending_closed.append(pid)
            except BaseException:
                errors.append(traceback.format_exc())
        receipt = {'remaining_owned_processes': remaining if discovery_complete and not errors else None,
                   'remaining_known_processes': remaining, 'discovery_complete': discovery_complete,
                   'unconfirmed_known_pids': unconfirmed,
                   'unvalidated_pids': pending, 'unvalidated_handles_closed': pending_closed,
                   'forced_cleanup_pids': forced, 'final_owned_processes': final_processes,
                   'excluded_preexisting_candidates': list(getattr(self, 'preexisting_exclusions', [])),
                   'preexisting_close_attempts': getattr(self, 'preexisting_close_attempts', 0),
                   'last_ownership_scope': getattr(self, 'last_tree_scope', None),
                   'target_closed': not bool(self.user.IsWindow(self.target)),
                   'alternate_target_closed': not bool(self.user.IsWindow(self.alternate)),
                   'errors': errors, 'natural_application_shutdown_tested': False}
        save(self.root / 'native-known-cleanup.json', receipt)
        require(not errors, 'Original owned cleanup failed: ' + '\n'.join(errors))
        return receipt


def bootstrap(root, port, source):
    sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
    import release_windows_webview as webview
    # Reuse the original policy transaction with this actual CI context; its tag-only CLI is not called.
    context = {'mode': 'phase6_native_ci', 'source_revision': source, 'run_id': os.environ['GITHUB_RUN_ID'],
               'run_attempt': os.environ['GITHUB_RUN_ATTEMPT'], 'event_name': os.environ['GITHUB_EVENT_NAME']}
    api = webview.NativeWindows()
    state = root / 'webview-policy.json'
    redirects = []
    result = {'kind': 'phase6_owned_bootstrap', 'context': context, 'redirects': redirects}
    try:
        from release_identity_windows_paths import FOLDERS, query_known_folder
        observation = query_known_folder(FOLDERS['roaming'][0])
        result['roaming_known_folder'] = observation
        require(observation['hresult'] == 0 and observation['runtime_path'], 'Roaming KnownFolder query failed')
        roaming = Path(observation['runtime_path'])
        require(roaming.is_dir() and not roaming.is_symlink() and not roaming.is_junction(), 'A regular KnownFolder is required')
        roaming = roaming.resolve(strict=True)
        for identifier in ('io.github.qiyuanhuakai.dezirclip', 'com.tiez.clipboard'):
            directory = roaming / identifier
            require(not directory.exists() and not directory.is_symlink(), 'Existing application profile or redirect; fresh runner required')
        for identifier in ('io.github.qiyuanhuakai.dezirclip', 'com.tiez.clipboard'):
            directory = roaming / identifier
            directory.mkdir()
            identity = directory.stat()
            record = {'directory': str(directory), 'dev': identity.st_dev, 'ino': identity.st_ino, 'redirect_created': False}
            redirects.append(record)
            path = directory / 'datapath.txt'
            data = str(root / 'profile').encode('utf-8')
            with path.open('xb') as handle:
                handle.write(data); handle.flush(); os.fsync(handle.fileno())
            require(path.read_bytes() == data, 'Synthetic redirect readback differs')
            record.update(redirect_created=True, path=str(path), sha256=hashlib.sha256(data).hexdigest())
        webview.configure(api, state, root, root / 'webview', port, context)
        result['policy_mode'] = webview.read_json(state)[0]['mode']
        save(root / 'bootstrap.json', result)
        return webview, api, state, redirects
    except BaseException:
        result['error'] = traceback.format_exc()
        save(root / 'bootstrap-failed.json', result)
        restore_bootstrap(webview, api, state, redirects, root)
        raise


def restore_bootstrap(webview, api, state, redirects, root):
    errors = []
    if state.exists():
        try:
            webview.restore(api, state, webview.read_json(state)[0])
        except BaseException:
            errors.append(traceback.format_exc())
    for item in reversed(redirects):
        try:
            directory = Path(item['directory'])
            require(not directory.is_symlink() and not directory.is_junction(), 'Original owned redirect directory changed')
            identity = directory.stat()
            require((identity.st_dev, identity.st_ino) == (item['dev'], item['ino']), 'Redirect directory identity changed')
            if item['redirect_created']:
                path = Path(item['path'])
                require(not path.is_symlink() and hashlib.sha256(path.read_bytes()).hexdigest() == item['sha256'], 'Owned redirect changed; leave it intact')
                path.unlink()
            directory.rmdir()
        except BaseException:
            errors.append(traceback.format_exc())
    save(root / 'bootstrap-cleanup.json', {'errors': errors, 'only_created_redirects_removed': not errors})
    require(not errors, 'Owned bootstrap restoration failed')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--root', required=True)
    parser.add_argument('--source', required=True)
    parser.add_argument('--port', required=True, type=int)
    parser.add_argument('--performance', action='store_true')
    args = parser.parse_args()
    root = guarded_root(args.root, args.source)
    require(1024 <= args.port <= 65535, 'Explicit private loopback port required')
    if args.performance:
        require(os.environ.get('GITHUB_EVENT_NAME') == 'workflow_dispatch'
                and os.environ.get('RUNNER_ARCH') == 'X64'
                and os.environ.get('DZC_WINDOWS_PERFORMANCE_ENABLED') == 'true',
                'Explicit manual x64 performance opt-in required')
    state = bootstrap(root, args.port, args.source)
    native = None
    requests = queue.Queue(maxsize=32)
    def reader():
        try:
            for line in sys.stdin:
                require(len(line) <= 8192, 'QA control input exceeded its bound')
                requests.put(json.loads(line))
        finally:
            requests.put({'id': None, 'operation': 'stop'})
    failure = None
    try:
        native = Native(root, performance_mode=args.performance)
        threading.Thread(target=reader, daemon=True).start()
        print(json.dumps({'event': 'ready', 'target_pid': os.getpid(), 'target_hwnd': int(native.target)}), flush=True)
        deadline = time.monotonic() + (1080 if args.performance else 300)
        stopped = False
        while not stopped:
            require(time.monotonic() < deadline, 'Native QA control deadline expired')
            native.pump_messages()
            try:
                request = requests.get(timeout=0.01)
            except queue.Empty:
                continue
            operation = request.get('operation')
            try:
                if operation == 'stop':
                    stopped = True
                    value = {'stopping': True}
                elif operation == 'bind':
                    value = native.bind(request.get('pid'))
                    document = state[0].read_json(state[2])[0]
                    state[0].inspect(state[1], state[2], document, request['pid'], root / 'candidate/dezirclip.exe')
                elif operation == 'observe': value = native.observe()
                elif operation == 'observe-processes' and args.performance: value = native.resource_observation(request)
                elif operation == 'activate-target': value = native.activate()
                elif operation == 'activate-alternate': value = native.activate(alternate=True)
                elif operation == 'click-alternate': value = native.click_alternate()
                elif operation == 'click-search' and args.performance: value = native.click_search(request)
                elif operation == 'click-main-control' and not args.performance: value = native.click_main_control(request)
                elif operation == 'click-surface-control' and not args.performance: value = native.click_surface_control(request)
                elif operation == 'target-text':
                    value = {'text': native.target_text(), 'target_focus': native.focus_snapshot()}
                    if args.performance:
                        value['observed_monotonic_ns'] = str(time.monotonic_ns())
                elif operation == 'target-preflight': value = native.target_preflight(request.get('expected_text'))
                elif operation == 'clear-target':
                    require(native.user.SetWindowTextW(native.edit, ''), 'Cannot clear the synthetic target')
                    value = {'text': native.target_text()}
                elif operation == 'keys': value = native.keys(request)
                elif operation == 'accessibility': value = native.accessibility(request.get('pid'), request.get('panel_hwnd'))
                else: raise RuntimeError('Unknown QA control operation')
                print(json.dumps({'id': request.get('id'), 'value': value}), flush=True)
            except BaseException as error:
                print(json.dumps({'id': request.get('id'), 'error': str(error)}), flush=True)
    except BaseException:
        failure = traceback.format_exc()
        raise
    finally:
        cleanup = {'primary_error': failure}
        try:
            cleanup['native'] = native.cleanup() if native else {'not_created': True}
        except BaseException:
            cleanup['native_error'] = traceback.format_exc()
        # Never restore a policy while an owned application may still be running.
        if 'native_error' not in cleanup:
            try: restore_bootstrap(*state, root)
            except BaseException: cleanup['bootstrap_error'] = traceback.format_exc()
        save(root / 'native-cleanup.json', cleanup)
        require('native_error' not in cleanup and 'bootstrap_error' not in cleanup, 'Original owned cleanup failed')


if __name__ == '__main__':
    main()
