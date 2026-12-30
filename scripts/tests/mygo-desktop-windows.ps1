param([Parameter(Mandatory)][string]$Desktop, [string]$UpdateInstaller, [switch]$NativeMain, [switch]$Emoji, [switch]$Capture, [switch]$PinPreview, [switch]$Elevation, [switch]$InstalledElevation, [switch]$MiddleShortcut, [switch]$RichPaste, [switch]$DisabledPanels, [switch]$Quit, [switch]$RecoverService, [switch]$QuickPasteInput, [switch]$QuickPasteFollowPointer, [switch]$FileDrag, [switch]$Lifecycle, [switch]$WakeTiming, [switch]$WakeBackground, [switch]$TrayPaste)

$ErrorActionPreference = 'Stop'
$quickPasteKeys = '%c'
$ExpectedPointerMargin = 16
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or
    [Threading.Thread]::CurrentThread.GetApartmentState() -ne 'STA') {
    throw 'The clipboard and foreground-window test requires a disposable GitHub-hosted Windows STA session'
}
. (Join-Path $PSScriptRoot 'service-process-receipt.ps1')
Add-Type -AssemblyName System.Windows.Forms, UIAutomationClient, UIAutomationTypes
Add-Type -ReferencedAssemblies System.Windows.Forms, System.Drawing @'
using System;
using System.Runtime.InteropServices;
public sealed class MyGoPasteTargetTextBox : System.Windows.Forms.TextBox {
    readonly System.Collections.Generic.Queue<string> messages = new System.Collections.Generic.Queue<string>();
    [DllImport("user32.dll")] static extern short GetKeyState(int key);
    [DllImport("user32.dll")] static extern IntPtr GetFocus();
    [DllImport("user32.dll")] static extern IntPtr GetOpenClipboardWindow();
    void Record(string phase, int message, IntPtr parameter) {
        IntPtr clipboardWindow = GetOpenClipboardWindow();
        uint clipboardPid;
        MyGoInput.GetWindowThreadProcessId(clipboardWindow, out clipboardPid);
        if (messages.Count == 128) messages.Dequeue();
        messages.Enqueue(String.Format(
            "tick={0} phase={1} msg=0x{2:x} key=0x{3:x} ctrl={4} shift={5} alt={6} focus={7} foreground={8} clipboardWindow={9} clipboardPid={10} length={11}",
            System.Diagnostics.Stopwatch.GetTimestamp(), phase, message, parameter.ToInt64(),
            GetKeyState(0x11) < 0, GetKeyState(0x10) < 0, GetKeyState(0x12) < 0,
            GetFocus(), MyGoInput.GetForegroundWindow(), clipboardWindow, clipboardPid, TextLength));
    }
    public override bool PreProcessMessage(ref System.Windows.Forms.Message message) {
        bool tracked = message.Msg == 0x100 || message.Msg == 0x101 || message.Msg == 0x104 || message.Msg == 0x105;
        if (tracked) Record("preprocess-before", message.Msg, message.WParam);
        bool handled = base.PreProcessMessage(ref message);
        if (tracked) Record(handled ? "preprocess-handled" : "preprocess-unhandled", message.Msg, message.WParam);
        return handled;
    }
    public int FocusLosses { get; private set; }
    protected override void WndProc(ref System.Windows.Forms.Message message) {
        if (message.Msg == 0x8) FocusLosses++;
        bool tracked = message.Msg == 0x7 || message.Msg == 0x8 || message.Msg == 0x100 || message.Msg == 0x101 || message.Msg == 0x302;
        if (tracked) Record("dispatch-before", message.Msg, message.WParam);
        base.WndProc(ref message);
        if (tracked) Record("dispatch-after", message.Msg, message.WParam);
    }
    public string InputDiagnostics() { return String.Join(Environment.NewLine, messages.ToArray()); }
}
public static class MyGoInput {
    public static string WindowClass(IntPtr window) {
        var name = new System.Text.StringBuilder(128);
        return GetClassName(window, name, name.Capacity) == 0 ? "(none)" : name.ToString();
    }
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr window);
    [DllImport("user32.dll")] public static extern bool ShowWindowAsync(IntPtr window, int command);
    [DllImport("user32.dll")] public static extern bool IsIconic(IntPtr window);
    [DllImport("user32.dll")] public static extern bool IsZoomed(IntPtr window);
    [DllImport("user32.dll", EntryPoint="GetWindowLongPtrW")] public static extern IntPtr GetWindowLongPtr(IntPtr window, int index);
    [StructLayout(LayoutKind.Sequential)]
    struct KeyboardInput {
        public ushort key, scan;
        public uint flags, time;
        public UIntPtr extra;
    }
    [StructLayout(LayoutKind.Sequential)]
    struct Input {
        public uint kind;
        public KeyboardInput keyboard;
        // INPUT's union also fits MOUSEINPUT, eight bytes larger on both ABIs.
        public uint padding1, padding2;
    }
    [DllImport("user32.dll", SetLastError=true)] static extern uint SendInput(uint count, Input[] inputs, int size);
    [DllImport("user32.dll")] static extern short GetAsyncKeyState(int key);
    [DllImport("user32.dll")] static extern uint MapVirtualKeyW(uint key, uint mode);
    public static bool WinVReleased() {
        foreach (int key in new int[] { 0x10, 0x11, 0x12, 0x5B, 0x5C, 0x56 }) {
            if (GetAsyncKeyState(key) < 0) return false;
        }
        return true;
    }
    static Input Key(ushort key, uint flags) {
        return new Input { kind = 1, keyboard = new KeyboardInput {
            key = key, scan = (ushort)MapVirtualKeyW(key, 0), flags = flags
        }};
    }
    public static void WinV() {
        // Submit one complete chord, including extended left-Windows and
        // key-up flags. Never repeat a partially delivered activation.
        var keys = new Input[] { Key(0x5B, 1), Key(0x56, 0), Key(0x56, 2), Key(0x5B, 3) };
        if (SendInput((uint)keys.Length, keys, Marshal.SizeOf(typeof(Input))) != keys.Length)
            throw new System.ComponentModel.Win32Exception(Marshal.GetLastWin32Error());
    }
    [DllImport("user32.dll", SetLastError=true)] static extern bool RegisterHotKey(IntPtr window, int id, uint modifiers, uint key);
    [DllImport("user32.dll", SetLastError=true)] static extern bool UnregisterHotKey(IntPtr window, int id);
    [DllImport("psapi.dll", SetLastError=true)] public static extern bool EmptyWorkingSet(IntPtr process);
    public static bool MainTestShortcutAvailable() { return TestShortcutAvailable(0x78); } // Ctrl+Shift+F9
    public static bool TestShortcutAvailable(uint key) { return ChordAvailable(2 | 4, key); }
    public static bool WinVAvailable() { return ChordAvailable(8, 0x56); }
    static bool ChordAvailable(uint modifiers, uint key) {
        const int id = 0xD2C;
        if (!RegisterHotKey(IntPtr.Zero, id, modifiers, key)) {
            int error = Marshal.GetLastWin32Error();
            if (error == 1409) return false; // ERROR_HOTKEY_ALREADY_REGISTERED
            throw new System.ComponentModel.Win32Exception(error);
        }
        if (!UnregisterHotKey(IntPtr.Zero, id)) throw new System.ComponentModel.Win32Exception();
        return true;
    }
    [DllImport("advapi32.dll", SetLastError=true)] static extern bool OpenProcessToken(IntPtr process, uint access, out IntPtr token);
    [DllImport("advapi32.dll", SetLastError=true)] static extern bool GetTokenInformation(IntPtr token, int kind, IntPtr buffer, int size, out int needed);
    [DllImport("kernel32.dll")] static extern bool CloseHandle(IntPtr handle);
    public static int IntegrityLevel(IntPtr process) {
        IntPtr token;
        if (!OpenProcessToken(process, 8, out token)) throw new System.ComponentModel.Win32Exception();
        try {
            int size;
            GetTokenInformation(token, 25, IntPtr.Zero, 0, out size);
            if (size == 0) throw new System.ComponentModel.Win32Exception();
            IntPtr buffer = Marshal.AllocHGlobal(size);
            try {
                if (!GetTokenInformation(token, 25, buffer, size, out size)) throw new System.ComponentModel.Win32Exception();
                var sid = new System.Security.Principal.SecurityIdentifier(Marshal.ReadIntPtr(buffer));
                if (!sid.Value.StartsWith("S-1-16-", StringComparison.Ordinal)) throw new InvalidOperationException("Invalid integrity SID");
                return Int32.Parse(sid.Value.Substring(7));
            } finally { Marshal.FreeHGlobal(buffer); }
        } finally { CloseHandle(token); }
    }
    [StructLayout(LayoutKind.Sequential)]
    public struct Point { public int x, y; }
    public struct Rect { public int left, top, right, bottom; }
    [StructLayout(LayoutKind.Sequential)]
    struct CursorInfo { public uint size, flags; public IntPtr handle; public Point position; }
    [StructLayout(LayoutKind.Sequential)]
    struct GuiThreadInfo { public uint size, flags; public IntPtr active, focus, capture, menuOwner, moveSize, caret; public Rect caretRect; }
    [DllImport("user32.dll", SetLastError=true)] static extern bool GetCursorInfo(ref CursorInfo cursor);
    [DllImport("user32.dll", SetLastError=true)] static extern bool GetGUIThreadInfo(uint thread, ref GuiThreadInfo state);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern IntPtr LoadCursor(IntPtr instance, IntPtr name);
    static CursorInfo ReadCursor() {
        var cursor = new CursorInfo();
        cursor.size = (uint)Marshal.SizeOf(cursor);
        if (!GetCursorInfo(ref cursor)) throw new System.ComponentModel.Win32Exception();
        return cursor;
    }
    public static bool IsCursorSuppressed() {
        const uint CURSOR_SUPPRESSED = 2;
        var cursor = ReadCursor();
        return (cursor.flags & CURSOR_SUPPRESSED) != 0 && cursor.handle == IntPtr.Zero;
    }
    public static bool HasMoveCursor() {
        var cursor = ReadCursor();
        var move = LoadCursor(IntPtr.Zero, new IntPtr(32646)); // IDC_SIZEALL
        return move != IntPtr.Zero && cursor.handle == move;
    }
    public static bool IsMovingWindow(IntPtr window) {
        var state = new GuiThreadInfo();
        state.size = (uint)Marshal.SizeOf(state);
        uint process;
        var thread = GetWindowThreadProcessId(window, out process);
        if (thread == 0 || !GetGUIThreadInfo(thread, ref state)) throw new System.ComponentModel.Win32Exception();
        return state.moveSize == window;
    }
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr hwnd, out Rect rect);
    [DllImport("user32.dll")] public static extern bool GetClientRect(IntPtr hwnd, out Rect rect);
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")] public static extern IntPtr WindowFromPoint(Point point);
    [DllImport("user32.dll")] public static extern IntPtr GetAncestor(IntPtr hwnd, uint flags);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern IntPtr FindWindow(string cls, string title);
    public static IntPtr WindowWithTitle(string title) { return FindWindow(null,title); }
    public static IntPtr Taskbar() { return FindWindow("Shell_TrayWnd", null); }
    delegate bool EnumWindowCallback(IntPtr window, IntPtr parameter);
    [DllImport("user32.dll")] static extern bool EnumWindows(EnumWindowCallback callback, IntPtr parameter);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern int GetClassName(IntPtr window, System.Text.StringBuilder name, int size);
    [DllImport("user32.dll")] static extern bool PostMessage(IntPtr window, uint message, IntPtr wparam, IntPtr lparam);
    [DllImport("user32.dll")] static extern IntPtr SendMessage(IntPtr window, uint message, IntPtr wparam, IntPtr lparam);
    [DllImport("user32.dll")] static extern int GetMenuItemCount(IntPtr menu);
    [DllImport("user32.dll")] static extern bool GetMenuItemRect(IntPtr window, IntPtr menu, uint item, out Rect rect);
    public static IntPtr ResidentTrayExit(int process, out Rect rect) {
        return ResidentTrayItem(process, UInt32.MaxValue, out rect);
    }
    public static IntPtr ResidentTrayItem(int process, uint item, out Rect rect) {
        rect = new Rect();
        if (!ResidentTrayMenuVisible(process)) return IntPtr.Zero;
        IntPtr popup = FindWindow("#32768", null);
        IntPtr menu = SendMessage(popup, 0x1E1, IntPtr.Zero, IntPtr.Zero);
        int count = GetMenuItemCount(menu);
        if (count <= 0) return IntPtr.Zero;
        if (item == UInt32.MaxValue) item = (uint)(count - 1);
        return GetMenuItemRect(IntPtr.Zero, menu, item, out rect) ? popup : IntPtr.Zero;
    }
    public static bool ResidentTrayMenuVisible(int process) {
        IntPtr popup = FindWindow("#32768", null);
        uint owner; GetWindowThreadProcessId(popup, out owner);
        if (popup == IntPtr.Zero || owner != process || !IsWindowVisible(popup)) return false;
        IntPtr menu = SendMessage(popup, 0x1E1, IntPtr.Zero, IntPtr.Zero); // MN_GETHMENU
        return menu != IntPtr.Zero && GetMenuItemCount(menu) >= 3;
    }
    public static bool OpenResidentTrayMenu(int process) { return ResidentTrayEvent(process, 0x205); }
    public static bool ClickResidentTray(int process) { return ResidentTrayEvent(process, 0x202); }
    public struct IoCounters { public ulong ReadOperations, WriteOperations, OtherOperations, ReadBytes, WriteBytes, OtherBytes; }
    [DllImport("kernel32.dll", SetLastError=true)] public static extern bool GetProcessIoCounters(IntPtr process, out IoCounters counters);
    static bool ResidentTrayEvent(int process, int message) {
        IntPtr found = IntPtr.Zero;
        EnumWindows(delegate(IntPtr window, IntPtr unused) {
            uint owner; GetWindowThreadProcessId(window, out owner);
            var name = new System.Text.StringBuilder(128); GetClassName(window, name, 128);
            if (owner == process && name.ToString() == "MyGoApp") { found = window; return false; }
            return true;
        }, IntPtr.Zero);
        // The pinned MyGo backend's notification-area callbacks.
        return found != IntPtr.Zero && PostMessage(found, 0x8003, new IntPtr(1), new IntPtr(message));
    }
    [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
    [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr window, out uint processId);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern int GetWindowText(IntPtr window, System.Text.StringBuilder title, int capacity);
    [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr window);
    [DllImport("user32.dll", CharSet=CharSet.Unicode, SetLastError=true)] static extern IntPtr CreateWindowEx(
        uint ex, string cls, string title, uint style, int x, int y, int width, int height, IntPtr parent, IntPtr menu, IntPtr instance, IntPtr data);
    [DllImport("user32.dll")] public static extern bool DestroyWindow(IntPtr hwnd);
    [DllImport("user32.dll")] static extern bool UpdateWindow(IntPtr hwnd);
    [DllImport("user32.dll")] public static extern bool PrintWindow(IntPtr hwnd, IntPtr hdc, uint flags);
    public static IntPtr PreviewBackdrop(IntPtr preview, Rect r, bool white) {
        int width=r.right-r.left, height=r.bottom-r.top;
        // A non-activating stock STATIC control paints SS_BLACKRECT or SS_WHITERECT below the flyout.
        IntPtr hwnd=CreateWindowEx(0x08000080,"STATIC","",0x80000000u | (white?6u:4u),
            r.left,r.top,width,height,IntPtr.Zero,IntPtr.Zero,IntPtr.Zero,IntPtr.Zero);
        if (hwnd==IntPtr.Zero) throw new System.ComponentModel.Win32Exception();
        if (!SetWindowPos(hwnd,preview,r.left,r.top,width,height,0x50)) {
            DestroyWindow(hwnd); throw new InvalidOperationException("Cannot place preview backdrop");
        }
        UpdateWindow(hwnd);
        return hwnd;
    }
    [DllImport("user32.dll")] public static extern bool SetWindowPos(IntPtr window, IntPtr after, int x, int y, int width, int height, uint flags);
    [DllImport("dwmapi.dll")] public static extern int DwmGetWindowAttribute(IntPtr window, uint attribute, out uint value, uint size);
    [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
    [DllImport("user32.dll")] public static extern void mouse_event(uint flags, int dx, int dy, uint data, UIntPtr extra);
    [DllImport("user32.dll")] public static extern uint GetClipboardSequenceNumber();
    [DllImport("user32.dll")] static extern bool OpenClipboard(IntPtr owner);
    [DllImport("user32.dll")] static extern bool CloseClipboard();
    [DllImport("user32.dll", SetLastError=true)] static extern IntPtr GetClipboardData(uint format);
    [DllImport("kernel32.dll", SetLastError=true)] static extern UIntPtr GlobalSize(IntPtr memory);
    [DllImport("user32.dll")] static extern IntPtr GetClipboardOwner();
    [DllImport("user32.dll")] static extern bool IsClipboardFormatAvailable(uint format);
    [DllImport("kernel32.dll")] static extern IntPtr GlobalLock(IntPtr memory);
    [DllImport("kernel32.dll")] static extern bool GlobalUnlock(IntPtr memory);

    [DllImport("kernel32.dll")] static extern uint GetCurrentThreadId();
    public static bool CheckClipboardText(string expected, uint sequence, IntPtr readerWindow) {
        uint readerPid;
        if (readerWindow == IntPtr.Zero || GetWindowThreadProcessId(readerWindow, out readerPid) != GetCurrentThreadId())
            throw new InvalidOperationException("Clipboard verification requires a window on the calling thread");
        if (!OpenClipboard(readerWindow)) return false;
        try {
            if (sequence != GetClipboardSequenceNumber()) throw new InvalidOperationException("Clipboard sequence changed before verification");
            IntPtr handle = GetClipboardData(13); // CF_UNICODETEXT
            int readError = Marshal.GetLastWin32Error();
            ulong size = handle == IntPtr.Zero ? 0 : GlobalSize(handle).ToUInt64();
            int sizeError = Marshal.GetLastWin32Error();
            if (handle == IntPtr.Zero || size < (ulong)(expected.Length + 1) * 2) {
                uint ownerPid;
                GetWindowThreadProcessId(GetClipboardOwner(), out ownerPid);
                throw new InvalidOperationException(String.Format(
                    "Clipboard does not contain the complete selected text: handle={0}, bytes={1}, expectedBytes={2}, readError={3}, sizeError={4}, available={5}, ownerPid={6}, sequence={7}",
                    handle.ToInt64(), size, (expected.Length + 1) * 2, readError, sizeError, IsClipboardFormatAvailable(13), ownerPid, sequence));
            }
            IntPtr data = GlobalLock(handle);
            if (data == IntPtr.Zero) throw new InvalidOperationException("Clipboard text handle is unreadable");
            try {
                if (Marshal.PtrToStringUni(data, expected.Length) != expected || Marshal.ReadInt16(data, expected.Length * 2) != 0)
                    throw new InvalidOperationException("Clipboard text differs from the selected entry");
            } finally { GlobalUnlock(handle); }
            return true;
        } finally { CloseClipboard(); }
    }
}
'@
$null = [MyGoInput]::SetProcessDPIAware()

function Wait-Until([scriptblock]$Check, [string]$Failure, [int]$Seconds = 30) {
    $clock = [Diagnostics.Stopwatch]::StartNew()
    while ($clock.Elapsed.TotalSeconds -lt $Seconds) {
        [Windows.Forms.Application]::DoEvents()
        $result = & $Check
        if ($result) { return $result }
        Start-Sleep -Milliseconds 80
    }
    throw $Failure
}

function Move-HostedOverlayAside([IntPtr]$Window) {
    # Only on the disposable ARM64 runner. Each Explorer restart can
    # create another welcome surface, backdrop or WSL console. Never
    # accept prompts, close processes or click through an unknown window.
    if ($env:RUNNER_ARCH -ne 'ARM64' -or $Window -eq [IntPtr]::Zero -or
        [MyGoInput]::IsIconic($Window) -or ![MyGoInput]::IsWindowVisible($Window)) { return $false }
    $class = [MyGoInput]::WindowClass($Window)
    if ($class -notin @('Windows.UI.Core.CoreWindow', 'UserOOBEWindowClass', 'ConsoleWindowClass')) { return $false }
    [uint32]$shellOwner = 0
    $null = [MyGoInput]::GetWindowThreadProcessId($Window, [ref]$shellOwner)
    $overlay = Get-Process -Id $shellOwner -ErrorAction SilentlyContinue
    if (!$overlay -or $overlay.SessionId -ne (Get-Process -Id $PID).SessionId) { return $false }
    $welcome = $class -eq 'Windows.UI.Core.CoreWindow' -and $overlay.ProcessName -eq 'WWAHost'
    $backdrop = $class -eq 'UserOOBEWindowClass' -and $overlay.ProcessName -eq 'explorer'
    $console = $class -eq 'ConsoleWindowClass' -and $overlay.Path -eq (Join-Path $env:SystemRoot 'System32\wsl.exe')
    if (!$welcome -and !$backdrop -and !$console) { return $false }
    if (!$minimized.ContainsKey($Window) -or $minimized[$Window] -ne $shellOwner) {
        Write-Host "Minimizing the hosted ARM64 $class overlay (handle=$Window)"
    }
    $minimized[$Window] = $shellOwner
    $null = [MyGoInput]::ShowWindowAsync($Window, 6)
    return $true
}

function Get-AccessibleCenter($root, $row) {
    $rect = $row.GetCurrentPropertyValue([Windows.Automation.AutomationElement]::BoundingRectangleProperty)
    if (!$rect.IsEmpty -and $rect.Width -gt 0 -and $rect.Height -gt 0) {
        return [Drawing.Point]::new($rect.Left + $rect.Width / 2, $rect.Top + $rect.Height / 2)
    }
    if ($env:RUNNER_ARCH -ne 'ARM64') { return }
    # Windows PowerShell on ARM64 can report 0,0,0,0 for a visible
    # control. A modal subtree need not own an HWND. Walk to its real
    # window while keeping the search scoped to the requested UIA node.
    $owner = $root.Current.ProcessId
    $walker = [Windows.Automation.TreeWalker]::RawViewWalker
    $parent = $root
    while ($parent -and $parent.Current.ProcessId -eq $owner -and !$parent.Current.NativeWindowHandle) {
        $parent = $walker.GetParent($parent)
    }
    if (!$parent -or $parent.Current.ProcessId -ne $owner) { return }
    $window = [IntPtr]$parent.Current.NativeWindowHandle
    $bounds = [MyGoInput+Rect]::new()
    if ($window -eq [IntPtr]::Zero -or ![MyGoInput]::GetWindowRect($window, [ref]$bounds)) { return }
    # FromPoint resolves the covering window even when the expected row
    # is present in the accessibility tree. Retry after a hosted overlay.
    $foreground = [MyGoInput]::GetForegroundWindow()
    if ($foreground -ne $window -and (Move-HostedOverlayAside $foreground)) { return }
    $names = @{}
    function Test-RowHit([int]$px, [int]$py) {
        $target = [Windows.Automation.AutomationElement]::FromPoint([Windows.Point]::new($px, $py))
        while ($target -and $target.Current.ProcessId -eq $owner -and ![Windows.Automation.Automation]::Compare($target, $root)) {
            # A transient UIA node can lose its type between queries.
            # A diagnostic name must never substitute for the runtime ID.
            $kind = $target.Current.ControlType
            if ($kind -and $kind.ProgrammaticName) { $names[$kind.ProgrammaticName] = $true }
            if ([Windows.Automation.Automation]::Compare($target, $row)) { return $true }
            $target = $walker.GetParent($target)
        }
        return $false
    }
    # The first matching pixel can be a search icon, the drag margin or
    # the left end of a slider. Bisect the hit area along each axis and
    # recheck the result in case a scrolling row moved during the scan.
    function Find-HitEdge([int]$inside, [int]$outside, [int]$fixed, [bool]$horizontal) {
        while ([Math]::Abs($outside - $inside) -gt 1) {
            $mid = [int](($inside + $outside) / 2)
            $hit = if ($horizontal) { Test-RowHit $mid $fixed } else { Test-RowHit $fixed $mid }
            if ($hit) { $inside = $mid } else { $outside = $mid }
        }
        return $inside
    }
    # Probe both edges and the centre first, then cover the whole client.
    # Even the window buttons must resolve to the requested UIA runtime ID.
    $columns = @(($bounds.left + 50), ($bounds.right - 32), ($bounds.right - 80), [int](($bounds.left + $bounds.right) / 2))
    for ($x = $bounds.left + 12; $x -lt $bounds.right; $x += 24) { $columns += $x }
    foreach ($x in $columns) {
        for ($y = $bounds.top + 16; $y -lt $bounds.bottom; $y += 18) {
            if (!(Test-RowHit $x $y)) { continue }
            $top = Find-HitEdge $y ($bounds.top - 1) $x $false
            $bottom = Find-HitEdge $y $bounds.bottom $x $false
            $cy = [int](($top + $bottom) / 2)
            $left = Find-HitEdge $x ($bounds.left - 1) $cy $true
            $right = Find-HitEdge $x $bounds.right $cy $true
            $cx = [int](($left + $right) / 2)
            if (!(Test-RowHit $cx $cy)) { return }
            Write-Host "Resolved the installed control through UIA hit testing at $cx,$cy"
            return [Drawing.Point]::new($cx, $cy)
        }
    }
    # Name enumeration can precede hit testing (only the pane and its
    # list have bounds), or the list item can be replaced mid-scan.
    # Let the caller reacquire the control under the same timeout.
    Write-Host "Waiting for UIA hit testing on $env:PROCESSOR_ARCHITECTURE. Controls hit: $($names.Keys -join ', ')"
    return $null
}

function Get-ControlPoint($root, [string]$Name, [Windows.Automation.ControlType]$Type = $null, [switch]$RequireEnabled) {
    $condition = [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty, $Name, [Windows.Automation.PropertyConditionFlags]::IgnoreCase)
    if ($Type) {
        $condition = [Windows.Automation.AndCondition]::new($condition,
            [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::ControlTypeProperty, $Type))
    }
    return Wait-Until {
        try {
            # A history card and its text can share a name. Find a visible
            # match before requesting any scroll. ARM64's UIA enumerate path
            # can also return nodes missing from a name-filtered query.
            $filter = $condition
            if ($env:RUNNER_ARCH -eq 'ARM64') { $filter = [Windows.Automation.Condition]::TrueCondition }
            $scroll = $null
            foreach ($row in $root.FindAll([Windows.Automation.TreeScope]::Descendants, $filter)) {
                $item = $row.Current
                if ($item.Name -ine $Name -or ($Type -and $item.ControlType -ne $Type) -or
                    ($RequireEnabled -and !$item.IsEnabled)) { continue }
                if ($item.IsOffscreen) {
                    if (!$scroll) { $null = $row.TryGetCurrentPattern([Windows.Automation.ScrollItemPattern]::Pattern, [ref]$scroll) }
                    continue
                }
                $point = Get-AccessibleCenter $root $row
                if ($point) { return $point }
            }
            if ($scroll) { $scroll.ScrollIntoView() }
        } catch [Windows.Automation.ElementNotAvailableException] {
            # The renderer replaced a descendant during layout. Resolve it
            # again under the same root before the caller sends any input.
            return $null
        }
    } "Control missing from the main-window accessibility tree: $Name"
}

function Get-SettingsCheckbox($root, [string]$Label) {
    $name = [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty, $Label)
    $type = [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::ControlTypeProperty, [Windows.Automation.ControlType]::CheckBox)
    $root.FindFirst([Windows.Automation.TreeScope]::Descendants, [Windows.Automation.AndCondition]::new($type, $name))
}

function Test-EdgeDocking($Main, $Root) {
    if (!(Get-SettingsCheckbox $Root 'Edge Docking')) {
        $name = [Windows.Automation.AutomationElement]::NameProperty
        $general = [Windows.Automation.OrCondition]::new(
            [Windows.Automation.PropertyCondition]::new($name, 'General'),
            [Windows.Automation.PropertyCondition]::new($name, 'General Settings'))
        $section = Wait-Until { $Root.FindFirst([Windows.Automation.TreeScope]::Descendants, $general) } 'General settings navigation unavailable'
        Click-Control $Main (Get-ControlPoint $Root $section.Current.Name)
    }
    $box = Wait-Until { Get-SettingsCheckbox $Root 'Edge Docking' } 'Edge docking setting unavailable'
    $toggle = $box.GetCurrentPattern([Windows.Automation.TogglePattern]::Pattern)
    $window = $Main.MainWindowHandle
    $screen = [Windows.Forms.Screen]::FromHandle($window).Bounds
    $before = [MyGoInput+Rect]::new()
    if (![MyGoInput]::GetWindowRect($window, [ref]$before)) { throw 'Cannot read initial window bounds' }
    $left = $screen.Right - ($before.right - $before.left)
    $top = $screen.Top + 60
    $insideY = $top + 80
    $null = [MyGoInput]::SetCursorPos($screen.Right - 25, $insideY)
    if (![MyGoInput]::SetWindowPos($window, [IntPtr]::Zero, $left, $top, 0, 0, 0x15)) { throw 'Cannot position the test window at the right edge' }
    $toggle.Toggle()
    $null = Wait-Until { $toggle.Current.ToggleState -eq [Windows.Automation.ToggleState]::On } 'Edge docking setting did not turn on'
    $null = [MyGoInput]::SetCursorPos($screen.Left + 20, $insideY)
    $null = Wait-Until { ![MyGoInput]::IsWindowVisible($window) } 'Windows edge docking did not retract the renderer'
    $null = [MyGoInput]::SetCursorPos($screen.Right - 1, $screen.Top + 10)
    Start-Sleep -Milliseconds 550
    if ([MyGoInput]::IsWindowVisible($window)) { throw 'Unrelated edge position revealed the renderer' }
    $null = [MyGoInput]::SetCursorPos($screen.Right - 1, $insideY)
    $null = Wait-Until { [MyGoInput]::IsWindowVisible($window) } 'Moving onto the original edge did not reveal the renderer'
    $revealed = [MyGoInput+Rect]::new()
    if (![MyGoInput]::GetWindowRect($window, [ref]$revealed) -or $revealed.right -gt $screen.Right -or $revealed.left -lt $screen.Left) { throw 'Revealed window is clipped' }
    $null = [MyGoInput]::SetCursorPos($screen.Left + 20, $insideY)
    $null = Wait-Until { ![MyGoInput]::IsWindowVisible($window) } 'Revealed window lost its docking anchor'
    $null = [MyGoInput]::SetCursorPos($screen.Right - 1, $insideY)
    $null = Wait-Until { [MyGoInput]::IsWindowVisible($window) } 'Second edge reveal failed'
    $box = Wait-Until { Get-SettingsCheckbox $Root 'Edge Docking' } 'Settings did not resume after the window returned'
    $toggle = $box.GetCurrentPattern([Windows.Automation.TogglePattern]::Pattern)
    $toggle.Toggle()
    $null = Wait-Until { $toggle.Current.ToggleState -eq [Windows.Automation.ToggleState]::Off } 'Edge docking setting did not turn off'
    $null = [MyGoInput]::SetCursorPos($screen.Left + 20, $insideY)
    Start-Sleep -Milliseconds 1100
    if (![MyGoInput]::IsWindowVisible($window)) { throw 'Disabled edge docking still retracted the renderer' }
    $null = [MyGoInput]::SetWindowPos($window, [IntPtr]::Zero, $before.left, $before.top, 0, 0, 0x15)
    Write-Output 'Verified renderer edge docking from Settings, right-edge retraction, bounded reveal and disabling'
}

function Test-SymbolPaste($main, $root, $edit, $form, $cli, [string]$serviceInstance) {
    $renderer = 'MyGo Native'
    $panelLabel = 'Emoji'
    if (Get-DesktopProcesses @($main.Id) | Where-Object Name -eq 'msedgewebview2.exe') {
        throw 'The native symbol picker started WebView2'
    }
    Click-Control $main (Get-ControlPoint $root $panelLabel)
    Click-Control $main (Get-ControlPoint $root 'Symbols')
    Click-Control $main (Get-ControlPoint $root 'Search by name or meaning')
    $null = Wait-Until { [MyGoInput]::GetForegroundWindow() -eq $main.MainWindowHandle } 'Symbol search did not acquire focus'
    [Windows.Forms.SendKeys]::SendWait('slnted equal')
    $symbol = [string][char]0x2a7d
    Click-Control $main (Get-ControlPoint $root $symbol ([Windows.Automation.ControlType]::Button) -RequireEnabled)
    $null = Wait-Until {
        $edit.Text -ceq $symbol -and $edit.Focused -and [MyGoInput]::GetForegroundWindow() -eq $form.Handle
    } "$renderer symbol picker did not paste the exact symbol into the original editor"
    $clipboardSequence = [MyGoInput]::GetClipboardSequenceNumber()
    $null = Wait-Until { [MyGoInput]::CheckClipboardText($symbol, $clipboardSequence, $form.Handle) } 'Clipboard remained locked after symbol delivery' 3
    $afterPaste = & $cli service status --json | ConvertFrom-Json
    if ($LASTEXITCODE -or $afterPaste.state.service_instance_id -cne $serviceInstance -or !$afterPaste.capture_owner) {
        throw 'Symbol paste did not preserve the original capture Service'
    }
    Write-Host "Verified $renderer fuzzy symbol search and exact paste into the original editor using an already-running Service"
}

function Click-Control($main, $point) {
    # Tray dismissal can leave the shell or no window in front. Bind mouse
    # input to the visible process and hit-test the actual point before down.
    $window = $main.MainWindowHandle
    [uint32]$ownerId = 0
    $null = [MyGoInput]::GetWindowThreadProcessId($window, [ref]$ownerId)
    if ($ownerId -ne $main.Id -or $main.HasExited -or ![MyGoInput]::IsWindowVisible($window)) {
        throw 'Main click requires the visible original process'
    }
    Click-WindowPoint $window $point
}

function Focus-MainSearch($main, $root) {
    $name = [Windows.Automation.AutomationElement]::NameProperty
    $condition = [Windows.Automation.OrCondition]::new(
        [Windows.Automation.PropertyCondition]::new($name, 'Search clipboard...'),
        [Windows.Automation.PropertyCondition]::new($name, [regex]::Unescape('Search clipboard\u2026')))
    $inputField = Wait-Until { $root.FindFirst([Windows.Automation.TreeScope]::Descendants, $condition) } 'Missing main search field'
    Click-Control $main (Get-ControlPoint $root $inputField.Current.Name)
    $null = Wait-Until { [MyGoInput]::GetForegroundWindow() -eq $main.MainWindowHandle } 'Main search did not take keyboard focus'
}

function Click-WindowPoint([IntPtr]$Window, $point) {
    if (![MyGoInput]::SetCursorPos($point.X, $point.Y)) { throw 'Could not position pointer on the control' }
    $hit = New-Object MyGoInput+Point
    $hit.x, $hit.y = $point.X, $point.Y
    if ([MyGoInput]::GetAncestor([MyGoInput]::WindowFromPoint($hit), 2) -ne $Window) {
        $actual = [MyGoInput]::GetAncestor([MyGoInput]::WindowFromPoint($hit), 2)
        [uint32]$blockingProcess = 0
        $null = [MyGoInput]::GetWindowThreadProcessId($actual, [ref]$blockingProcess)
        $ownerName = if ($blockingProcess) { (Get-Process -Id $blockingProcess -ErrorAction SilentlyContinue).ProcessName }
        Write-Host "Hit-test owner: $ownerName, handle: $actual, foreground: $([MyGoInput]::GetForegroundWindow()), working area: $([Windows.Forms.Screen]::PrimaryScreen.WorkingArea)"
        throw ("Control coordinates do not belong to the expected window. Session {0}, point {1},{2}, hit {3}, expected {4}" -f (Get-Process -Id $PID).SessionId, $hit.x, $hit.y, [MyGoInput]::WindowClass($actual), [MyGoInput]::WindowClass($Window))
    }
    [MyGoInput]::mouse_event(2, 0, 0, 0, [UIntPtr]::Zero)
    Start-Sleep -Milliseconds 120
    [MyGoInput]::mouse_event(4, 0, 0, 0, [UIntPtr]::Zero)
}

function Enter-FixtureEditor($Form, $Editor) {
    # A minimized shell welcome surface can still own the foreground.
    # Give it back to this test process via a real click on our own form.
    $Form.TopMost = $true
    try {
        $Form.BringToFront()
        $Form.Update()
        $point = $Editor.PointToScreen([Drawing.Point]::new(105, 10))
        $hit = New-Object MyGoInput+Point
        $hit.x, $hit.y = $point.X, $point.Y
        $null = Wait-Until {
            $cover = [MyGoInput]::GetAncestor([MyGoInput]::WindowFromPoint($hit), 2)
            if ($cover -eq $Form.Handle) { return $true }
            $null = Move-HostedOverlayAside $cover
        } 'Hosted shell obscured the isolated editor' 12
        Click-WindowPoint $Form.Handle $point
        $null = Wait-Until {
            $Editor.Focused -and [MyGoInput]::GetForegroundWindow() -eq $Form.Handle
        } 'Editor did not acquire foreground after click' 5
    } finally {
        $Form.TopMost = $false
    }
}

function Get-ResidentPanel($Resident, [string]$Title, [IntPtr]$KeepForeground = [IntPtr]::Zero) {
    return Wait-Until {
        $window = [MyGoInput]::WindowWithTitle($Title)
        if (!$window -or ![MyGoInput]::IsWindowVisible($window)) { return $null }
        [uint32]$ownerId = 0
        $null = [MyGoInput]::GetWindowThreadProcessId($window, [ref]$ownerId)
        $expected = if ($KeepForeground -eq [IntPtr]::Zero) { $window } else { $KeepForeground }
        if (!$Resident.HasExited -and $ownerId -eq $Resident.Id -and [MyGoInput]::GetForegroundWindow() -eq $expected) {
            return $window
        }
    } "Resident did not present $Title with the expected foreground" 12
}

function Focus-QuickPasteSearch([IntPtr]$Panel) {
    $root = [Windows.Automation.AutomationElement]::FromHandle($Panel)
    $search = Get-ControlPoint $root ([regex]::Unescape('Search\u2026')) ([Windows.Automation.ControlType]::Edit) -RequireEnabled
    Click-WindowPoint $Panel $search
    $null = Wait-Until { [MyGoInput]::GetForegroundWindow() -eq $Panel } 'Explicit search click did not acquire keyboard focus'
}

function Test-RegisteredCli($root, $cli) {
    # This script only runs in a disposable GitHub-hosted Windows session.
    $environment = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment')
    try {
        $before = $environment.GetValue('Path', $null, [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
        if ($null -ne $before) { $kind = $environment.GetValueKind('Path') }
        $scope = [Windows.Automation.TreeScope]::Descendants
        $add = [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty, 'Add to PATH')
        $configured = [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty, 'dzc (configured for this user)')
        $button = Wait-Until { $root.FindFirst($scope, $add) } 'Missing Add to PATH for the isolated launch environment'
        $button.GetCurrentPattern([Windows.Automation.InvokePattern]::Pattern).Invoke()
        $null = Wait-Until { $root.FindFirst($scope, $configured) -and !$root.FindFirst($scope, $add) } 'Installed CLI was still reported missing'
        $info = & $cli desktop-tools info | ConvertFrom-Json
        if (!$info.cli_registered_for_user) { throw 'Fresh sibling CLI did not read the persisted user registration' }
        Write-Output 'Verified renderer reports the persisted Windows CLI registration after refreshing in a fresh child'
    } finally {
        try {
            if ($null -ne $before) { $environment.SetValue('Path', $before, $kind) }
            else { $environment.DeleteValue('Path', $false) }
        } finally { $environment.Dispose() }
    }
}

function Test-ResidentPanel($Resident, [string]$Shortcut, [string]$Title, $Editor, $Form) {
    $Form.Activate()
    $null = $Editor.Focus()
    $null = Wait-Until { $Editor.Focused -and [MyGoInput]::GetForegroundWindow() -eq $Form.Handle } 'Independent editor did not regain foreground'
    [Windows.Forms.SendKeys]::SendWait($Shortcut)
    if ($Shortcut -eq $quickPasteKeys) {
        $panel = Get-ResidentPanel $Resident $Title $Form.Handle
        if (!$Editor.Focused) { throw 'Quick Paste took keyboard focus from the editor' }
        Focus-QuickPasteSearch $panel
    } else {
        $panel = Get-ResidentPanel $Resident $Title
    }
    [Windows.Forms.SendKeys]::SendWait('{ESC}')
    $null = Wait-Until { ![MyGoInput]::IsWindowVisible($panel) } "Resident did not dismiss $Title" 8
}

function Test-QuickPastePosition($Resident, $Editor, $Form) {
    $work = [Windows.Forms.Screen]::PrimaryScreen.WorkingArea
    foreach ($lower in @($false, $true)) {
        $Form.Activate()
        $null = $Editor.Focus()
        $null = Wait-Until { $Editor.Focused -and [MyGoInput]::GetForegroundWindow() -eq $Form.Handle } 'Pointer placement target did not gain focus'
        $x = if ($lower) { $work.Right - 40 } else { $work.Left + 40 }
        $y = if ($lower) { $work.Bottom - 40 } else { $work.Top + 40 }
        if (![MyGoInput]::SetCursorPos($x, $y)) { throw 'Cannot move the pointer for quick-paste placement' }
        [Windows.Forms.SendKeys]::SendWait($quickPasteKeys)
        $panel = Get-ResidentPanel $Resident ([regex]::Unescape('DezirClip \u5feb\u901f\u7c98\u8d34')) $Form.Handle
        $bounds = New-Object MyGoInput+Rect
        if (![MyGoInput]::GetWindowRect($panel, [ref]$bounds)) { throw 'Cannot read the native quick-paste position' }
        if ($bounds.left -lt $work.Left -or $bounds.top -lt $work.Top -or $bounds.right -gt $work.Right -or $bounds.bottom -gt $work.Bottom) {
            throw 'Quick paste extends outside the pointer monitor working area'
        }
        $edgeGap = if ($lower) { $work.Right - $bounds.right } else { $bounds.left - $work.Left }
        $pointerGap = if ($lower) { $y - $bounds.bottom } else { $bounds.top - $y }
        if ($edgeGap -lt 8 -or $edgeGap -gt 24 -or $pointerGap -lt 8 -or $pointerGap -gt 20) {
            throw "Quick paste did not follow the pointer: lower=$lower edge=$edgeGap gap=$pointerGap"
        }
        Focus-QuickPasteSearch $panel
        [Windows.Forms.SendKeys]::SendWait('{ESC}')
        $null = Wait-Until { ![MyGoInput]::IsWindowVisible($panel) } 'Positioned quick paste did not dismiss'
    }
    Write-Output 'Verified native quick paste follows each pointer position, flips above the bottom edge and stays in the working area'
}

function Test-QuickPasteInput($Resident, $Editor, $Form, [string]$Marker) {
    & $profileTool $fixtureDatabase set app.delete_after_paste true
    if ($LASTEXITCODE) { throw 'Cannot seed quick-paste history retention setting' }
    # Reusing the same row across mouse and keyboard pastes verifies that this
    # panel preserves history even when main-window paste is set to delete.

    foreach ($method in @('click', 'enter', 'click')) {
        $Editor.Text = ''
        $Form.Activate()
        $null = $Editor.Focus()
        $null = Wait-Until { $Editor.Focused -and [MyGoInput]::GetForegroundWindow() -eq $Form.Handle } 'Quick paste target did not gain focus'
        $losses = $Editor.FocusLosses
        [Windows.Forms.SendKeys]::SendWait($quickPasteKeys)
        $panel = Get-ResidentPanel $Resident ([regex]::Unescape('DezirClip \u5feb\u901f\u7c98\u8d34')) $Form.Handle
        $root = [Windows.Automation.AutomationElement]::FromHandle($panel)
        $point = Get-ControlPoint $root $Marker
        if (![MyGoInput]::SetCursorPos($point.X, $point.Y)) { throw 'Could not hover the native row' }
        Start-Sleep -Milliseconds 150
        if ($Editor.Text -ne '') { throw 'Hover submitted a paste' }
        $delivery = [Diagnostics.Stopwatch]::StartNew()
        if ($method -eq 'click') { Click-WindowPoint $panel $point }
        else {
            Focus-QuickPasteSearch $panel
            [Windows.Forms.SendKeys]::SendWait('{ENTER}')
        }
        $null = Wait-Until {
            $Editor.Text -ceq $Marker -and $Editor.Focused -and [MyGoInput]::GetForegroundWindow() -eq $Form.Handle -and ![MyGoInput]::IsWindowVisible($panel)
        } "Native quick-paste $method failed to deliver once and restore focus" 3
        if ($method -eq 'click' -and $Editor.FocusLosses -ne $losses) { throw 'Pointer paste interrupted external editing' }
        Write-Output "Native quick-paste $method delivered once in $($delivery.ElapsedMilliseconds) ms"
    }
    # Add more than one protocol page to this disposable profile. The last row
    # must become reachable by the wheel without a pagination button.
    foreach ($index in 64..0) {
        & $cli add ('MyGo scroll fixture {0:D3}' -f $index) | Out-Null
        if ($LASTEXITCODE) { throw 'Cannot seed native scroll pagination' }
    }
    $Editor.Text = ''
    $Form.Activate()
    $null = $Editor.Focus()
    $null = Wait-Until { $Editor.Focused -and [MyGoInput]::GetForegroundWindow() -eq $Form.Handle } 'Scroll paste target did not gain focus'
    [Windows.Forms.SendKeys]::SendWait($quickPasteKeys)
    $panel = Get-ResidentPanel $Resident ([regex]::Unescape('DezirClip \u5feb\u901f\u7c98\u8d34')) $Form.Handle
    $root = [Windows.Automation.AutomationElement]::FromHandle($panel)
    $null = Get-ControlPoint $root 'MyGo scroll fixture 000'
    $button = $root.FindFirst([Windows.Automation.TreeScope]::Descendants,
        [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty, 'Load more'))
    if ($button) { throw 'Quick paste still exposes a Load more button' }
    $bounds = [MyGoInput+Rect]::new()
    if (![MyGoInput]::GetWindowRect($panel, [ref]$bounds)) { throw 'Cannot locate the quick-paste viewport' }
    $null = [MyGoInput]::SetCursorPos(($bounds.left+$bounds.right)/2, ($bounds.top+$bounds.bottom)/2)
    $target = 'MyGo scroll fixture 055'
    # The first visible rectangle can be clipped and still moving while wheel
    # events drain. Resolve the row again on each poll and click only once.
    $condition = [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty, $target)
    $sample = @{ Point = $null; Matches = 0 }
    $point = Wait-Until {
        try {
            $item = $root.FindFirst([Windows.Automation.TreeScope]::Descendants, $condition)
            if ($item -and !$item.Current.IsOffscreen) {
                $center = Get-AccessibleCenter $root $item
                if (!$center) { $sample.Matches = 0; return $null }
                if ($sample.Matches -gt 0 -and $center.Equals($sample.Point)) { $sample.Matches++ }
                else { $sample.Point = $center; $sample.Matches = 1 }
                if ($sample.Matches -ge 3) { return $center }
                return $null
            }
        } catch [Windows.Automation.ElementNotAvailableException] {
            $sample.Matches = 0
            return $null
        }
        $sample.Matches = 0
        [MyGoInput]::mouse_event(0x800, 0, 0, ([uint32]::MaxValue - 119), [UIntPtr]::Zero)
        return $null
    } 'Wheel scrolling did not load and settle the second page' 15
    Click-WindowPoint $panel $point
    $null = Wait-Until { $Editor.Text -ceq $target -and $Editor.Focused -and ![MyGoInput]::IsWindowVisible($panel) } 'Appended row did not paste once into the original target' 3
    Write-Output 'Verified wheel-only pagination across 50 rows, no Load more button, and single-click paste of an appended row'
}

function Get-SavedMainHotkeys {
    $value = & $profileTool $fixtureDatabase setting app.hotkey
    if ($LASTEXITCODE) { throw 'Cannot read saved main shortcut list' }
    return ($value | ConvertFrom-Json)
}

function Test-IdleShortcut([IntPtr]$Window, $Resident, $Editor, $Form) {
    $endpoint = & $cli service desktop-endpoint | ConvertFrom-Json
    if ($LASTEXITCODE -or !$endpoint.pid) { throw 'Cannot identify the isolated idle Service' }
    $target = Get-Process -Id $endpoint.pid
    try {
        if ($target.Path -ne (Join-Path (Split-Path $exe) 'dzc-service.exe')) { throw 'Unexpected idle Service path' }
        # Pass both the 10s idle collection and 30s pipe expiry. Pump only
        # the editor, without querying the Service or activating the tray.
        $quiet = [Diagnostics.Stopwatch]::StartNew()
        $quietSeconds = if ($env:DZC_CI_MODE -eq 'full') { 67 } else { 32 }
        $null = Wait-Until { $quiet.Elapsed.TotalSeconds -ge $quietSeconds } 'Idle wait did not complete' ($quietSeconds + 10)
        # On the hosted ARM64 image a WSL console can take foreground
        # during the quiet period. Restore only the verified test editor
        # before sending any input. Never repair focus after a wake.
        $foreground = [MyGoInput]::GetForegroundWindow()
        if ($foreground -ne $Form.Handle -and (Move-HostedOverlayAside $foreground)) {
            if ([MyGoInput]::IsWindowVisible($Window)) { throw 'Unexpected wake during idle wait' }
            Write-Host 'Restoring editor before first idle chord after hosted foreground change'
            Enter-FixtureEditor $Form $Editor
        }
        foreach ($trim in @($false, $true)) {
            if ($target.HasExited -or [MyGoInput]::IsWindowVisible($Window)) { throw 'Lost isolated background state' }
            if ($trim) {
                $target.Refresh()
                $before = $target.WorkingSet64
                if (![MyGoInput]::EmptyWorkingSet($target.Handle)) { throw 'Could not trim isolated Service working set' }
                $target.Refresh()
                Write-Host "Isolated Service working set: $before -> $($target.WorkingSet64) bytes"
            }
            if ([MyGoInput]::MainTestShortcutAvailable()) { throw 'Idle resident lost the registered shortcut' }
            # Exercise the original binding and the one added at runtime,
            # both before any tray interaction. Alternate which wakes first.
            $keys = if ($trim) { @('F9', 'F8') } else { @('F8', 'F9') }
            foreach ($key in $keys) {
                if (!$Editor.Focused -or [MyGoInput]::GetForegroundWindow() -ne $Form.Handle) {
                    throw "Editor lost foreground before idle shortcut (key=$key trim=$trim)"
                }
                [Windows.Forms.SendKeys]::SendWait("^+{$key}")
                $null = Wait-Until { [MyGoInput]::IsWindowVisible($Window) } "One main hotkey did not restore the window (key=$key trim=$trim)" 15
                $settle = [Diagnostics.Stopwatch]::StartNew()
                $null = Wait-Until {
                    if (![MyGoInput]::IsWindowVisible($Window) -or !$Editor.Focused -or [MyGoInput]::GetForegroundWindow() -ne $Form.Handle) {
                        throw "Passive wake lost the window or editor focus (key=$key trim=$trim)"
                    }
                    $settle.ElapsedMilliseconds -ge 250
                } 'Idle shortcut did not settle' 3
                if ($target.HasExited) { throw 'Wake replaced the Service' }
                Write-Host "One hotkey restored the same window and kept the editor focused (key=$key idle=$quietSeconds trim=$trim)"
                [Windows.Forms.SendKeys]::SendWait("^+{$key}")
                $null = Wait-Until { ![MyGoInput]::IsWindowVisible($Window) } "Idle shortcut $key did not hide the window again"
            }
        }
        if (![MyGoInput]::ClickResidentTray($Resident.Id)) { throw 'Cannot invoke the tray after idle wake' }
        $null = Wait-Until { [MyGoInput]::IsWindowVisible($Window) } 'Tray did not show the original renderer'
        if (![MyGoInput]::ClickResidentTray($Resident.Id)) { throw 'Cannot dismiss through the tray after idle wake' }
        $null = Wait-Until { ![MyGoInput]::IsWindowVisible($Window) } 'Tray did not hide the original renderer'
        $Form.Activate()
        $null = $Editor.Focus()
        $null = Wait-Until { $Editor.Focused -and [MyGoInput]::GetForegroundWindow() -eq $Form.Handle } 'External editor did not regain focus'
    } finally {
        $target.Dispose()
    }
}

function Test-MainHotkeys($Main, $Root, $Resident, [string]$Executable, $Editor, $Form) {
    $original = Get-SavedMainHotkeys
    if (![MyGoInput]::MainTestShortcutAvailable()) { throw 'Test shortcut was occupied before editing' }
    Click-Control $Main (Get-ControlPoint $Root 'Clipboard')
    $nameProperty = [Windows.Automation.AutomationElement]::NameProperty
    $names = [Windows.Automation.OrCondition]::new(
        [Windows.Automation.PropertyCondition]::new($nameProperty, '+ Global Hotkey'),
        [Windows.Automation.PropertyCondition]::new($nameProperty, 'Global Hotkey'))
    $type = [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::ControlTypeProperty, [Windows.Automation.ControlType]::Button)
    $condition = [Windows.Automation.AndCondition]::new($type, $names)
    $manualEntryCondition = [Windows.Automation.AndCondition]::new($type,
        [Windows.Automation.PropertyCondition]::new($nameProperty, 'Enter shortcut manually'))
    $recorder = Wait-Until { $Root.FindFirst([Windows.Automation.TreeScope]::Descendants, $condition) } 'Main shortcut recorder unavailable'
    $label = $recorder.Current.Name
    Click-Control $Main (Get-ControlPoint $Root $label ([Windows.Automation.ControlType]::Button) -RequireEnabled)
    $null = Wait-Until {
        $button = $Root.FindFirst([Windows.Automation.TreeScope]::Descendants, $condition)
        if (!$button) { return $false }
        if ($label -eq '+ Global Hotkey') {
            $manual = $Root.FindFirst([Windows.Automation.TreeScope]::Descendants, $manualEntryCondition)
            return [MyGoInput]::GetForegroundWindow() -eq $Main.MainWindowHandle -and
                $manual -and $manual.Current.IsEnabled
        }
        if (!$button.Current.HasKeyboardFocus) { return $false }
        $pattern = $null
        $button.TryGetCurrentPattern([Windows.Automation.TogglePattern]::Pattern, [ref]$pattern) -and
            $pattern.Current.ToggleState -eq [Windows.Automation.ToggleState]::On
    } 'Main shortcut editor did not enter recording mode'
    [Windows.Forms.SendKeys]::SendWait('^+{F9}')
    $null = Get-ControlPoint $Root 'Delete Ctrl+Shift+F9'
    $expected = if ($original) { $original + "`nCtrl+Shift+F9" } else { 'Ctrl+Shift+F9' }
    if ((Get-SavedMainHotkeys) -cne $expected) { throw 'Main shortcut was shown without persisting the complete list' }
    if ([MyGoInput]::MainTestShortcutAvailable()) { throw 'Saved main shortcut has no native registration' }
    $Form.Activate()
    $null = $Editor.Focus()
    $null = Wait-Until { $Editor.Focused -and [MyGoInput]::GetForegroundWindow() -eq $Form.Handle } 'Editor did not regain foreground before shortcut activation'
    $handle = $Main.MainWindowHandle
    if ([MyGoInput]::IsWindowVisible($handle)) {
        [Windows.Forms.SendKeys]::SendWait('^+{F9}')
        $null = Wait-Until { ![MyGoInput]::IsWindowVisible($handle) } 'Main shortcut did not dismiss the visible passive window'
    }
    [Windows.Forms.SendKeys]::SendWait('^+{F9}')
    $null = Wait-Until { [MyGoInput]::IsWindowVisible($Main.MainWindowHandle) -and $Editor.Focused -and
        [MyGoInput]::GetForegroundWindow() -eq $Form.Handle } 'New main shortcut did not show the passive library'
    [Windows.Forms.SendKeys]::SendWait('^+{F9}')
    $handle = $Main.MainWindowHandle
    $null = Wait-Until { ![MyGoInput]::IsWindowVisible($handle) } 'New main shortcut did not hide the foreground renderer'
    if ($Main.HasExited) { throw 'Main shortcut destroyed the foreground renderer' }
    if ($Lifecycle) { Test-IdleShortcut $handle $Resident $Editor $Form }
    [Windows.Forms.SendKeys]::SendWait('^+{F9}')
    $reopened = Wait-Until {
        if ($Resident.HasExited) { throw 'Main shortcut closed the resident' }
        Get-Process -Name dzc-desktop -ErrorAction SilentlyContinue | Where-Object {
            $_.Id -ne $Resident.Id -and $_.Path -eq $Executable -and $_.MainWindowTitle -eq 'DezirClip'
        } | Select-Object -First 1
    } 'Saved shortcut did not reveal the main renderer'
    if ($reopened.Id -ne $Main.Id) { throw 'Shortcut wake replaced the hidden renderer' }
    $newRoot = [Windows.Automation.AutomationElement]::FromHandle($reopened.MainWindowHandle)
    Click-Control $reopened (Get-ControlPoint $newRoot 'Clipboard')
    $removeCondition = [Windows.Automation.AndCondition]::new($type,
        [Windows.Automation.PropertyCondition]::new($nameProperty, 'Delete Ctrl+Shift+F9'))
    $remove = Wait-Until {
        $button = $newRoot.FindFirst([Windows.Automation.TreeScope]::Descendants, $removeCondition)
        if ($button -and $button.Current.IsEnabled) { return $button }
    } 'Saved shortcut did not expose an enabled removal action'
    $remove.GetCurrentPattern([Windows.Automation.InvokePattern]::Pattern).Invoke()
    $null = Wait-Until {
        if ((Get-SavedMainHotkeys) -cne $original -or ![MyGoInput]::MainTestShortcutAvailable()) { return }
        $reopened.Refresh()
        $window = $reopened.MainWindowHandle
        if ($window -eq [IntPtr]::Zero) { return }
        try {
            # Removing a shortcut can replace the accessibility tree before the next observation.
            $currentRoot = [Windows.Automation.AutomationElement]::FromHandle($window)
            $editorButton = $currentRoot.FindFirst([Windows.Automation.TreeScope]::Descendants, $condition)
            if (!$editorButton -or !$editorButton.Current.IsEnabled) { return }
            !$currentRoot.FindFirst([Windows.Automation.TreeScope]::Descendants, $removeCondition)
        } catch [Windows.Automation.ElementNotAvailableException] {}
    } 'Removing the new shortcut did not restore the original bindings and release OS registration'
    Write-Host 'Verified shortcut editing, persistence, native registration, same-process hide/wake and removal'
    return $reopened
}

function Test-WinVTakeover($Main, $Form, $Editor) {
    $original = Get-SavedMainHotkeys
    $title = [Windows.Automation.PropertyCondition]::new(
        [Windows.Automation.AutomationElement]::NameProperty, 'Restart Explorer Required')
    function Answer-Restart([string]$Answer) {
        $dialog = Wait-Until {
            try {
                $ui = [Windows.Automation.AutomationElement]::FromHandle($Main.MainWindowHandle)
                $ui.FindFirst([Windows.Automation.TreeScope]::Descendants, $title)
            } catch [Windows.Automation.ElementNotAvailableException] {}
        } 'Win+V did not reach the Explorer confirmation'
        $point = Get-ControlPoint $dialog $Answer ([Windows.Automation.ControlType]::Button) -RequireEnabled
        Click-Control $Main $point
    }
    function Wait-WinVToggle([Windows.Automation.ToggleState]$Expected, [string]$Failure) {
        # Removing the last binding changes the scroll range. Resolve the
        # toggle in the post-layout tree before querying or invoking it.
        $observed = @{ State = '' }
        return Wait-Until {
            # The modal can retire the current UIA tree during this lookup.
            # Reacquire the tree in the next poll if that frame was replaced.
            try {
                $ui = [Windows.Automation.AutomationElement]::FromHandle($Main.MainWindowHandle)
                if ($ui.FindFirst([Windows.Automation.TreeScope]::Descendants, $title)) { return }
                $box = Get-SettingsCheckbox $ui 'Use Win+V Shortcut'
                if (!$box) { return }
                $toggle = $null
                if (!$box.TryGetCurrentPattern([Windows.Automation.TogglePattern]::Pattern, [ref]$toggle)) { return }
                $state = $toggle.Current.ToggleState
                $info = $box.Current
                $summary = "enabled=$($info.IsEnabled) offscreen=$($info.IsOffscreen) state=$state"
                if ($summary -ne $observed.State) {
                    Write-Host "Win+V switch: $summary (expected $Expected)"
                    $observed.State = $summary
                }
                if ($info.IsOffscreen) {
                    $scroll = $null
                    if ($box.TryGetCurrentPattern([Windows.Automation.ScrollItemPattern]::Pattern, [ref]$scroll)) {
                        $scroll.ScrollIntoView()
                        return
                    }
                }
                if ($info.IsEnabled -and $state -eq $Expected) { return $toggle }
            } catch [Windows.Automation.ElementNotAvailableException] {}
        } $Failure
    }

    $off = [Windows.Automation.ToggleState]::Off
    $on = [Windows.Automation.ToggleState]::On
    $toggle = Wait-WinVToggle $off 'Win+V fixture must start with an enabled switch in the off state'
    $toggle.Toggle()
    Answer-Restart 'Cancel'
    $toggle = Wait-WinVToggle $off 'Cancelled Win+V takeover did not restore the switch'
    if ((Get-SavedMainHotkeys) -cne $original) { throw 'Cancelled Win+V takeover changed shortcuts' }
    Write-Output 'Verified cancelled Win+V takeover restored settings'
    $toggle.Toggle()
    Answer-Restart 'Confirm'
    $null = Wait-Until { (Get-SavedMainHotkeys) -match '(?im)^(Win|Super)\+V$' } 'Win+V was not saved after Explorer released it'
    $null = Wait-WinVToggle $on 'Win+V takeover did not finish'
    Write-Output 'Verified confirmed Win+V takeover registered successfully'
    $window = $Main.MainWindowHandle
    $null = Wait-Until {
        $taskbar = [MyGoInput]::Taskbar()
        $taskbar -ne [IntPtr]::Zero -and [MyGoInput]::IsWindowVisible($taskbar)
    } 'Explorer did not recreate its taskbar'
    if ($env:RUNNER_ARCH -eq 'ARM64' -and [MyGoInput]::GetForegroundWindow() -ne $window) {
        Enter-FixtureEditor $Form $Editor
    }
    $null = [MyGoInput]::SetForegroundWindow($window)
    $steady = [Diagnostics.Stopwatch]::StartNew()
    $null = Wait-Until {
        $foreground = [MyGoInput]::GetForegroundWindow()
        if ($foreground -ne $window -or ![MyGoInput]::WinVReleased()) {
            $steady.Restart()
            if ($foreground -ne $window -and (Move-HostedOverlayAside $foreground)) {
                Enter-FixtureEditor $Form $Editor
                $null = [MyGoInput]::SetForegroundWindow($window)
            }
            return
        }
        return $steady.ElapsedMilliseconds -ge 500
    } 'Win+V fixture lost foreground or keys were not released'
    if ([MyGoInput]::WinVAvailable()) { throw 'Windows has no Win+V registration after takeover' }
    [MyGoInput]::WinV()
    $null = Wait-Until { ![MyGoInput]::IsWindowVisible($window) } 'Win+V did not hide the window'
    if ($Main.HasExited) { throw 'Win+V destroyed the main window' }
    Enter-FixtureEditor $Form $Editor
    $null = Wait-Until { [MyGoInput]::WinVReleased() } 'Win+V did not release before the second chord'
    [MyGoInput]::WinV()
    $null = Wait-Until { [MyGoInput]::IsWindowVisible($window) } 'Win+V did not restore the same window'
    # A bare Windows-key release opens Start after the activation has
    # already been delivered. Check the actual paste target after settling.
    Start-Sleep -Milliseconds 450
    [Windows.Forms.Application]::DoEvents()
    if (![MyGoInput]::IsWindowVisible($window) -or !$Editor.Focused -or [MyGoInput]::GetForegroundWindow() -ne $Form.Handle) {
        throw 'Win+V toggled twice or lost the paste target to another window'
    }
    Write-Output 'Verified physical Win+V hides and restores the same native window'
    Write-Output 'Verified a single Win+V activation preserves the foreground editor'
    $toggle = Wait-WinVToggle $on 'Resumed Win+V setting is not enabled'
    $toggle.Toggle()
    Answer-Restart 'Confirm'
    $null = Wait-Until { (Get-SavedMainHotkeys) -ceq $original } 'Disabling Win+V did not restore shortcuts'
    $null = Wait-WinVToggle $off 'Win+V system restoration did not finish'
    Write-Output 'Verified cancelled and successful Win+V takeover, physical toggle, and system restoration'
}

function Open-HoverPreview($root, $main, [string]$marker) {
    $beforePreview = [MyGoInput]::GetForegroundWindow()
    if ($beforePreview -ne $form.Handle -and $beforePreview -ne $main.MainWindowHandle) { throw 'Unexpected foreground before preview' }
    $point = Get-ControlPoint $root $marker
    if (![MyGoInput]::SetCursorPos($point.X, $point.Y)) { throw 'Could not hover the preview fixture' }
    $preview = Wait-Until {
        $handle = [MyGoInput]::WindowWithTitle([regex]::Unescape('DezirClip \u60ac\u6d6e\u9884\u89c8'))
        if ($handle -and [MyGoInput]::IsWindowVisible($handle)) { return $handle }
    } 'Native hover preview did not open'
    if ([MyGoInput]::GetForegroundWindow() -ne $beforePreview) { throw 'Preview took keyboard focus' }
    return $preview
}

function Test-PreviewPixels([IntPtr]$preview, [switch]$HalfOpacity) {
    $bounds = New-Object MyGoInput+Rect
    if (![MyGoInput]::GetWindowRect($preview, [ref]$bounds)) { throw 'Cannot locate native preview' }
    $width = $bounds.right-$bounds.left
    $height = $bounds.bottom-$bounds.top
    $captureFrame = {
        $image = [Drawing.Bitmap]::new($width,$height)
        $graphics = [Drawing.Graphics]::FromImage($image)
        try { $graphics.CopyFromScreen($bounds.left,$bounds.top,0,0,$image.Size) } finally { $graphics.Dispose() }
        return $image
    }
    $firstPixel = $null
    $firstColor = $null
    foreach ($white in @($false,$true)) {
        $backdrop = [MyGoInput]::PreviewBackdrop($preview,$bounds,$white)
        try {
            # The stock rectangles use system theme colors. Render the backdrop alone to measure its actual fill.
            $reference = [Drawing.Bitmap]::new($width,$height)
            try {
                $graphics = [Drawing.Graphics]::FromImage($reference)
                try {
                    $dc = $graphics.GetHdc()
                    try {
                        if (![MyGoInput]::PrintWindow($backdrop,$dc,1)) { throw 'Cannot render the preview reference backdrop' }
                    } finally { $graphics.ReleaseHdc($dc) }
                } finally { $graphics.Dispose() }
                $color = $reference.GetPixel([int]($width/2),$height-22)
                $expected = [Drawing.Color]::FromArgb(255,$color.R,$color.G,$color.B).ToArgb()
            } finally { $reference.Dispose() }
            if ($white -and [Math]::Abs([int]$color.R - [int]$firstColor.R) -lt 64) { throw 'Preview reference backdrops lack contrast' }
            if (!$white) { $firstColor = $color }
            $sampleX = [int]($width/2)
            $sampleY = $height-22
            $last = @{}
            try {
                $null = Wait-Until {
                    [Windows.Forms.Application]::DoEvents()
                    $image = & $captureFrame
                    try {
                        $last.pixel = $image.GetPixel($sampleX,$sampleY).ToArgb()
                        if ($HalfOpacity) {
                            if (!$white -and $last.pixel -eq $expected) { return $false }
                            if ($white) {
                                $contrast = [Math]::Abs($image.GetPixel($sampleX,$sampleY).R - $firstPixel.R)
                                $referenceContrast = [Math]::Abs($color.R - $firstColor.R)
                                if ($contrast -le 3 -or $contrast -ge $referenceContrast - 5) { return $false }
                            }
                        } elseif ($last.pixel -ne $expected) { return $false }
                        $ink = 0
                        for ($y=8; $y -lt $height/2; $y+=2) {
                            for ($x=8; $x -lt $width-8; $x+=2) {
                                if ($image.GetPixel($x,$y).ToArgb() -ne $last.pixel) { $ink++ }
                            }
                        }
                        return ($white -or $ink -ge 8) -and [MyGoInput]::IsWindowVisible($preview)
                    } finally { $image.Dispose() }
                } 'Native preview must show both the controlled backdrop and visible content' 4
            } finally {
                Write-Output ("Preview bottom pixel={0:X8}, backdrop={1:X8}" -f $last.pixel,$expected)
            }
            if (!$white) { $firstPixel = [Drawing.Color]::FromArgb($last.pixel) }
        } finally { $null = [MyGoInput]::DestroyWindow($backdrop) }
    }
}

function Test-TransparentPreview($root, $main, [string]$marker) {
    $preview = Open-HoverPreview $root $main $marker
    Test-PreviewPixels $preview
    $away = Get-ControlPoint $root 'Settings'
    if (![MyGoInput]::SetCursorPos($away.X,$away.Y)) { throw 'Could not leave the selected row' }
    $null = Wait-Until { ![MyGoInput]::IsWindowVisible($preview) } 'Preview remained after leaving the row'

}

function Test-UnfocusedPreviewAndTitleBar($root, $main, [string]$marker, $Editor, $Form) {
    $title = Get-ControlPoint $root 'DezirClip' ([Windows.Automation.ControlType]::Text)
    $before = New-Object MyGoInput+Rect
    $null = [MyGoInput]::GetWindowRect($main.MainWindowHandle, [ref]$before)
    Click-Control $main $title
    Click-Control $main $title
    Start-Sleep -Milliseconds 250
    [Windows.Forms.Application]::DoEvents()
    $after = New-Object MyGoInput+Rect
    $null = [MyGoInput]::GetWindowRect($main.MainWindowHandle, [ref]$after)
    if ([MyGoInput]::IsZoomed($main.MainWindowHandle) -or ($after.right-$after.left) -ne ($before.right-$before.left) -or ($after.bottom-$after.top) -ne ($before.bottom-$before.top)) {
        throw 'Double-clicking the title bar maximized or resized the main window'
    }
    Click-Control $main (Get-ControlPoint $root 'Keep on top' ([Windows.Automation.ControlType]::Button))
    $null = Wait-Until { ([MyGoInput]::GetWindowLongPtr($main.MainWindowHandle, -20).ToInt64() -band 8) -ne 0 } 'Main window pin did not apply'
    $point = Get-ControlPoint $root $marker
    $Form.Activate()
    $null = $Editor.Focus()
    $null = Wait-Until { [MyGoInput]::GetForegroundWindow() -eq $Form.Handle } 'Independent editor did not receive focus'
    if (![MyGoInput]::SetCursorPos($point.X, $point.Y)) { throw 'Cannot hover the unfocused main window' }
    $preview = Wait-Until {
        $handle = [MyGoInput]::WindowWithTitle([regex]::Unescape('DezirClip \u60ac\u6d6e\u9884\u89c8'))
        if ($handle -and [MyGoInput]::IsWindowVisible($handle)) { return $handle }
    } 'Visible unfocused main window did not show its hover preview'
    if ([MyGoInput]::GetForegroundWindow() -ne $Form.Handle) { throw 'Unfocused preview stole the editor focus' }
    $away = Get-ControlPoint $root 'Settings'
    $null = [MyGoInput]::SetCursorPos($away.X, $away.Y)
    $null = Wait-Until { ![MyGoInput]::IsWindowVisible($preview) } 'Unfocused preview remained after leaving the row'
    $null = [MyGoInput]::SetForegroundWindow($main.MainWindowHandle)
    $null = Wait-Until { [MyGoInput]::GetForegroundWindow() -eq $main.MainWindowHandle } 'Main window could not regain focus'
    Click-Control $main (Get-ControlPoint $root 'Keep on top' ([Windows.Automation.ControlType]::Button))
    $null = Wait-Until { ([MyGoInput]::GetWindowLongPtr($main.MainWindowHandle, -20).ToInt64() -band 8) -eq 0 } 'Main window did not unpin'
    Write-Output 'Verified title-bar double click stays normal and unfocused hover preview preserves editor focus'
}

function Test-PinnedPreview($root, $main, $resident, [string]$marker) {
    $hover = Open-HoverPreview $root $main $marker
    $toolbar = [Windows.Automation.AutomationElement]::FromHandle($hover)
    Click-WindowPoint $hover (Get-ControlPoint $toolbar 'Pin this preview')
    $pin = Wait-Until {
        $handle = [MyGoInput]::WindowWithTitle([regex]::Unescape('DezirClip \u56fa\u5b9a\u9884\u89c8'))
        if ($handle -and [MyGoInput]::IsWindowVisible($handle)) { return $handle }
    } 'Native pinned preview did not open'
    [uint32]$ownerId = 0
    $null = [MyGoInput]::GetWindowThreadProcessId($pin,[ref]$ownerId)
    if ($ownerId -ne $resident.Id) { throw 'Pinned preview did not belong to the native resident' }
    if (!$main.HasExited -and !$main.CloseMainWindow()) { throw 'Could not close the main renderer' }
    $null = Wait-Until { $main.HasExited } 'Main renderer process did not exit'
    Test-PreviewPixels $pin
    $controls = [Windows.Automation.AutomationElement]::FromHandle($pin)
    Click-WindowPoint $pin (Get-ControlPoint $controls 'Background opacity')
    $null = Wait-Until {
        $value = & $profileTool $fixtureDatabase setting app.preview_opacity | ConvertFrom-Json
        $LASTEXITCODE -eq 0 -and [int]$value -ge 45 -and [int]$value -le 55
    } 'Native slider did not persist its midpoint after the renderer exited'
    Test-PreviewPixels $pin -HalfOpacity
    Write-Output 'Verified resident pin updates its on-screen background after the renderer process exits'
}

function Test-ExternalEdit($root, $main, [string]$marker) {
    $point = Get-ControlPoint $root $marker
    if (![MyGoInput]::SetCursorPos($point.X, $point.Y)) { throw 'Could not hover the saved text' }
    $walker = [Windows.Automation.TreeWalker]::ControlViewWalker
    $name = [Windows.Automation.AutomationElement]::NameProperty
    $scope = [Windows.Automation.TreeScope]::Descendants
    $openPoint = Wait-Until {
        $row = $root.FindFirst($scope, [Windows.Automation.PropertyCondition]::new($name, $marker))
        while ($row -and $row.Current.ControlType -ne [Windows.Automation.ControlType]::Document) {
            $open = $row.FindFirst($scope, [Windows.Automation.PropertyCondition]::new($name, 'Open'))
            if ($open) { return Get-AccessibleCenter $root $open }
            $row = $walker.GetParent($row)
        }
    } 'Selected history row had no Open action'
    Click-Control $main $openPoint
    $null = Get-ControlPoint $root ($marker + ' externally edited')
    & $profileTool $fixtureDatabase used-once ($marker + ' externally edited')
    if ($LASTEXITCODE) { throw 'The edited Windows row did not record exactly one external open' }
    Write-Output 'Verified a renderer Open click launched the selected editor and the Service refreshed the same history row'
}

function Assert-CustomBackgroundPresent($window) {
    $observed = @{ hits = 0 }
    try {
        $null = Wait-Until {
            $window.Refresh()
            if ($window.HasExited) { throw 'The main process exited before painting the custom background' }
            $frame = [MyGoInput+Rect]::new()
            $handle = $window.MainWindowHandle
            if (![MyGoInput]::IsWindowVisible($handle) -or ![MyGoInput]::GetWindowRect($handle, [ref]$frame)) { return $false }
            $bitmap = [Drawing.Bitmap]::new($frame.right-$frame.left, $frame.bottom-$frame.top)
            $graphics = [Drawing.Graphics]::FromImage($bitmap)
            try {
                $graphics.CopyFromScreen($frame.left, $frame.top, 0, 0, $bitmap.Size)
                $observed.hits = 0
                for ($y = 24; $y -lt $bitmap.Height-24; $y += 24) {
                    for ($x = 24; $x -lt $bitmap.Width-24; $x += 24) {
                        $pixel = $bitmap.GetPixel($x, $y)
                        if ([Math]::Min([int]$pixel.R-$pixel.G, [int]$pixel.B-$pixel.G) -gt 60) { $observed.hits++ }
                    }
                }
                return $observed.hits -ge 20
            } finally {
                $graphics.Dispose()
                $bitmap.Dispose()
            }
        } 'The visible main window did not paint its custom background' 5
    } finally { Write-Host "Custom background colored samples: $($observed.hits)" }
}

function Test-ScreenshotShortcutPreservesMain($Main, $Resident, [string]$Cli, [string]$Row) {
    $original = & $Cli service status --json | ConvertFrom-Json
    if ($LASTEXITCODE) { throw 'Could not identify Service before screenshot shortcut' }
    $null = [MyGoInput]::SetForegroundWindow($Main.MainWindowHandle)
    $null = Wait-Until { [MyGoInput]::GetForegroundWindow() -eq $Main.MainWindowHandle } 'Main did not receive screenshot shortcut focus'
    [Windows.Forms.SendKeys]::SendWait('^+a')
    $selectorTitle = [regex]::Unescape('DezirClip \u622a\u56fe')
    $selector = Get-ResidentPanel $Resident $selectorTitle
    # Exceed the Host idle pipe interval while the full-screen native selector occludes renderer.
    $until = [DateTime]::UtcNow.AddSeconds(35)
    while ([DateTime]::UtcNow -lt $until) {
        [Windows.Forms.Application]::DoEvents()
        if ($Main.HasExited -or $Resident.HasExited) { throw 'Screenshot selection exited the existing main or resident' }
        if (![MyGoInput]::IsWindowVisible($selector)) { throw 'Screenshot selector closed during the idle wait' }
        $foreground = [MyGoInput]::GetForegroundWindow()
        if ($foreground -ne $selector) {
            $null = Move-HostedOverlayAside $foreground
        }
        Start-Sleep -Milliseconds 100
    }
    # The long wait crosses the hosted shell's welcome timeout. Never
    # deliver Escape to an unrelated window, or accept a replaced selector.
    $foreground = [MyGoInput]::GetForegroundWindow()
    if ($env:RUNNER_ARCH -eq 'ARM64' -and $foreground -ne $selector) {
        [uint32]$focusOwner = 0
        $null = [MyGoInput]::GetWindowThreadProcessId($foreground, [ref]$focusOwner)
        $focusName = if ($focusOwner) { (Get-Process -Id $focusOwner -ErrorAction SilentlyContinue).ProcessName }
        Write-Host "Selector focus moved to $focusName ($focusOwner), class=$([MyGoInput]::WindowClass($foreground))"
        if ($focusOwner -eq $Main.Id -or $focusOwner -eq $Resident.Id) {
            throw 'Another desktop surface took focus from the screenshot selector'
        }
        # Re-enter the original selector after external interference. A
        # click without a drag selects zero pixels and cannot submit a crop.
        $rect = [MyGoInput+Rect]::new()
        [uint32]$panelOwner = 0
        $null = [MyGoInput]::GetWindowThreadProcessId($selector, [ref]$panelOwner)
        if ($panelOwner -ne $Resident.Id -or [MyGoInput]::WindowWithTitle($selectorTitle) -ne $selector -or
            ![MyGoInput]::GetWindowRect($selector, [ref]$rect)) { throw 'Original screenshot selector is missing' }
        Click-WindowPoint $selector ([Drawing.Point]::new(($rect.left+$rect.right)/2, ($rect.top+$rect.bottom)/2))
    }
    if ((Get-ResidentPanel $Resident $selectorTitle) -ne $selector) {
        throw 'Screenshot selection replaced the original selector'
    }
    [Windows.Forms.SendKeys]::SendWait('{ESC}')
    $null = Wait-Until { ![MyGoInput]::IsWindowVisible($selector) } 'Screenshot cancel left the selector visible'
    $null = [MyGoInput]::SetForegroundWindow($Main.MainWindowHandle)
    $tree = [Windows.Automation.AutomationElement]::FromHandle($Main.MainWindowHandle)
    $null = Get-ControlPoint $tree $Row
    [Windows.Forms.SendKeys]::SendWait('^+f')
    $null = Wait-Until { [Windows.Forms.Clipboard]::ContainsImage() } 'Full screenshot shortcut did not copy an image'
    $null = Get-ControlPoint $tree $Row
    $after = & $Cli service status --json | ConvertFrom-Json
    if ($LASTEXITCODE -or $after.state.service_instance_id -cne $original.state.service_instance_id -or $Main.HasExited -or $Resident.HasExited) {
        throw 'Screenshot shortcut replaced the main, resident or Service'
    }
    Write-Output 'Verified region shortcut held past idle timeout and full screenshot preserve the main, history and Service'
}

function Test-OcrAfterReopen($Main, $Resident, [string]$Executable, $Form, $Editor) {
    Add-Type -AssemblyName WindowsBase
    $Form.Activate()
    $null = $Editor.Focus()
    $null = Wait-Until {
        $Editor.Focused -and [MyGoInput]::GetForegroundWindow() -eq $Form.Handle
    } 'OCR fixture editor did not regain focus'
    $fixture = Join-Path $PSScriptRoot '../../frontends/dzc-surface/cmd/dzc-desktop/testdata/ocr-clipboard.png'
    $image = [Drawing.Image]::FromFile((Resolve-Path -LiteralPath $fixture).Path)
    try { [Windows.Forms.Clipboard]::SetImage($image) } finally { $image.Dispose() }
    $null = Wait-Until {
        $recognized = & $profileTool $fixtureDatabase ocr | ConvertFrom-Json
        if ($LASTEXITCODE) { throw 'Could not read the synthetic OCR fixture history' }
        $recognized -eq $true
    } 'The single OCR fixture image was not captured and recognized' 40
    foreach ($reopen in @($false, $true)) {
        if ($reopen) {
            if (!$Main.CloseMainWindow()) { throw 'Could not close the OCR renderer' }
            $null = Wait-Until { $Main.HasExited } 'OCR renderer did not exit'
        }
        if (!$reopen -and [MyGoInput]::IsWindowVisible($Main.MainWindowHandle)) {
            if (![MyGoInput]::ClickResidentTray($Resident.Id)) { throw 'Cannot hide OCR window through tray' }
            $null = Wait-Until { $Main.Refresh(); $Main.MainWindowHandle -eq [IntPtr]::Zero } 'OCR tray did not hide the visible background window'
        }
        if (![MyGoInput]::OpenResidentTrayMenu($Resident.Id)) { throw 'Could not open the OCR resident tray menu' }
        $null = Wait-Until { [MyGoInput]::ResidentTrayMenuVisible($Resident.Id) } 'OCR resident tray menu did not appear'
        $showRect = [MyGoInput+Rect]::new()
        $popup = [MyGoInput]::ResidentTrayItem($Resident.Id, 0, [ref]$showRect)
        if ($popup -eq [IntPtr]::Zero) { throw 'Could not locate the resident Show action' }
        Click-WindowPoint $popup ([Drawing.Point]::new(($showRect.left + $showRect.right)/2, ($showRect.top + $showRect.bottom)/2))
        if ($reopen) {
            $Main = Wait-Until {
                if ($Resident.HasExited) { throw 'Resident exited during OCR recovery' }
                Get-Process -Name dzc-desktop -ErrorAction SilentlyContinue | Where-Object {
                    $_.Id -ne $Resident.Id -and $_.Path -eq $Executable -and $_.MainWindowTitle -eq 'DezirClip'
                } | Select-Object -First 1
            } 'Main window did not reopen after automatic OCR'
        }
        $null = Wait-Until {
            $Main.Refresh()
            [MyGoInput]::IsWindowVisible($Main.MainWindowHandle)
        } 'Tray did not show the OCR window'
        $tree = [Windows.Automation.AutomationElement]::FromHandle($Main.MainWindowHandle)
        Focus-MainSearch $Main $tree
        $window = Wait-Until {
            $Main.Refresh()
            $handle = $Main.MainWindowHandle
            if ($handle -eq [IntPtr]::Zero -or ![MyGoInput]::IsWindowVisible($handle) -or
                [MyGoInput]::GetForegroundWindow() -ne $handle) { return }
            [uint32]$ownerId = 0
            $null = [MyGoInput]::GetWindowThreadProcessId($handle, [ref]$ownerId)
            if ($ownerId -eq $Main.Id) { return $handle }
        } 'OCR tray activation did not bring the owned main window to foreground'
        # Focusing Search can place its tag suggestions above the OCR row.
        # Close that layer before hit testing, as a user would. The actual
        # disclosure still has to own the pointer and accept a physical click.
        if ([MyGoInput]::GetForegroundWindow() -ne $window) { throw 'Main window lost focus at OCR search' }
        [Windows.Forms.SendKeys]::SendWait('{ESC}')
        $point = Wait-Until {
            if ([MyGoInput]::GetForegroundWindow() -ne $window) { return }
            try {
                # A retained OCR row can report bounds before the warm window is ready for physical input.
                $tree = [Windows.Automation.AutomationElement]::FromHandle($window)
                $button = $tree.FindAll([Windows.Automation.TreeScope]::Descendants, [Windows.Automation.Condition]::TrueCondition) |
                    Where-Object { $_.Current.ProcessId -eq $Main.Id -and $_.Current.ControlType -eq [Windows.Automation.ControlType]::Button -and
                        $_.Current.Name.EndsWith('OCR Text') -and $_.Current.IsEnabled -and !$_.Current.IsOffscreen } |
                    Select-Object -First 1
                if (!$button) { return }
                $center = Get-AccessibleCenter $tree $button
                if (!$center) { return }
                $hit = [MyGoInput+Point]::new()
                $hit.x = $center.X
                $hit.y = $center.Y
                if (![MyGoInput]::SetCursorPos($hit.x, $hit.y)) { throw 'Could not reach the OCR disclosure' }
                if ([MyGoInput]::GetAncestor([MyGoInput]::WindowFromPoint($hit), 2) -ne $window) { return }
                $atPoint = [Windows.Automation.AutomationElement]::FromPoint([System.Windows.Point]::new($hit.x, $hit.y))
                while ($atPoint -and $atPoint.Current.ProcessId -eq $Main.Id) {
                    if ([Windows.Automation.Automation]::Compare($atPoint, $button)) {
                        return [Drawing.Point]::new($hit.x, $hit.y)
                    }
                    $atPoint = [Windows.Automation.TreeWalker]::ControlViewWalker.GetParent($atPoint)
                }
            } catch [Windows.Automation.ElementNotAvailableException] {}
        } 'Persisted OCR disclosure did not become physically clickable in the owned main window' 40
        if ([MyGoInput]::GetForegroundWindow() -ne $window) { throw 'Main window lost focus before the OCR click' }
        Click-WindowPoint $window $point
        $tree = [Windows.Automation.AutomationElement]::FromHandle($window)
        $null = Get-ControlPoint $tree 'DESKTOP TEST'
    }
    Write-Host 'Verified automatic OCR text survives a fresh renderer and the main window remains reopenable'
    return $Main
}

function Get-DesktopProcesses([int[]]$RootIds, [datetime]$Since = [datetime]::MinValue) {
    $processes = @(Get-CimInstance Win32_Process -Property ProcessId,ParentProcessId,CreationDate,Name,WorkingSetSize,PrivatePageCount |
        Where-Object { !$_.CreationDate -or $_.CreationDate -ge $Since })
    $owned = [Collections.Generic.HashSet[int]]::new()
    foreach ($rootId in $RootIds) { $null = $owned.Add($rootId) }
    do {
        $count = $owned.Count
        foreach ($p in $processes) {
            if ($owned.Contains([int]$p.ParentProcessId)) { $null = $owned.Add([int]$p.ProcessId) }
        }
    } while ($owned.Count -gt $count)
    $processes | Where-Object { $owned.Contains([int]$_.ProcessId) }
}

function Invoke-ResidentTrayExit($Resident) {
    if (![MyGoInput]::OpenResidentTrayMenu($Resident.Id)) { throw 'Cannot open the resident tray menu' }
    $null = Wait-Until { [MyGoInput]::ResidentTrayMenuVisible($Resident.Id) } 'Resident tray menu did not open'
    # Use the owner-drawn Exit item without depending on keyboard foreground permission.
    $exitRect = [MyGoInput+Rect]::new()
    $popup = [MyGoInput]::ResidentTrayExit($Resident.Id, [ref]$exitRect)
    if ($popup -eq [IntPtr]::Zero) { throw 'Cannot locate the actual tray Exit item' }
    Click-WindowPoint $popup ([Drawing.Point]::new(($exitRect.left + $exitRect.right) / 2, ($exitRect.top + $exitRect.bottom) / 2))
}

$exe = (Resolve-Path -LiteralPath $Desktop).Path
$installer = if ($UpdateInstaller) { (Resolve-Path -LiteralPath $UpdateInstaller).Path }
$cli = Join-Path (Split-Path $exe) 'dzc.exe'
$profileTool = if ($env:DZC_PROFILE_FIXTURE) {
    (Resolve-Path -LiteralPath $env:DZC_PROFILE_FIXTURE).Path
} else {
    (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '../../target/debug/examples/profile_fixture.exe')).Path
}
$dir = New-Item -ItemType Directory -Path (Join-Path $env:RUNNER_TEMP ([guid]::NewGuid().ToString()))
$env:DEZIRCLIP_DB_PATH = Join-Path $dir.FullName 'clipboard.db'
$fixtureDatabase = $env:DEZIRCLIP_DB_PATH
$installedRedirect = $null
$redirectBackup = $null
if ($InstalledElevation) { $Elevation = $true }
$marker = 'MyGo desktop fixture ' + [guid]::NewGuid().ToString('N')
$form = New-Object Windows.Forms.Form
$form.Text = 'Independent MyGo paste target'
$form.StartPosition = [Windows.Forms.FormStartPosition]::Manual
$workspace = [Windows.Forms.Screen]::PrimaryScreen.WorkingArea
$form.Location = [Drawing.Point]::new(($workspace.Left + 48), ($workspace.Top + 96))
$edit = New-Object MyGoPasteTargetTextBox
$edit.Width = 235
$form.Controls.Add($edit)
$resident = $null
$update = $null
$startedService = $null
$startedServiceProcess = $null
$serviceCrashReceipt = $null
$quitVerified = $false
$minimized = @{}
try {
    & $profileTool $fixtureDatabase init
    if ($LASTEXITCODE) { throw 'Failed to reserve a synthetic profile' }
    & $cli add $marker | Out-Null
    if ($LASTEXITCODE) { throw 'Could not seed isolated clipboard history' }
    & $profileTool $fixtureDatabase set app.hotkey 'Ctrl+Shift+F8' app.silent_start false app.emoji_panel_enabled true app.language en app.theme acrylic app.color_mode dark app.show_app_border false app.window_width 670 app.window_height 608 app.idle_destroy_enabled true app.idle_destroy_seconds 5
    if ($LASTEXITCODE) { throw 'Could not seed isolated window appearance' }
    if ($Lifecycle) {
        # The regular paste and wake cases cover destruction and recreation.
        & $profileTool $fixtureDatabase set app.idle_destroy_enabled false
        if ($LASTEXITCODE) { throw 'Could not retain the lifecycle test renderer' }
    }
    if ($FileDrag) {
        & $profileTool $fixtureDatabase set app.window_pinned true app.capture_files true
        if ($LASTEXITCODE) { throw 'Could not pin native drag fixture' }
    }
    if ($DisabledPanels) {
        & $profileTool $fixtureDatabase set app.quick_paste_enabled false app.screenshot_enabled false
        if ($LASTEXITCODE) { throw 'Could not seed disabled native panels' }
    }
    if ($RichPaste) {
        # The hosted ARM64 welcome experience may own Ctrl+Shift+F10.
        # Select an unclaimed chord before starting this isolated profile.
        $richKey = $null
        foreach ($number in @(10, 7, 6)) {
            if ([MyGoInput]::TestShortcutAvailable(0x70 + $number - 1)) {
                $richKey = "F$number"
                break
            }
        }
        if (!$richKey) { throw 'No free test chord for the rich paste fixture' }
        Write-Host "Testing rich paste with Ctrl+Shift+$richKey"
        & $profileTool $fixtureDatabase set app.rich_paste_hotkey "Ctrl+Shift+$richKey" app.delete_after_paste true
        if ($LASTEXITCODE) { throw 'Could not seed rich paste preferences' }
    }
    if ($MiddleShortcut) {
        & $profileTool $fixtureDatabase set app.hotkey MButton
        if ($LASTEXITCODE) { throw 'Could not seed middle-button shortcut' }
    }
    if ($Capture -or $PinPreview) {
        & $profileTool $fixtureDatabase set app.compact_mode true app.preview_opacity 0
        if ($LASTEXITCODE) { throw 'Could not seed the isolated preview preferences' }
    }
    if ($PinPreview) {
        & $profileTool $fixtureDatabase set app.theme macos
        if ($LASTEXITCODE) { throw 'Could not select FlatWhite for the pinned preview' }
    }
    if ($Capture -or $WakeBackground) {
        # Resources inside the private profile must use its managed image namespace.
        $wallpaperDirectory = New-Item -ItemType Directory -Path (Join-Path $dir.FullName 'emoji_favorites') -Force
        $wallpaper = Join-Path $wallpaperDirectory.FullName 'fav_ca01.png'
        $bitmap = [Drawing.Bitmap]::new(32, 32)
        $graphics = [Drawing.Graphics]::FromImage($bitmap)
        try {
            $graphics.Clear([Drawing.Color]::Magenta)
            $bitmap.Save($wallpaper, [Drawing.Imaging.ImageFormat]::Png)
        } finally { $graphics.Dispose(); $bitmap.Dispose() }
        & $profileTool $fixtureDatabase set app.custom_background $wallpaper app.custom_background_opacity 100 app.surface_opacity 20
        if ($LASTEXITCODE) { throw 'Could not seed the isolated custom background' }
        if ($WakeBackground) {
            & $profileTool $fixtureDatabase wallpaper
            if ($LASTEXITCODE) { throw 'Could not generate the large synthetic background' }
            Write-Host "Wake fixture PNG bytes=$((Get-Item -LiteralPath $wallpaper).Length)"
        }
    }
    if ($Capture) {
        $fixtureEditor = Join-Path $dir.FullName 'Fixture Editor.exe'
        Add-Type -OutputAssembly $fixtureEditor -OutputType WindowsApplication -TypeDefinition @'
using System.IO;
using System.Text;
public class FixtureEditor {
    public static void Main(string[] args) {
        if (args.Length != 1) return;
        using (var file = new FileStream(args[0], FileMode.Open, FileAccess.ReadWrite, FileShare.ReadWrite)) {
            file.Seek(0, SeekOrigin.End);
            var bytes = Encoding.UTF8.GetBytes(" externally edited");
            file.Write(bytes, 0, bytes.Length);
            file.Flush(true);
        }
    }
}
'@
        # Automatic OCR requires persistent images in the isolated profile.
        & $profileTool $fixtureDatabase set app.text $fixtureEditor app.silent_start true app.persistent true app.ocr_enabled true
        if ($LASTEXITCODE) { throw 'Could not select the isolated external editor' }
    }
    if ($RecoverService) {
        & $profileTool $fixtureDatabase set app.search_hotkey 'Ctrl+Shift+F9'
        if ($LASTEXITCODE) { throw 'Could not seed the recovery search shortcut' }
    }
    if ($InstalledElevation) {
        $config = Join-Path ([Environment]::GetFolderPath('ApplicationData')) 'io.github.qiyuanhuakai.dezirclip'
        $null = New-Item -ItemType Directory -Force -Path $config
        $installedRedirect = Join-Path $config 'datapath.txt'
        if (Test-Path -LiteralPath $installedRedirect) { $redirectBackup = [IO.File]::ReadAllBytes($installedRedirect) }
        [IO.File]::WriteAllText($installedRedirect, $dir.FullName, [Text.UTF8Encoding]::new($false))
        Remove-Item Env:DEZIRCLIP_DB_PATH -ErrorAction SilentlyContinue
        Remove-Item Env:TIEZ_DB_PATH -ErrorAction SilentlyContinue
    }
    if ($Capture) { [Windows.Forms.Clipboard]::SetText('Before ' + $marker) }
    if ($Emoji -or $Elevation -or $Capture -or $FileDrag) {
        if ($Capture -or ($env:DZC_SERVICE_CRASH_ROOT -and $env:DZC_SERVICE_CRASH_LAUNCH -ne 'cli')) {
            if ($Capture) {
                $startedServiceProcess = Start-Process -FilePath (Join-Path (Split-Path $exe) 'dzc-service.exe') -ArgumentList ('--database "' + $fixtureDatabase + '"') -WindowStyle Hidden -RedirectStandardError (Join-Path $dir.FullName 'service.log') -PassThru
                $null = $startedServiceProcess.Handle
            } else {
                $recorded = Start-RecordedService (Join-Path (Split-Path $exe) 'dzc-service.exe') ('--database "' + $fixtureDatabase + '"') $env:DZC_SERVICE_CRASH_ROOT
                $startedServiceProcess = $recorded.Process
                $serviceCrashReceipt = $recorded.Receipt
            }
            $startedService = Wait-Until {
                if ($startedServiceProcess.HasExited) { throw 'Recorded Service exited before readiness' }
                $preference = $ErrorActionPreference
                try {
                    $ErrorActionPreference = 'Continue'
                    $json = & $cli service status --json 2>$null
                    $statusExit = $LASTEXITCODE
                } finally { $ErrorActionPreference = $preference }
                if ($statusExit -eq 0) {
                    $status = $json | ConvertFrom-Json
                    if ($status.capture_owner -and $status.state.service_instance_id) { return $status }
                }
            } 'Recorded Service did not become ready'
        } else {
            $startedService = & $cli service start --json | ConvertFrom-Json
        }
        if ($LASTEXITCODE -or $startedService.mode -ne 'service' -or !$startedService.capture_owner -or !$startedService.state.service_instance_id) {
            throw 'Could not start the independent capture Service before MyGo'
        }
        $serviceEndpoint = & $cli service desktop-endpoint | ConvertFrom-Json
        if ($LASTEXITCODE -or !$serviceEndpoint.pid -or $serviceEndpoint.instance -cne $startedService.state.service_instance_id) {
            throw 'Could not identify the original capture Service process'
        }
        if (!$startedServiceProcess) { $startedServiceProcess = Get-Process -Id $serviceEndpoint.pid }
        if ($startedServiceProcess.Id -ne $serviceEndpoint.pid -or $startedServiceProcess.Path -ne (Join-Path (Split-Path $exe) 'dzc-service.exe')) {
            throw 'Original capture Service used an unexpected executable'
        }
        # Retain the kernel handle before a possible exit; a later PID lookup
        # cannot distinguish a crashed Service from a reused process ID.
        $null = $startedServiceProcess.Handle
        if ($env:DZC_SERVICE_CRASH_ROOT -and !$serviceCrashReceipt) {
            # CLI launches retain their identity after readiness. Direct diagnostic
            # launches above separately cover exits before readiness is available.
            $serviceCrashReceipt = Join-Path $env:DZC_SERVICE_CRASH_ROOT ("service-{0}.json" -f $startedServiceProcess.Id)
            [pscustomobject]@{
                pid = $startedServiceProcess.Id
                executable = $startedServiceProcess.Path
                sha256 = Get-ProbeFileSHA256 $startedServiceProcess.Path
                created_at = $startedServiceProcess.StartTime.ToUniversalTime().ToString('o')
                crashed = $false
                exit = $null
            } | ConvertTo-Json | Set-Content -LiteralPath $serviceCrashReceipt -Encoding UTF8
        }
    }
    if (!$Capture) { [Windows.Forms.Clipboard]::SetText('Before ' + $marker) }
    $form.Show()
    $form.Activate()
    $null = $edit.Focus()
    [Windows.Forms.Application]::DoEvents()
    if ($env:RUNNER_ARCH -eq 'ARM64' -or [MyGoInput]::GetForegroundWindow() -ne $form.Handle) {
        Enter-FixtureEditor $form $edit
    }
    $null = Wait-Until { $edit.Focused -and [MyGoInput]::GetForegroundWindow() -eq $form.Handle } 'Editor did not acquire foreground'
    $workArea = [Windows.Forms.Screen]::PrimaryScreen.WorkingArea
    $cursorY = $workArea.Top + 16
    if (![MyGoInput]::SetCursorPos($workArea.Right - 14, $cursorY)) { throw 'Could not set the fixture pointer' }
    $launchPath = $env:Path
    $launchTiming = $env:DZC_DESKTOP_TIMING
    try {
        if ($WakeTiming -or $Capture -or $Lifecycle) { $env:DZC_DESKTOP_TIMING = '1' }
        if ($Capture) {
            $env:Path = (($launchPath -split ';') | Where-Object {
                $_ -and !(Test-Path -LiteralPath (Join-Path $_ 'dzc.exe') -PathType Leaf)
            }) -join ';'
        }
        $launchOptions = @{}
        if ($Capture) { $launchOptions.ArgumentList = '--show' }
        $resident = Start-Process -FilePath $exe @launchOptions -RedirectStandardError (Join-Path $dir.FullName 'desktop.log') -PassThru
    } finally {
        $env:Path = $launchPath
        $env:DZC_DESKTOP_TIMING = $launchTiming
    }
    $main = Wait-Until {
        if ($resident.HasExited) { throw 'Resident exited during startup' }
        Get-Process -Name dzc-desktop -ErrorAction SilentlyContinue | Where-Object {
            $_.Id -ne $resident.Id -and $_.Path -eq $exe -and $_.MainWindowTitle -eq 'DezirClip'
        } | Select-Object -First 1
    } 'Packaged MyGo main window did not appear'
    $null = Wait-Until {
        $frame = [MyGoInput+Rect]::new()
        if (![MyGoInput]::GetWindowRect($main.MainWindowHandle, [ref]$frame)) { return $false }
        $width = $frame.right - $frame.left
        $height = $frame.bottom - $frame.top
        $x = [Math]::Max($workArea.Left, $workArea.Right - $width - $ExpectedPointerMargin)
        $y = [Math]::Max($workArea.Top, [Math]::Min($cursorY + 12, $workArea.Bottom - $height - $ExpectedPointerMargin))
        [Math]::Abs($frame.left - $x) -le 5 -and [Math]::Abs($frame.top - $y) -le 5
    } 'MyGo main window did not follow the pointer inside the Windows work area'
    $null = Wait-Until {
        $clientRect = [MyGoInput+Rect]::new()
        [MyGoInput]::GetClientRect($main.MainWindowHandle, [ref]$clientRect) -and
            [Math]::Abs($clientRect.right - 670) -le 1 -and [Math]::Abs($clientRect.bottom - 608) -le 1
    } 'MyGo did not restore the existing physical client dimensions'
    $root = [Windows.Automation.AutomationElement]::FromHandle($main.MainWindowHandle)
    if ($Emoji) {
        Test-SymbolPaste $main $root $edit $form $cli $startedService.state.service_instance_id
        return
    }
    if ($NativeMain) {
        $null = Get-ControlPoint $root $marker
        $mainLifecycleLog = Join-Path $dir.FullName 'desktop-lifecycle-main.log'
        $events = @(Get-Content -LiteralPath $mainLifecycleLog | ForEach-Object { (ConvertFrom-Json -InputObject $_).event })
        if ($events -notcontains 'native-content-ready' -or $events -contains 'page-loaded') {
            throw 'Default main window did not render through native MyGo'
        }
        if (Get-DesktopProcesses @($resident.Id, $main.Id) | Where-Object Name -eq 'msedgewebview2.exe') {
            throw 'Default main window started a WebView2 process'
        }
        $localePath = Join-Path $PSScriptRoot '../../frontends/dzc-surface/cmd/dzc-desktop/native-main-messages.json'
        $messages = (Get-Content -Raw -Encoding UTF8 -LiteralPath $localePath | ConvertFrom-Json).en
        $privacySection = $messages.privacy_settings
        $privacySession = $messages.privacy_session_title
        if ([string]::IsNullOrWhiteSpace($privacySection) -or [string]::IsNullOrWhiteSpace($privacySession)) { throw 'Missing native Privacy accessibility labels' }
        Click-Control $main (Get-ControlPoint $root 'Settings')
        $privacyPoint = Get-ControlPoint $root $privacySection
        if (Get-SettingsCheckbox $root $privacySession) { throw 'Privacy expanded on entering Settings' }
        Click-Control $main $privacyPoint
        $null = Get-ControlPoint $root $privacySession ([Windows.Automation.ControlType]::CheckBox)
        Click-Control $main (Get-ControlPoint $root 'Back')
        $null = Get-ControlPoint $root $marker
        Click-Control $main (Get-ControlPoint $root 'Settings')
        $null = Get-ControlPoint $root $privacySection
        if (Get-SettingsCheckbox $root $privacySession) { throw 'Privacy expanded on reopening Settings' }
        Click-Control $main (Get-ControlPoint $root 'Close')
        $null = Get-ControlPoint $root $marker
        Write-Host 'Verified native history, Settings close, and collapsed Privacy'
        $beforeDrag = [MyGoInput+Rect]::new()
        if (![MyGoInput]::GetWindowRect($main.MainWindowHandle, [ref]$beforeDrag)) { throw 'Cannot read native main bounds' }
        # Theme padding and DPI can put a fixed offset outside the draggable title.
        $title = Get-ControlPoint $root 'DezirClip' ([Windows.Automation.ControlType]::Text)
        $dragX, $dragY = $title.X, $title.Y
        $hit = [MyGoInput+Point]::new()
        $hit.x, $hit.y = $dragX, $dragY
        if ([MyGoInput]::GetAncestor([MyGoInput]::WindowFromPoint($hit), 2) -ne $main.MainWindowHandle) {
            throw 'The native title is obscured at the drag start point'
        }
        if (![MyGoInput]::SetCursorPos($dragX, $dragY)) { throw 'Cannot reach native title bar' }
        $cursorWasSuppressed = [MyGoInput]::IsCursorSuppressed()
        $verifyCursorRestoration = $false
        [MyGoInput]::mouse_event(2, 0, 0, 0, [UIntPtr]::Zero)
        try {
            Start-Sleep -Milliseconds 100
            if (![MyGoInput]::SetCursorPos(($dragX - 18), ($dragY + 14))) { throw 'Cannot start the title-bar gesture' }
            $null = Wait-Until { [MyGoInput]::IsMovingWindow($main.MainWindowHandle) } 'Windows did not start a native move operation' 2
            if (![MyGoInput]::SetCursorPos(($dragX - 50), ($dragY + 42))) { throw 'Cannot move the pointer during the native drag' }
            if ($cursorWasSuppressed -and [MyGoInput]::IsCursorSuppressed()) {
                Write-Host 'Windows reports a suppressed cursor before and during the drag; verifying native movement'
            } else {
                $null = Wait-Until { [MyGoInput]::HasMoveCursor() } 'Dragging the native title bar did not show the move cursor' 2
                $verifyCursorRestoration = $true
            }
        } finally {
            [MyGoInput]::mouse_event(4, 0, 0, 0, [UIntPtr]::Zero)
        }
        $null = Wait-Until {
            $afterDrag = [MyGoInput+Rect]::new()
            ![MyGoInput]::IsMovingWindow($main.MainWindowHandle) -and
                [MyGoInput]::GetWindowRect($main.MainWindowHandle, [ref]$afterDrag) -and
                [Math]::Abs($afterDrag.top - $beforeDrag.top) -ge 20
        } 'Dragging the native title bar did not move the window' 5
        if ($verifyCursorRestoration) {
            $null = Wait-Until { ![MyGoInput]::HasMoveCursor() } 'The move cursor remained after the drag ended' 2
            Write-Host 'Verified cursor restoration when dragging the native title bar'
        }
        Write-Host 'Verified the native title bar physically moves the window'
        Focus-MainSearch $main $root
        [Windows.Forms.SendKeys]::SendWait($quickPasteKeys)
        $panel = Get-ResidentPanel $resident ([regex]::Unescape('DezirClip \u5feb\u901f\u7c98\u8d34')) $main.MainWindowHandle
        $panelRoot = [Windows.Automation.AutomationElement]::FromHandle($panel)
        $null = Get-ControlPoint $panelRoot $marker
        Focus-QuickPasteSearch $panel
        [Windows.Forms.SendKeys]::SendWait('{ESC}')
        $null = Wait-Until { ![MyGoInput]::IsWindowVisible($panel) } 'Quick Paste opened from the native main window but did not dismiss'
        Write-Host 'Verified Quick Paste from the native main window'
        if ($installer) {
            $null = $resident.Handle
            $null = $main.Handle
            $guide = Join-Path (Split-Path $exe) 'skills/dzc-cli/SKILL.md'
            $guideHash = (Get-ProbeFileSHA256 $guide)
            Add-Content -LiteralPath $guide -Value 'Synthetic pre-update package marker'
            $oldEndpoint = & $cli service desktop-endpoint | ConvertFrom-Json
            if ($LASTEXITCODE -or !$oldEndpoint.instance) { throw 'Cannot identify the original Service' }
            $update = Start-Process -FilePath $installer -ArgumentList @('/S', "/UPDATEPARENT=$($resident.Id)") -WindowStyle Hidden -PassThru
            $updateStarted = $update.StartTime
            if ($update.WaitForExit(500)) { throw "Installer exited before the resident ($($update.ExitCode))" }
            if ((Get-ProbeFileSHA256 $guide) -eq $guideHash) { throw 'Installer replaced files before the resident exited' }
            Invoke-ResidentTrayExit $resident
            $null = Wait-Until { $resident.HasExited -and $main.HasExited } 'Original desktop did not exit for the update'
            if ($resident.ExitCode -ne 0 -or $main.ExitCode -ne 0) {
                throw "Original desktop failed to close cleanly for the update (resident=$($resident.ExitCode), main=$($main.ExitCode))"
            }
            if (!$update.WaitForExit(30000) -or $update.ExitCode -ne 0) { throw 'Silent installer handoff failed' }
            $resident = Wait-Until {
                Get-DesktopProcesses @($update.Id) -Since $updateStarted | Where-Object {
                    $_.Name -eq 'dzc-desktop.exe' -and $_.ParentProcessId -eq $update.Id
                } | ForEach-Object { Get-Process -Id $_.ProcessId -ErrorAction SilentlyContinue } |
                    Where-Object Path -eq $exe | Select-Object -First 1
            } 'Installer did not relaunch the installed resident'
            $main = Wait-Until {
                Get-DesktopProcesses @($resident.Id) -Since $resident.StartTime | Where-Object {
                    $_.Name -eq 'dzc-desktop.exe' -and $_.ParentProcessId -eq $resident.Id
                } | ForEach-Object { Get-Process -Id $_.ProcessId -ErrorAction SilentlyContinue } |
                    Where-Object { $_.Path -eq $exe -and $_.MainWindowTitle -eq 'DezirClip' } | Select-Object -First 1
            } 'Relaunched resident did not open the native window'
            $root = [Windows.Automation.AutomationElement]::FromHandle($main.MainWindowHandle)
            $null = Get-ControlPoint $root $marker
            $newEndpoint = & $cli service desktop-endpoint | ConvertFrom-Json
            if ($LASTEXITCODE -or $newEndpoint.database -cne $oldEndpoint.database -or !$newEndpoint.instance -or $newEndpoint.instance -eq $oldEndpoint.instance) {
                throw 'Updated desktop did not open the original history with a new Service'
            }
            if ((Get-ProbeFileSHA256 $guide) -ne $guideHash) { throw 'Installer did not replace the staged payload' }
            Write-Host 'Verified the installer waits for native desktop exit, replaces the payload and reopens the original history'
            $newService = Get-Process -Id $newEndpoint.pid
            $null = $resident.Handle
            $null = $main.Handle
            $null = $newService.Handle
            try {
                Invoke-ResidentTrayExit $resident
                $null = Wait-Until { $resident.HasExited -and $main.HasExited -and $newService.HasExited } 'Updated desktop or Service remained active before uninstall'
                if ($resident.ExitCode -ne 0 -or $main.ExitCode -ne 0 -or $newService.ExitCode -ne 0) {
                    throw "Updated desktop did not exit cleanly (resident=$($resident.ExitCode), main=$($main.ExitCode), service=$($newService.ExitCode))"
                }
                $quitVerified = $true
            } finally { $newService.Dispose() }
        }
        return
    }
    if ($TrayPaste) {
        . (Join-Path $PSScriptRoot 'mygo-tray-paste-windows.ps1')
        return
    }
    if ($FileDrag) {
        . (Join-Path $PSScriptRoot 'mygo-file-drag-windows.ps1')
        return
    }
    if ($WakeTiming) {
        function Invoke-TrayToggle([bool]$Left) {
            if ($Left) {
                if (![MyGoInput]::ClickResidentTray($resident.Id)) { throw 'Cannot invoke tray left-click callback' }
            } else {
                if (![MyGoInput]::OpenResidentTrayMenu($resident.Id)) { throw 'Cannot open tray for wake timing' }
                $null = Wait-Until { [MyGoInput]::ResidentTrayMenuVisible($resident.Id) } 'Wake timing tray menu did not open'
                $showRect = [MyGoInput+Rect]::new()
                $popup = [MyGoInput]::ResidentTrayItem($resident.Id, 0, [ref]$showRect)
                if ($popup -eq [IntPtr]::Zero) { throw 'Wake timing toggle action missing' }
                Click-WindowPoint $popup ([Drawing.Point]::new(($showRect.left+$showRect.right)/2, ($showRect.top+$showRect.bottom)/2))
            }
        }
        function Get-BackgroundReadCount {
            @((Select-String -LiteralPath (Join-Path $dir.FullName 'desktop.log') -Pattern 'Desktop snapshot: desktop.appearance.background ')).Count
        }
        $null = Get-ControlPoint $root $marker
        if ($WakeBackground) { Assert-CustomBackgroundPresent $main }
        $iteration = 0
        foreach ($mode in @('hidden', 'hidden', 'recreated', 'hidden', 'recreated')) {
            $left = (++$iteration % 2) -eq 1
            $previousPID = $main.Id
            if ($mode -eq 'hidden') {
                # Visibility, rather than focus, determines whether a tray action hides.
                if ($iteration -eq 2) { $form.Activate() }
                Invoke-TrayToggle $left
                $null = Wait-Until { $main.Refresh(); !$main.HasExited -and $main.MainWindowHandle -eq [IntPtr]::Zero } 'Tray hide did not retain the live renderer'
            } else {
                if (!$main.CloseMainWindow()) { throw 'Cannot close the main renderer for reconstruction timing' }
                $null = Wait-Until { $main.HasExited } 'Main renderer did not exit before reconstruction'
            }
            $readsBefore = Get-BackgroundReadCount
            $beforeIo = [MyGoInput+IoCounters]::new()
            if ($mode -eq 'hidden' -and ![MyGoInput]::GetProcessIoCounters($main.Handle, [ref]$beforeIo)) { throw 'Cannot read process I/O counters' }
            $clock = [Diagnostics.Stopwatch]::StartNew()
            Invoke-TrayToggle $left
            $main = Wait-Until {
                Get-Process -Name dzc-desktop -ErrorAction SilentlyContinue | Where-Object {
                    $_.Id -ne $resident.Id -and $_.Path -eq $exe -and $_.MainWindowTitle -eq 'DezirClip'
                } | Select-Object -First 1
            } 'Tray wake did not show a prepared main window'
            $visibleMs = $clock.ElapsedMilliseconds
            if (($mode -eq 'hidden') -ne ($main.Id -eq $previousPID)) { throw 'Wake timing did not exercise the requested lifecycle' }
            if ($WakeBackground) { Assert-CustomBackgroundPresent $main }
            $root = [Windows.Automation.AutomationElement]::FromHandle($main.MainWindowHandle)
            $null = Get-ControlPoint $root $marker
            $contentMs = $clock.ElapsedMilliseconds
            $afterIo = [MyGoInput+IoCounters]::new()
            if (![MyGoInput]::GetProcessIoCounters($main.Handle, [ref]$afterIo)) { throw 'Cannot read process I/O counters after wake' }
            $newReads = (Get-BackgroundReadCount) - $readsBefore
            if ($WakeBackground -and (($mode -eq 'hidden' -and $newReads -ne 0) -or ($mode -eq 'recreated' -and $newReads -lt 1))) { throw "Unexpected background retransmission count: $mode $newReads" }
            Write-Host "Tray wake timing: $mode left=$left background=$WakeBackground visible=${visibleMs}ms content=${contentMs}ms backgroundReads=$newReads readBytes=$($afterIo.ReadBytes-$beforeIo.ReadBytes) writeBytes=$($afterIo.WriteBytes-$beforeIo.WriteBytes) otherBytes=$($afterIo.OtherBytes-$beforeIo.OtherBytes)"
        }
        return
    }
    if ($DisabledPanels) {
        $quickTitle = [regex]::Unescape('DezirClip \u5feb\u901f\u7c98\u8d34')
        $screenTitle = [regex]::Unescape('DezirClip \u622a\u56fe')
        foreach ($title in @($quickTitle, $screenTitle)) {
            if ([MyGoInput]::WindowWithTitle($title) -ne [IntPtr]::Zero) { throw 'Disabled panel retained a native window' }
        }
        Click-Control $main (Get-ControlPoint $root 'Settings')
        Click-Control $main (Get-ControlPoint $root 'Tools')
        foreach ($enabled in @($true, $false, $true)) {
            foreach ($panel in @(@('Quick Paste', $quickTitle, $quickPasteKeys, 'Quick Paste Hotkey'), @('Screenshot', $screenTitle, '^+a', 'Screenshot Hotkey'))) {
                $detailName = [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty, $panel[3])
                $box = Wait-Until {
                    $control = Get-SettingsCheckbox $root $panel[0]
                    if ($control -and $control.Current.IsEnabled) { $control }
                } 'Native panel setting unavailable'
                $toggle = $box.GetCurrentPattern([Windows.Automation.TogglePattern]::Pattern)
                $toggle.Toggle()
                $expected = if ($enabled) { [Windows.Automation.ToggleState]::On } else { [Windows.Automation.ToggleState]::Off }
                $null = Wait-Until {
                    if ($resident.HasExited) { throw 'Native panel preference exited the resident' }
                    try {
                        $box = Get-SettingsCheckbox $root $panel[0]
                        if ($box -and $box.Current.IsEnabled) {
                            $current = $box.GetCurrentPattern([Windows.Automation.TogglePattern]::Pattern)
                            # The switch can publish its optimistic value before the
                            # resident's reply. The shortcut row follows the saved
                            # setting after registration or unregistration completes.
                            $detail = $root.FindFirst([Windows.Automation.TreeScope]::Descendants, $detailName)
                            $current.Current.ToggleState -eq $expected -and ([bool]$detail -eq $enabled)
                        }
                    } catch [Windows.Automation.ElementNotAvailableException] {}
                } ("Native panel acknowledgement did not reach settings: {0}, enabled={1}" -f $panel[0], $enabled)
                if ($enabled) {
                    Test-ResidentPanel $resident $panel[2] $panel[1] $edit $form
                    $null = [MyGoInput]::SetForegroundWindow($main.MainWindowHandle)
                    $null = Wait-Until { [MyGoInput]::GetForegroundWindow() -eq $main.MainWindowHandle } 'Native settings window did not regain foreground'
                } else {
                    $null = Wait-Until {
                        [MyGoInput]::WindowWithTitle($panel[1]) -eq [IntPtr]::Zero
                    } ("Disabled native panel retained its window: {0}" -f $panel[0])
                }
            }
        }
        Write-Output 'Verified predisabled startup, opening both panels with their hotkeys, and releasing both windows when disabled'
        return
    }
    if ($RichPaste) {
        $searchName = [Windows.Automation.OrCondition]::new(
            [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty, 'Search clipboard...'),
            [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty, [regex]::Unescape('Search clipboard\u2026')))
        $search = Wait-Until { $root.FindFirst([Windows.Automation.TreeScope]::Descendants, $searchName) } 'Search input missing'
        Click-Control $main (Get-ControlPoint $root $search.Current.Name)
        $value = $search.GetCurrentPattern([Windows.Automation.ValuePattern]::Pattern)
        $before = $value.Current.Value
        $richRow = & $profileTool $fixtureDatabase latest | ConvertFrom-Json
        if ($LASTEXITCODE -or !$richRow) { throw 'Could not read isolated rich paste row' }
        $null = Wait-Until { [MyGoInput]::GetForegroundWindow() -eq $main.MainWindowHandle } 'Own rich paste target did not receive focus'
        [Windows.Forms.SendKeys]::SendWait("^+{$richKey}")
        $null = Wait-Until {
            (Get-Content -LiteralPath (Join-Path $dir.FullName 'desktop.log') -Raw) -match 'Paste shortcut target unavailable'
        } 'Rich paste did not reject the resident own main-window target'
        if ($value.Current.Value -cne $before) { throw 'Rich paste changed its own search field' }
        $remaining = & $profileTool $fixtureDatabase count $richRow.id
        if ($LASTEXITCODE -or $remaining -ne '1') { throw 'Rejected self paste deleted history' }
        $form.Activate()
        $null = $edit.Focus()
        $null = Wait-Until { $edit.Focused -and [MyGoInput]::GetForegroundWindow() -eq $form.Handle } 'External rich paste editor did not acquire focus'
        [Windows.Forms.SendKeys]::SendWait("^+{$richKey}")
        $null = Wait-Until { $edit.Text -ceq $richRow.content } 'Rich paste did not deliver to the external editor'
        $null = Wait-Until {
            $count = & $profileTool $fixtureDatabase count $richRow.id
            $LASTEXITCODE -eq 0 -and $count -eq '0'
        } 'Successful external rich paste did not apply delete-after-paste'
        Write-Output 'Verified rich paste rejects its own search without deleting history and pastes into an external editor before deleting history'
        return
    }
    if ($MiddleShortcut) {
        Focus-MainSearch $main $root
        $previousMainId = $main.Id
        $null = $main.Handle
        [MyGoInput]::mouse_event(0x20, 0, 0, 0, [UIntPtr]::Zero)
        [MyGoInput]::mouse_event(0x40, 0, 0, 0, [UIntPtr]::Zero)
        $handle = $main.MainWindowHandle
        $null = Wait-Until { ![MyGoInput]::IsWindowVisible($handle) } 'Middle button did not hide the focused renderer'
        if ($main.HasExited) { throw 'Middle button destroyed the focused renderer' }
        $form.Activate()
        $null = Wait-Until { [MyGoInput]::GetForegroundWindow() -eq $form.Handle } 'Editor did not reacquire foreground'
        [MyGoInput]::mouse_event(0x20, 0, 0, 0, [UIntPtr]::Zero)
        [MyGoInput]::mouse_event(0x40, 0, 0, 0, [UIntPtr]::Zero)
        $main = Wait-Until {
            if ($resident.HasExited) { throw 'Middle-button resident exited' }
            Get-Process -Name dzc-desktop -ErrorAction SilentlyContinue | Where-Object {
                $_.Id -eq $previousMainId -and $_.Path -eq $exe -and $_.MainWindowTitle -eq 'DezirClip'
            } | Select-Object -First 1
        } 'Middle button did not reveal the same renderer'
        $root = [Windows.Automation.AutomationElement]::FromHandle($main.MainWindowHandle)
        $null = Wait-Until { Get-ControlPoint $root $marker } 'Recreated renderer lost its history'
        Write-Output 'Verified native middle-button toggle preserves the renderer process'
        return
    }
    if ($Elevation) {
        $helperLog = Join-Path $dir.FullName 'elevation.log'
        $profileJson = @{ dezirclip = $env:DEZIRCLIP_DB_PATH; tiez = $env:TIEZ_DB_PATH } | ConvertTo-Json -Compress
        $profile = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($profileJson)).TrimEnd('=').Replace('+','-').Replace('/','_')
        $helper = Start-Process -FilePath $exe -ArgumentList @('--elevate-helper', $startedService.state.service_instance_id, $resident.Id, ('"' + $fixtureDatabase + '"'), $profile) -WindowStyle Hidden -PassThru -RedirectStandardError $helperLog
        $null = $helper.Handle
        $null = Wait-Until { $helper.HasExited } 'Elevated handoff helper did not finish' 60
        $helper.WaitForExit()
        if ($helper.ExitCode -ne 0) {
            Get-Content -LiteralPath $helperLog | Write-Host
            throw "Elevated handoff helper failed: $($helper.ExitCode)"
        }
        $afterElevation = & $cli service status --json | ConvertFrom-Json
        if ($LASTEXITCODE -or !$afterElevation.capture_owner -or $afterElevation.state.service_instance_id -ceq $startedService.state.service_instance_id) {
            throw 'Elevation did not replace the capture Service'
        }
        $waiting = @(Get-CimInstance Win32_Process -Filter "Name='dzc-desktop.exe'" | Where-Object {
            $_.ExecutablePath -eq $exe -and $_.CommandLine -match '--after-elevation'
        })
        if ($waiting.Count -ne 1 -or $resident.HasExited) { throw 'Elevated desktop did not wait for its original resident' }
        $replacement = Get-Process -Id $waiting[0].ProcessId
        if ($replacement.MainWindowHandle -ne 0) { throw 'Elevated desktop opened before the previous resident exited' }
        $resident.Kill(); $resident.WaitForExit()
        if (!$main.HasExited) { $main.Kill(); $main.WaitForExit() }
        $resident = $replacement
        $main = Wait-Until {
            if ($resident.HasExited) { throw 'Replacement desktop exited before showing its window' }
            Get-Process -Name dzc-desktop -ErrorAction SilentlyContinue | Where-Object {
                $_.Id -ne $resident.Id -and $_.Path -eq $exe -and $_.MainWindowTitle -eq 'DezirClip'
            } | Select-Object -First 1
        } 'Elevated main window did not appear'
        $root = [Windows.Automation.AutomationElement]::FromHandle($main.MainWindowHandle)
        $null = Wait-Until { Get-ControlPoint $root $marker } 'Elevated desktop did not retain the original history'
        Write-Output 'Verified elevated Service replacement, capture preservation, parent-exit ordering and reopened MyGo history'
        if ($InstalledElevation) {
            $destination = New-Item -ItemType Directory -Path ($dir.FullName + '-moved')
            $status = & $cli service status --json | ConvertFrom-Json
            if ($LASTEXITCODE) { throw 'Could not inspect elevated installed Host' }
            $moved = & $cli service move-data $destination.FullName --from-instance $status.state.service_instance_id --epoch $status.state.privacy_epoch --json | ConvertFrom-Json
            if ($LASTEXITCODE -or $moved.recovery) { throw 'Installed profile could not migrate after elevation' }
            if (!(Test-Path -LiteralPath (Join-Path $destination.FullName 'clipboard.db'))) { throw 'Migrated database missing' }
            $endpoint = & $cli service desktop-endpoint | ConvertFrom-Json
            if ($LASTEXITCODE -or $endpoint.database.Replace('\\?\','') -ne (Join-Path $destination.FullName 'clipboard.db')) { throw 'Elevated Host did not follow the installed redirect' }
            Write-Output 'Verified installed profile migration after elevation without database overrides'
        }
        return
    }
    $mainLifecycleLog = Join-Path $dir.FullName 'desktop-lifecycle-main.log'
    $null = Wait-Until {
        (Test-Path -LiteralPath $mainLifecycleLog) -and
        (Select-String -LiteralPath $mainLifecycleLog -Pattern '"event":"native-content-ready"' -Quiet)
    } 'MyGo did not render the native main window'
    if (Get-DesktopProcesses @($main.Id) | Where-Object Name -eq 'msedgewebview2.exe') {
        throw 'The MyGo main window started a WebView2 process'
    }
    $build = [int](Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion').CurrentBuildNumber
    if ($build -ge 22621) {
        $observed = @{}
        # The preview transparency fixture uses FlatWhite. Capture retains Acrylic.
        $backdropType = if ($PinPreview) { 1 } else { 3 }
        try {
            $null = Wait-Until {
                $matched = $true
                foreach ($expected in @(@(38,$backdropType), @(20,1), @(34,([uint32]::MaxValue-1)))) {
                    [uint32]$value = 0
                    $hr = [MyGoInput]::DwmGetWindowAttribute($main.MainWindowHandle, $expected[0], [ref]$value, 4)
                    $observed[$expected[0]] = '0x{0:X8}/{1}' -f $hr,$value
                    # Some DWM versions accept BORDER_COLOR on set and return E_INVALIDARG on get.
                    if ($expected[0] -eq 34 -and $hr -eq -2147024809) { continue }
                    if ($hr -ne 0 -or $value -ne $expected[1]) { $matched = $false }
                }
                return $matched
            } 'MyGo window did not apply the expected DWM appearance'
        } finally {
            Write-Output ("DWM HRESULT/value, backdrop={0}, dark={1}, border={2}" -f $observed[38],$observed[20],$observed[34])
        }
    }
    if ($PinPreview) {
        Test-TransparentPreview $root $main $marker
        Test-PinnedPreview $root $main $resident $marker
        return
    }
    if ($RecoverService) {
      foreach ($recoveryAction in @('show', 'search', 'settings', 'cancel')) {
        $oldResident = $resident
        $endpoint = & $cli service desktop-endpoint | ConvertFrom-Json
        if ($LASTEXITCODE -or !$endpoint.pid) { throw 'Cannot identify Service before the recovery fixture' }
        $serviceProcess = Get-Process -Id $endpoint.pid
        $expectedService = Join-Path (Split-Path $exe) 'dzc-service.exe'
        if ($serviceProcess.Path -ne $expectedService) { throw 'Recovery fixture Service executable mismatch' }
        $null = $serviceProcess.Handle
        if (!$main.CloseMainWindow()) { throw 'Cannot close the idle main renderer' }
        $null = Wait-Until { $main.HasExited } 'Idle main renderer did not exit'
        # This process belongs to the isolated CI profile. End it without a
        # graceful protocol stop, then exercise the existing resident's tray.
        $serviceProcess.Kill()
        $null = Wait-Until { $serviceProcess.HasExited } 'Fixture Service did not exit'
        $exitLog = Join-Path ([IO.Path]::GetDirectoryName($env:DEZIRCLIP_DB_PATH)) 'desktop-service-exit.log'
        $null = Wait-Until {
            (Test-Path $exitLog) -and ((Get-Content $exitLog -Raw) -match ("pid={0} exit_code=0x[0-9a-f]{{8}}" -f $serviceProcess.Id))
        } 'Resident did not retain the unexpectedly terminated Service exit status'
        if ($recoveryAction -eq 'cancel') {
            if (![MyGoInput]::ClickResidentTray($resident.Id) -or ![MyGoInput]::ClickResidentTray($resident.Id)) {
                throw 'Cannot toggle twice during pending Service recovery'
            }
        } elseif ($recoveryAction -eq 'search') {
            if (![MyGoInput]::ClickResidentTray($resident.Id)) { throw 'Cannot begin tray recovery before superseding search' }
            $form.Activate()
            $null = Wait-Until { [MyGoInput]::GetForegroundWindow() -eq $form.Handle } 'Recovery shortcut target did not acquire foreground'
            [Windows.Forms.SendKeys]::SendWait('^+{F9}')
        } else {
            if (![MyGoInput]::OpenResidentTrayMenu($resident.Id)) { throw 'Cannot open tray after Service exit' }
            $null = Wait-Until { [MyGoInput]::ResidentTrayMenuVisible($resident.Id) } 'Recovery tray menu did not open'
            $showRect = [MyGoInput+Rect]::new()
            $item = if ($recoveryAction -eq 'settings') { 1 } else { 0 }
            $popup = [MyGoInput]::ResidentTrayItem($resident.Id, $item, [ref]$showRect)
            if ($popup -eq [IntPtr]::Zero) { throw 'Recovery tray action missing' }
            Click-WindowPoint $popup ([Drawing.Point]::new(($showRect.left+$showRect.right)/2, ($showRect.top+$showRect.bottom)/2))
        }
        $resident = Wait-Until {
            Get-CimInstance Win32_Process -Filter "Name='dzc-desktop.exe'" | Where-Object {
                $_.ParentProcessId -eq $oldResident.Id -and $_.ExecutablePath -eq $exe
            } | ForEach-Object { Get-Process -Id $_.ProcessId -ErrorAction SilentlyContinue } | Select-Object -First 1
        } 'Tray activation did not replace the stale native owner' 40
        $null = Wait-Until { $oldResident.HasExited } 'Stale resident did not exit during Host recovery'
        if ($recoveryAction -eq 'cancel') {
            $quiet = [Diagnostics.Stopwatch]::StartNew()
            while ($quiet.ElapsedMilliseconds -lt 1500) {
                $visible = Get-Process -Name dzc-desktop -ErrorAction SilentlyContinue | Where-Object {
                    $_.Path -eq $exe -and $_.MainWindowTitle -eq 'DezirClip'
                }
                if ($visible) { throw 'Cancelled recovery resurrected the main window' }
                [Windows.Forms.Application]::DoEvents()
                Start-Sleep -Milliseconds 40
            }
            if (![MyGoInput]::ClickResidentTray($resident.Id)) { throw 'Cannot show the recovered silent resident' }
        }
        $main = Wait-Until {
            if ($resident.HasExited) { throw 'Recovered resident exited' }
            Get-Process -Name dzc-desktop -ErrorAction SilentlyContinue | Where-Object {
                $_.Id -ne $resident.Id -and $_.Path -eq $exe -and $_.MainWindowTitle -eq 'DezirClip'
            } | Select-Object -First 1
        } 'Tray activation did not recreate the main renderer' 40
        $root = [Windows.Automation.AutomationElement]::FromHandle($main.MainWindowHandle)
        if ($recoveryAction -eq 'settings') {
            $null = Get-ControlPoint $root 'Launch at Startup'
        } else {
            $null = Get-ControlPoint $root $marker
            if ($recoveryAction -eq 'search') {
                $null = Wait-Until {
                    $root.FindFirst([Windows.Automation.TreeScope]::Descendants,
                        [Windows.Automation.AndCondition]::new(
                            [Windows.Automation.OrCondition]::new(
                                [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty, 'Search clipboard...'),
                                [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty, [regex]::Unescape('Search clipboard\u2026'))),
                            [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::HasKeyboardFocusProperty, $true)))
                } 'Service recovery did not focus the requested search input'
            }
        }
        $replacement = & $cli service desktop-endpoint | ConvertFrom-Json
        if ($LASTEXITCODE -or $replacement.instance -eq $endpoint.instance -or $replacement.database -cne $endpoint.database) {
            throw 'Recovery did not authenticate a new Service for the same profile'
        }
        Write-Output "Verified $recoveryAction recovered after Service exit with a fresh native owner, Host identity and requested renderer destination"
        $serviceProcess.Dispose()
      }
        return
    }
    if ($Quit) {
        $null = Wait-Until { Get-ControlPoint $root $marker } 'History was not ready before tray Exit'
        $null = $resident.Handle
        $null = $main.Handle
        $endpoint = & $cli service desktop-endpoint | ConvertFrom-Json
        if ($LASTEXITCODE -or !$endpoint.pid) { throw 'Cannot identify Service before exit' }
        $serviceProcess = Get-Process -Id $endpoint.pid
        $null = $serviceProcess.Handle
        # This root is still alive and its process handle is retained. An older
        # process cannot be its child even if Windows has reused its parent's PID.
        # Idle checks below keep tracking recorded roots after their parents exit.
        $children = @(Get-DesktopProcesses @($resident.Id) -Since $resident.StartTime | ForEach-Object {
            $process = Get-Process -Id $_.ProcessId -ErrorAction SilentlyContinue
            if ($process) { $null = $process.Handle; $process }
        })
        try {
            Invoke-ResidentTrayExit $resident
            $null = Wait-Until { $resident.HasExited -and $serviceProcess.HasExited -and
                @($children | Where-Object { !$_.HasExited }).Count -eq 0 } 'Tray Exit left Desktop, renderer or Service processes running'
            Write-Output "Exit codes: resident=$($resident.ExitCode), main=$($main.ExitCode), service=$($serviceProcess.ExitCode)"
            if ($resident.ExitCode -ne 0 -or $main.ExitCode -ne 0 -or $serviceProcess.ExitCode -ne 0) { throw 'Application exit was not clean' }
            $quitVerified = $true
            Write-Output 'Verified tray Exit stopped the resident, main renderer process tree and authenticated Service without fixture cleanup'
        } finally {
            Write-Output "Exit observation: resident=$($resident.HasExited), main=$($main.HasExited), service=$($serviceProcess.HasExited)"
            foreach ($process in $children) { Write-Output "Child $($process.Id) $($process.ProcessName): exited=$($process.HasExited)" }
            foreach ($process in $children) { $process.Dispose() }
            $serviceProcess.Dispose()
        }
        return
    }
    if ($Lifecycle) {
        Click-Control $main (Get-ControlPoint $root 'Settings')
        Test-EdgeDocking $main $root
        $main = Test-MainHotkeys $main $root $resident $exe $edit $form
        $root = [Windows.Automation.AutomationElement]::FromHandle($main.MainWindowHandle)
        Test-WinVTakeover $main $form $edit
        return
    }
    if ($Capture) {
        Assert-CustomBackgroundPresent $main
        Test-UnfocusedPreviewAndTitleBar $root $main $marker $edit $form
        Test-ExternalEdit $root $main $marker
        # Prove reopening with the isolated OCR image before adding screenshots.
        $main = Test-OcrAfterReopen $main $resident $exe $form $edit
        Test-ScreenshotShortcutPreservesMain $main $resident $cli ($marker + ' externally edited')
        Assert-CustomBackgroundPresent $main
        Write-Output 'Verified custom background is present at the initial visible-window check and after renderer recreation'
        $root = [Windows.Automation.AutomationElement]::FromHandle($main.MainWindowHandle)
        Click-Control $main (Get-ControlPoint $root 'Settings')
        Test-EdgeDocking $main $root
        $main = Test-MainHotkeys $main $root $resident $exe $edit $form
        $root = [Windows.Automation.AutomationElement]::FromHandle($main.MainWindowHandle)
        Click-Control $main (Get-ControlPoint $root 'Tools')
        Test-RegisteredCli $root $cli
        $point = Get-ControlPoint $root 'Full Screen Capture'
        $bounds = [Windows.Forms.Screen]::FromPoint($point).Bounds
        Click-Control $main $point
        $acknowledged = [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty, 'Copied to clipboard')
        $null = Wait-Until { $root.FindFirst([Windows.Automation.TreeScope]::Descendants, $acknowledged) } 'Full Screen Capture was not acknowledged'
        $null = Wait-Until {
            try { $image = [Windows.Forms.Clipboard]::GetImage() }
            catch [Runtime.InteropServices.ExternalException] { return $false }
            if ($image) {
                try { return $image.Width -eq $bounds.Width -and $image.Height -eq $bounds.Height }
                finally { $image.Dispose() }
            }
        } 'Full Screen Capture did not copy the selected display'
        Click-Control $main (Get-ControlPoint $root 'Region Capture')
        $panel = Get-ResidentPanel $resident ([regex]::Unescape('DezirClip \u622a\u56fe'))
        [Windows.Forms.SendKeys]::SendWait('{ESC}')
        $null = Wait-Until { ![MyGoInput]::IsWindowVisible($panel) } 'Region Capture did not dismiss'
        Write-Output 'Verified native buttons copy the full display and present the resident region selector'
        return
    }
    $form.Activate()
    $null = $edit.Focus()
    $null = Wait-Until { $edit.Focused -and [MyGoInput]::GetForegroundWindow() -eq $form.Handle } 'Paste target did not acquire focus after showing the library'
    $losses = $edit.FocusLosses
    Click-Control $main (Get-ControlPoint $root $marker)
    $null = Wait-Until {
        $edit.Text -ceq $marker -and $edit.Focused -and [MyGoInput]::GetForegroundWindow() -eq $form.Handle
    } 'Click did not paste the exact history text into the original editor'
    if ($edit.FocusLosses -ne $losses) { throw 'Clicking the history row interrupted external editing' }
    $clipboardSequence = [MyGoInput]::GetClipboardSequenceNumber()
    $null = Wait-Until { [MyGoInput]::CheckClipboardText($marker, $clipboardSequence, $form.Handle) } 'Clipboard remained locked after delivery' 3
    $null = Wait-Until { !$main.HasExited -and ![MyGoInput]::IsWindowVisible($main.MainWindowHandle) } 'Paste destroyed the renderer instead of hiding it'
    $null = Wait-Until { $main.HasExited } 'Hidden renderer did not exit after its configured idle interval'
    if ($resident.HasExited) { throw 'Native resident exited with the main window' }
    Write-Output 'Verified shared renderer row click, exact clipboard and editor text, restored focus, and independent native resident'
    # The file must also parse as Windows PowerShell 5.1 without a UTF-8 BOM.
    Test-ResidentPanel $resident $quickPasteKeys ([regex]::Unescape('DezirClip \u5feb\u901f\u7c98\u8d34')) $edit $form
    if ($QuickPasteInput -or $QuickPasteFollowPointer) { Test-QuickPastePosition $resident $edit $form }
    Test-ResidentPanel $resident '^+a' ([regex]::Unescape('DezirClip \u622a\u56fe')) $edit $form
    if ($edit.Text -cne $marker) { throw 'Cancelled native panel changed the editor' }
    $null = Wait-Until { [MyGoInput]::CheckClipboardText($marker, $clipboardSequence, $form.Handle) } 'Clipboard remained locked after panel cancellation' 3
    if ($QuickPasteInput) { Test-QuickPasteInput $resident $edit $form $marker }
    $endpoint = & $cli service desktop-endpoint | ConvertFrom-Json
    if ($LASTEXITCODE -or !$endpoint.pid) { throw 'Cannot locate the isolated Rust Service' }
    $service = Get-Process -Id $endpoint.pid
    if ($service.Path -ne (Join-Path (Split-Path $exe) 'dzc-service.exe')) { throw 'Unexpected Service process' }
    $roots = @($resident.Id, $main.Id, $service.Id)
    $null = Wait-Until {
        !(Get-DesktopProcesses $roots | Where-Object { $_.Name -eq 'msedgewebview2.exe' })
    } 'WebView2 children remained after closing the main window and both native panels'
    $samples = @(foreach ($index in 1..3) {
        Start-Sleep -Seconds 1
        if ($resident.HasExited -or $service.HasExited) { throw 'Resident or Service exited during idle measurement' }
        $members = @(Get-DesktopProcesses $roots)
        if ($members.Name -contains 'msedgewebview2.exe') { throw 'WebView2 restarted during native idle' }
        [pscustomobject]@{ processes = $members.Count; private_MiB = [Math]::Round(($members | Measure-Object PrivatePageCount -Sum).Sum / 1MB, 2);
            working_set_MiB = [Math]::Round(($members | Measure-Object WorkingSetSize -Sum).Sum / 1MB, 2) }
    })
    $table = $samples | Format-Table -AutoSize | Out-String
    Write-Output "Windows x64 MyGo idle after quick paste and screenshot dismissal (resident, Service and descendants):`n$table"
    if ($env:GITHUB_STEP_SUMMARY) {
        Add-Content -LiteralPath $env:GITHUB_STEP_SUMMARY -Encoding UTF8 -Value "### Windows x64 MyGo idle memory`n`nQuick paste and screenshot were opened and dismissed in the resident process. No WebView2 process was present in the observed process tree. Three samples, MiB.`n`n~~~`n$table~~~`n"
    }
} catch {
    $failure = $_
    # A readiness failure leaves startedService null. Record the retained child's
    # natural exit independently, before any diagnostic query or active cleanup.
    try { Update-RecordedServiceExit $startedServiceProcess $serviceCrashReceipt }
    catch { Write-Host ("Service exit receipt failed: " + $_.Exception.Message) }
    Write-Host ("Editor length={0}, exact={1}, focused={2}, foreground={3}, editor window={4}" -f
        $edit.Text.Length, ($edit.Text -ceq $marker), $edit.Focused, [MyGoInput]::GetForegroundWindow(), $form.Handle)
    Write-Host ("Synthetic editor input diagnostics:`n" + $edit.InputDiagnostics())
    if ($NativeMain -and $UpdateInstaller) {
        # Distinguish a missing synthetic entry from an unavailable UIA
        # rectangle on ARM64. Never log the contents of the active profile.
        try {
            $latest = & $profileTool $fixtureDatabase latest | ConvertFrom-Json
            Write-Host "Installed fixture lookup exit=$LASTEXITCODE latestMatches=$($latest.content -ceq $marker)"
            if ($main -and !$main.HasExited) {
                $main.Refresh()
                $hwnd = $main.MainWindowHandle
                $bounds = [MyGoInput+Rect]::new()
                $found = [MyGoInput]::GetWindowRect($hwnd, [ref]$bounds)
                Write-Host "Installed main visible=$([MyGoInput]::IsWindowVisible($hwnd)) rectAvailable=$found left=$($bounds.left) top=$($bounds.top) right=$($bounds.right) bottom=$($bounds.bottom)"
            }
        } catch { Write-Host 'Installed fixture diagnostics unavailable' }
    }
    if ($Lifecycle) {
        $foreground = [Windows.Automation.AutomationElement]::FromHandle([MyGoInput]::GetForegroundWindow())
        Write-Host ("Lifecycle foreground: {0}, pid={1}" -f $foreground.Current.Name, $foreground.Current.ProcessId)
        $names = $foreground.FindAll([Windows.Automation.TreeScope]::Descendants, [Windows.Automation.Condition]::TrueCondition) |
            ForEach-Object { $_.Current.Name } | Where-Object { $_ }
        Write-Host ("Lifecycle dialog controls: " + ($names -join ' | '))
    }
    try {
      if ($main -and !$main.HasExited -and $root) {
        $names = $root.FindAll([Windows.Automation.TreeScope]::Descendants, [Windows.Automation.Condition]::TrueCondition) |
            ForEach-Object { $_.Current.Name } | Where-Object { $_ } | Select-Object -Last 40
        Write-Host ("Synthetic main-window accessibility tree: " + ($names -join ' | '))
        foreach ($controlItem in $root.FindAll([Windows.Automation.TreeScope]::Descendants, [Windows.Automation.Condition]::TrueCondition)) {
            $item = $controlItem.Current
            if ($item.Name -eq $marker -or $item.Name -in @('Settings', 'Use Win+V Shortcut')) {
                Write-Host "Fixture $($item.ControlType.ProgrammaticName) bounds=$($item.BoundingRectangle) offscreen=$($item.IsOffscreen) enabled=$($item.IsEnabled)"
            }
        }
        if ($RecoverService) {
          $focused = $root.FindAll([Windows.Automation.TreeScope]::Descendants,
            [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::HasKeyboardFocusProperty, $true)) |
            ForEach-Object { "$($_.Current.ControlType.ProgrammaticName): $($_.Current.Name)" }
          Write-Host ("Recovery foreground={0}, main={1}, focused controls={2}" -f [MyGoInput]::GetForegroundWindow(), $main.MainWindowHandle, ($focused -join ' | '))
        }
      }
      Write-Host ("Clipboard matches selected entry: " + ([Windows.Forms.Clipboard]::GetText() -ceq $marker))
    } catch { Write-Host ("Diagnostic query failed: " + $_.Exception.Message) }
    if ($Capture) {
        & $profileTool $fixtureDatabase ocr-summary
    }
    $log = Join-Path $dir.FullName 'desktop.log'
    if (Test-Path -LiteralPath $log) { Get-Content -LiteralPath $log -Tail 12 | Write-Host }
    $serviceLog = Join-Path $dir.FullName 'service.log'
    if (Test-Path -LiteralPath $serviceLog) { Get-Content -LiteralPath $serviceLog -Tail 12 | Write-Host }
    foreach ($name in @('service-lifecycle.log', 'service-native-exit.log', 'desktop-service-exit.log', 'desktop-lifecycle-main.log', 'desktop-lifecycle-resident.log')) {
        $diagnostic = Join-Path $dir.FullName $name
        if (Test-Path -LiteralPath $diagnostic) {
            Write-Host "Synthetic Service evidence: $name"
            Get-Content -LiteralPath $diagnostic -Tail 12 | Write-Host
        }
    }
    if (($Emoji -or $Elevation) -and ($startedService -or $startedServiceProcess)) {
        if ($startedServiceProcess) {
            $startedServiceProcess.Refresh()
            if ($startedServiceProcess.HasExited) {
                Write-Host ("Original Service exited: pid={0}, exit={1}" -f $startedServiceProcess.Id, $startedServiceProcess.ExitCode)
                try {
                    $reported = $false
                    foreach ($event in @(Get-WinEvent -FilterHashtable @{ LogName = 'Application'; Id = 1000; StartTime = (Get-Date).AddMinutes(-5) } -MaxEvents 20 -ErrorAction Stop)) {
                        $fields = @{}
                        foreach ($field in ([xml]$event.ToXml()).Event.EventData.Data) { $fields[$field.Name] = $field.'#text' }
                        if ($fields['AppName'] -ne 'dzc-service.exe') { continue }
                        # Restrict diagnostics to module identity and exception location;
                        # do not publish process memory or captured clipboard contents.
                        [pscustomobject]@{
                            time = $event.TimeCreated.ToUniversalTime().ToString('o')
                            application = $fields['AppName']
                            module = $fields['ModuleName']
                            module_version = $fields['ModuleVersion']
                            exception = $fields['ExceptionCode']
                            offset = $fields['FaultingOffset']
                            process = $fields['ProcessId']
                        } | ConvertTo-Json -Compress | Write-Host
                        $reported = $true
                    }
                    if (!$reported) { Write-Host 'No matching Service fault module event was available' }
                } catch { Write-Host ("Service fault event unavailable: " + $_.Exception.Message) }
            } else {
                Write-Host ("Original Service is still running: pid={0}" -f $startedServiceProcess.Id)
            }
        }
        if ($startedService) { try {
            $observedService = & $cli service status --json | ConvertFrom-Json
            Write-Host ("Before cleanup: status exit={0}, original Service={1}, capture owner={2}" -f
                $LASTEXITCODE, ($startedService.state.service_instance_id -ceq $observedService.state.service_instance_id), $observedService.capture_owner)
        } catch { Write-Host 'Could not inspect the original Service before cleanup' } }
    }
    throw $failure
} finally {
    if ($WakeTiming -or $Capture) {
        $timingLog = Join-Path $dir.FullName 'desktop.log'
        if (Test-Path -LiteralPath $timingLog) { Get-Content -LiteralPath $timingLog | Write-Host }
    }
    try { Update-RecordedServiceExit $startedServiceProcess $serviceCrashReceipt }
    catch { Write-Host ("Service exit receipt failed before cleanup: " + $_.Exception.Message) }
    if ($update -and !$update.HasExited) { $update.Kill(); $update.WaitForExit(5000) | Out-Null }
    if ($resident -and !$resident.HasExited) { $resident.Kill(); $resident.WaitForExit() }
    if ($main -and !$main.HasExited) { $main.Kill(); $main.WaitForExit() }
    if (!$quitVerified) { & $cli service stop | Out-Null }
    if ($installedRedirect) {
        if ($null -ne $redirectBackup) { [IO.File]::WriteAllBytes($installedRedirect, $redirectBackup) }
        else { Remove-Item -LiteralPath $installedRedirect -ErrorAction SilentlyContinue }
    }
    if ($startedServiceProcess) {
        if ($serviceCrashReceipt -and !$startedServiceProcess.HasExited) {
            $startedServiceProcess.Kill(); $startedServiceProcess.WaitForExit()
        }
        $startedServiceProcess.Dispose()
    }
    $form.Dispose()
    foreach ($shellWindow in $minimized.Keys) {
        [uint32]$ownerNow = 0
        $null = [MyGoInput]::GetWindowThreadProcessId($shellWindow, [ref]$ownerNow)
        if ($ownerNow -eq $minimized[$shellWindow] -and [MyGoInput]::IsIconic($shellWindow)) {
            $null = [MyGoInput]::ShowWindowAsync($shellWindow, 9)
        }
    }
}
