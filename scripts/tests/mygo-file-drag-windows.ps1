if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or
    [Threading.Thread]::CurrentThread.GetApartmentState() -ne 'STA') {
    throw 'Native file drag requires a disposable GitHub-hosted Windows STA session'
}
Add-Type -ReferencedAssemblies System.Windows.Forms, System.Drawing @'
using System;
using System.Drawing;
using System.Threading;
using System.Windows.Forms;
public sealed class FileTransferFixture : Panel {
    [System.Runtime.InteropServices.DllImport("kernel32.dll", CharSet=System.Runtime.InteropServices.CharSet.Unicode, SetLastError=true)]
    static extern uint GetLongPathName(string path, System.Text.StringBuilder result, uint size);
    public static string CanonicalPath(string path) {
        var result = new System.Text.StringBuilder(32768);
        uint length = GetLongPathName(path, result, (uint)result.Capacity);
        if (length == 0 || length >= result.Capacity) throw new System.ComponentModel.Win32Exception();
        return result.ToString();
    }
    [System.Runtime.InteropServices.DllImport("user32.dll")] static extern bool SetCursorPos(int x, int y);
    [System.Runtime.InteropServices.DllImport("user32.dll")] static extern void mouse_event(uint flags, int dx, int dy, uint data, UIntPtr extra);
    [System.Runtime.InteropServices.DllImport("user32.dll")] static extern void keybd_event(byte key, byte scan, uint flags, UIntPtr extra);
    public string[] Source;
    public string[] Received;
    readonly ManualResetEventSlim entered = new ManualResetEventSlim(false);
    readonly ManualResetEventSlim left = new ManualResetEventSlim(false);
    public string GestureError;
    public FileTransferFixture() {
        AllowDrop = true;
        BackColor = Color.LightSteelBlue;
        Dock = DockStyle.Fill;
        DragEnter += (s, e) => { e.Effect = e.Data.GetDataPresent(DataFormats.FileDrop) ? DragDropEffects.Copy : DragDropEffects.None; entered.Set(); };
        DragLeave += (s, e) => { left.Set(); };
        DragDrop += (s, e) => { Received = (string[])e.Data.GetData(DataFormats.FileDrop); };
    }
    protected override void OnMouseDown(MouseEventArgs e) {
        base.OnMouseDown(e);
        if (Source != null && e.Button == MouseButtons.Left) {
            var data = new DataObject(DataFormats.FileDrop, Source);
            DoDragDrop(data, DragDropEffects.Copy);
        }
    }
    public Thread Gesture(Point from, Point to, bool cancel) {
        entered.Reset(); left.Reset(); GestureError = null;
        var thread = new Thread(() => {
          try {
            SetCursorPos(from.X, from.Y);
            Thread.Sleep(100);
            mouse_event(2, 0, 0, 0, UIntPtr.Zero);
            for (int i = 1; i <= 30; i++) {
                SetCursorPos(from.X + (to.X-from.X)*i/30, from.Y + (to.Y-from.Y)*i/30);
                Thread.Sleep(40);
            }
            Thread.Sleep(500);
            if (cancel) {
                if (!entered.Wait(5000)) throw new Exception("Native drag never entered the cancellation target");
                left.Reset();
                keybd_event(0x1b, 0, 0, UIntPtr.Zero);
                if (!left.Wait(5000)) throw new Exception("Held Escape did not cancel the native drag");
            }
          } catch (Exception error) { GestureError = error.Message; }
          finally {
            if (cancel) keybd_event(0x1b, 0, 2, UIntPtr.Zero);
            mouse_event(4, 0, 0, 0, UIntPtr.Zero);
          }
        });
        thread.IsBackground = true;
        thread.Start();
        return thread;
    }
}
'@
function Wait-FileGesture($Gesture, $Panel) {
    $null = Wait-Until { $Gesture.Join(0) } 'Native drag gesture did not finish' 15
    if ($Panel.GestureError) { throw $Panel.GestureError }
}
$panel = [FileTransferFixture]::new()
$form.Controls.Clear()
$form.Controls.Add($panel)
$form.SetBounds(10, 60, 300, 300)
$form.Show()
$files = @((Join-Path $dir.FullName 'drag 文件 with spaces.txt'), (Join-Path $dir.FullName 'drag-image.png'))
[IO.File]::WriteAllText($files[0], 'Native copy fixture')
$bitmap = [Drawing.Bitmap]::new(24, 24)
try { $bitmap.Save($files[1], [Drawing.Imaging.ImageFormat]::Png) } finally { $bitmap.Dispose() }
$files = @($files | ForEach-Object { [FileTransferFixture]::CanonicalPath($_) })
$panel.Source = $files
$target = $panel.PointToScreen([Drawing.Point]::new(100,100))
$drop = Get-ControlPoint $root $marker
$gesture = $panel.Gesture($target, $drop, $false)
$null = Wait-Until { [Windows.Forms.Clipboard]::ContainsFileDropList() -and
    ([Windows.Forms.Clipboard]::GetFileDropList() -join '|') -eq ($files -join '|') } 'Native drop did not copy both original files'
Wait-FileGesture $gesture $panel
$panel.Source = $null
$row = Get-ControlPoint $root 'drag-image.png'
$gesture = $panel.Gesture($row, $target, $false)
$null = Wait-Until { $panel.Received -and ($panel.Received -join '|') -eq ($files -join '|') } 'Native card drag did not attach both files'
Wait-FileGesture $gesture $panel
if ([IO.File]::ReadAllText($files[0]) -ne 'Native copy fixture' -or !(Test-Path -LiteralPath $files[1])) { throw 'Native drag modified a source file' }
$panel.Received = $null
$gesture = $panel.Gesture($row, $target, $true)
Wait-FileGesture $gesture $panel
if ($panel.Received) { throw 'Cancelled drag unexpectedly delivered files' }
if (![MyGoInput]::IsWindowVisible($main.MainWindowHandle)) { throw 'Cancelling the native drag hid the main window' }
if (([Windows.Forms.Clipboard]::GetFileDropList() -join '|') -ne ($files -join '|')) { throw 'Dragging unexpectedly changed the clipboard' }
[Windows.Forms.Clipboard]::SetText('self-drop sentinel')
$row = Get-ControlPoint $root 'drag-image.png'
$drop = Get-ControlPoint $root $marker
$gesture = $panel.Gesture($row, $drop, $false)
Wait-FileGesture $gesture $panel
Start-Sleep -Milliseconds 500
if ([Windows.Forms.Clipboard]::GetText() -ne 'self-drop sentinel') { throw 'Dropping a card onto its own window must not copy it' }
# Move off the list before it inserts the new row. Hovering here can open
# a preview between UIA finding the row and the native mouse-down.
if (![MyGoInput]::SetCursorPos($target.X, $target.Y)) { throw 'Could not leave the history list' }
$color = [Drawing.Color]::CornflowerBlue
$bitmap = [Drawing.Bitmap]::new(240, 160)
try {
    $paint = [Drawing.Graphics]::FromImage($bitmap)
    try { $paint.Clear($color) } finally { $paint.Dispose() }
    [Windows.Forms.Clipboard]::SetImage($bitmap)
} finally { $bitmap.Dispose() }
$image = Wait-Until {
    # The accessibility node exists while the thumbnail is still loading.
    # Use the actual painted test image, not the centre of a full-width
    # placeholder. Sample just one scan line inside the synthetic card.
    $card = Get-ControlPoint $root 'Clipboard Image'
    $frame = [MyGoInput+Rect]::new()
    if (![MyGoInput]::GetWindowRect($main.MainWindowHandle, [ref]$frame)) { return }
    if ($card.Y -lt $frame.top -or $card.Y -ge $frame.bottom) { return }
    $line = [Drawing.Bitmap]::new(($frame.right - $frame.left), 1)
    try {
        $graphics = [Drawing.Graphics]::FromImage($line)
        try { $graphics.CopyFromScreen($frame.left, $card.Y, 0, 0, $line.Size) } finally { $graphics.Dispose() }
        $run = 0
        for ($x = 0; $x -lt $line.Width; $x += 4) {
            $pixel = $line.GetPixel($x, 0)
            if ([Math]::Abs($pixel.R - $color.R) -le 20 -and [Math]::Abs($pixel.G - $color.G) -le 20 -and
                [Math]::Abs($pixel.B - $color.B) -le 20) { $run++ } else { $run = 0 }
            if ($run -lt 9) { continue }
            $hit = [MyGoInput+Point]::new()
            $hit.x = $frame.left + $x - 16
            $hit.y = $card.Y
            if ([MyGoInput]::GetAncestor([MyGoInput]::WindowFromPoint($hit), 2) -eq $main.MainWindowHandle) {
                return [Drawing.Point]::new($hit.x, $hit.y)
            }
        }
    } finally { $line.Dispose() }
} 'The synthetic Clipboard Image thumbnail was not visible'
$gesture = $panel.Gesture($image, $target, $false)
$null = Wait-Until { $panel.Received -and $panel.Received.Length -eq 1 } 'Image card did not export a native file'
Wait-FileGesture $gesture $panel
$bytes = [IO.File]::ReadAllBytes($panel.Received[0])
if ($bytes.Length -lt 8 -or $bytes[0] -ne 137 -or $bytes[1] -ne 80 -or $bytes[2] -ne 78 -or $bytes[3] -ne 71) { throw 'Image export was not PNG' }
if (![Windows.Forms.Clipboard]::ContainsImage()) { throw 'Dragging the image unexpectedly changed the clipboard' }
Write-Output 'Native Windows multi-file copy, Unicode paths, image attachment and cancellation passed'
