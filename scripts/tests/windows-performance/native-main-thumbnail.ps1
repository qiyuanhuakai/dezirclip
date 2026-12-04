Add-Type -ReferencedAssemblies System.Drawing @'
using System;
using System.Drawing;
using System.Drawing.Imaging;

public static class NativeThumbnailCapture {
    public static bool ContainsFixture(int x, int y, int w, int h, string retainedFrame) {
        if (w <= 0 || h <= 0 || w > 1920 || h > 1200) return false;
        using (var frame = new Bitmap(w, h))
        using (var graphics = Graphics.FromImage(frame)) {
            graphics.CopyFromScreen(x, y, 0, 0, frame.Size);
            int pink = 0, green = 0;
            for (int row = 6; row < h - 6; row += 12) {
                for (int col = 6; col < w - 6; col += 12) {
                    var sample = frame.GetPixel(col, row);
                    if (sample.R >= 230 && sample.G <= 24 && sample.B >= 230) pink++;
                    if (sample.R <= 24 && sample.G >= 230 && sample.B <= 24) green++;
                }
            }
            if (pink < 12 || green < 12) return false;
            if (!String.IsNullOrEmpty(retainedFrame)) frame.Save(retainedFrame, ImageFormat.Png);
            return true;
        }
    }
}
'@

function Measure-NativeMainThumbnail($Main, $Resident, $Service, $LaunchClock, [string]$Executable, [string]$Path, [string]$FixtureHash) {
    $handle = $Main.MainWindowHandle
    $null = $Main.Handle
    $null = $Resident.Handle
    $report = [ordered]@{
        kind = 'windows_mygo_main_thumbnail_arm'
        workflow_revision = $env:GITHUB_SHA
        run_id = $env:GITHUB_RUN_ID
        run_attempt = $env:GITHUB_RUN_ATTEMPT
        component_sha256 = (Get-FileHash -LiteralPath $Executable -Algorithm SHA256).Hash.ToLowerInvariant()
        image_sha256 = $FixtureHash
        image_size = @(1600, 1000)
        window_handle = $handle.ToInt64()
        process_ids = @($Resident.Id, $Main.Id, $Service.Id)
        hidden_interval_ms = 120
        observation_delay_ms = 20
        reopens_ms = @()
        status = 'failed'
    }

    $observed = {
        param([string]$Frame)
        if ($Main.HasExited -or $Resident.HasExited -or $Service.HasExited) {
            throw 'A measured process exited'
        }
        if (![MyGoInput]::IsWindowVisible($handle) -or [MyGoInput]::GetForegroundWindow() -ne $handle) {
            return $false
        }
        $bounds = [MyGoInput+Rect]::new()
        if (![MyGoInput]::GetWindowRect($handle, [ref]$bounds)) { return $false }
        [NativeThumbnailCapture]::ContainsFixture($bounds.left, $bounds.top,
            $bounds.right - $bounds.left, $bounds.bottom - $bounds.top, $Frame)
    }

    try {
        $null = Wait-Until $observed 'The original native history thumbnail did not paint on startup' 20 20
        $report.first_thumbnail_ms = $LaunchClock.Elapsed.TotalMilliseconds
        if (!(& $observed ([IO.Path]::ChangeExtension($Path, 'initial.png')))) {
            throw 'The initial native thumbnail disappeared before the frame was retained'
        }
        for ($attempt = 0; $attempt -lt 5; $attempt++) {
            if ([MyGoInput]::GetForegroundWindow() -ne $handle) { throw 'The native main window lost foreground' }
            [Windows.Forms.SendKeys]::SendWait('^+{F8}')
            $null = Wait-Until { ![MyGoInput]::IsWindowVisible($handle) } 'The native main did not hide' 10 20
            Start-Sleep -Milliseconds $report.hidden_interval_ms
            $watch = [Diagnostics.Stopwatch]::StartNew()
            [Windows.Forms.SendKeys]::SendWait('^+{F8}')
            $null = Wait-Until $observed 'The original native history thumbnail did not paint after reopening' 10 20
            $report.reopens_ms += $watch.Elapsed.TotalMilliseconds
            $Main.Refresh()
            if ($Main.MainWindowHandle -ne $handle) { throw 'Thumbnail reopen replaced the original HWND' }
        }
        if (!(& $observed ([IO.Path]::ChangeExtension($Path, 'reopened.png')))) {
            throw 'The reopened native thumbnail disappeared before the frame was retained'
        }
        $report.status = 'passed'
    } catch {
        $report.error = $_.Exception.Message
        throw
    } finally {
        [IO.File]::WriteAllText($Path, ($report | ConvertTo-Json -Depth 6), [Text.UTF8Encoding]::new($false))
    }
}
