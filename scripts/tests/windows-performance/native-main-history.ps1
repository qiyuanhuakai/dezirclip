function Measure-NativeMainHistory($Main, $Resident, $Service, $LaunchClock, [string]$Executable, [string]$Path) {
    $originalHandle = $Main.MainWindowHandle
    $null = $Main.Handle
    $null = $Resident.Handle
    $searchType = [Windows.Automation.PropertyCondition]::new(
        [Windows.Automation.AutomationElement]::ControlTypeProperty, [Windows.Automation.ControlType]::Edit)
    $corpusPrefix = 'R8NativeEntry'
    $rowName = [regex]::new('^R8NativeEntry(\d{4}) synthetic native history record$')
    $scope = [Windows.Automation.TreeScope]::Descendants
    $report = [ordered]@{
        kind = 'windows_mygo_main_history_arm'
        workflow_revision = $env:GITHUB_SHA
        run_id = $env:GITHUB_RUN_ID
        run_attempt = $env:GITHUB_RUN_ATTEMPT
        component_sha256 = (Get-FileHash -LiteralPath $Executable -Algorithm SHA256).Hash.ToLowerInvariant()
        rows = 112
        initial_page = 40
        wheel_input = 'original-window-mouse-wheel-message'
        observation_delay_ms = 20
        stale_accessibility_reads = 0
        searches = @()
        reopens = @()
        status = 'failed'
    }

    $readUI = {
        param([scriptblock]$Read)
        if ($Main.HasExited) { throw 'The original native window process exited during UI observation' }
        try {
            $tree = [Windows.Automation.AutomationElement]::FromHandle($originalHandle)
            if ($tree.Current.ProcessId -ne $Main.Id) { throw 'Native accessibility root is owned by another process' }
            return & $Read $tree
        } catch {
            if ($_.FullyQualifiedErrorId -ne 'ElementNotAvailableException' -and
                $_.Exception.GetBaseException() -isnot [Windows.Automation.ElementNotAvailableException]) {
                throw
            }
            $report.stale_accessibility_reads++
            return $null
        }
    }
    $visibleRows = {
        & $readUI {
            param($tree)
            $elements = $tree.FindAll($scope, [Windows.Automation.Condition]::TrueCondition)
            $seen = [Collections.Generic.HashSet[int]]::new()
            $snapshot = @(
                foreach ($element in $elements) {
                    $item = $element.Current
                    $match = $rowName.Match([string]$item.Name)
                    if ($match.Success -and !$item.IsOffscreen) {
                        $id = [int]$match.Groups[1].Value
                        $bounds = $item.BoundingRectangle
                        if (!$bounds.IsEmpty -and $seen.Add($id)) { @{ id = $id; bounds = $bounds } }
                    }
                }
            )
            $snapshot
        }
    }
    $editor = {
        & $readUI {
            param($tree)
            foreach ($field in $tree.FindAll($scope, $searchType)) {
                $item = $field.Current
                if ($item.Name -like 'Search clipboard*' -and $item.IsEnabled -and !$item.IsOffscreen) {
                    $pattern = $null
                    $value = if ($field.TryGetCurrentPattern([Windows.Automation.ValuePattern]::Pattern, [ref]$pattern)) {
                        $pattern.Current.Value
                    }
                    return @{ bounds = $item.BoundingRectangle; focused = $item.HasKeyboardFocus; value = $value }
                }
            }
        }
    }
    $ready = {
        [MyGoInput]::IsWindowVisible($originalHandle) -and (& $editor) -and
            ((& $visibleRows).id -contains 112)
    }
    $foreground = {
        if ([MyGoInput]::GetForegroundWindow() -ne $originalHandle) {
            throw 'The original native main window lost foreground before the synthetic input'
        }
    }
    $snapshot = {
        foreach ($member in @(@{Process=$Resident; Role='resident'}, @{Process=$Main; Role='renderer'}, @{Process=$Service; Role='service'})) {
            $process = $member.Process
            $process.Refresh()
            if ($process.HasExited) { throw "Original $($member.Role) exited during resource measurement" }
            [ordered]@{
                role = $member.Role; pid = $process.Id; image = $process.Path
                created_at_utc = $process.StartTime.ToUniversalTime().ToString('o')
                working_set_bytes = $process.WorkingSet64; private_commit_bytes = $process.PrivateMemorySize64
                cpu_ms = $process.TotalProcessorTime.TotalMilliseconds
            }
        }
    }
    $search = {
        param([int]$Number)
        $field = Wait-Until $editor 'Expected editable native search field'
        $bounds = $field.bounds
        Click-WindowPoint $originalHandle ([Drawing.Point]::new([int]($bounds.Left + $bounds.Width/2), [int]($bounds.Top + $bounds.Height/2)))
        & $foreground
        $null = Wait-Until { (& $editor).focused } 'Expected focus in the original native search field' 5 20
        $report.pending_search = [ordered]@{ number = $Number; visible_ids = @(); input_value = $null }
        $watch = [Diagnostics.Stopwatch]::StartNew()
        [Windows.Forms.SendKeys]::SendWait('^a')
        if ($Number -gt 0) {
            & $foreground
            [MyGoInput]::SendHistorySearchText(('{0}{1:0000}' -f $corpusPrefix, $Number))
        } else {
            [Windows.Forms.SendKeys]::SendWait('{BACKSPACE}')
        }
        $observed = Wait-Until {
            $ids = @((& $visibleRows).id | Where-Object { $null -ne $_ })
            $report.pending_search.visible_ids = $ids
            $field = & $editor
            if ($field) { $report.pending_search.input_value = $field.value }
            if (($Number -eq 0 -and $ids -contains 112) -or ($ids.Count -eq 1 -and $ids[0] -eq $Number)) {
                return [ordered]@{ ms = $watch.Elapsed.TotalMilliseconds; number = $Number; visible_ids = $ids }
            }
        } "Native history search did not show the expected result $Number" 12 20
        $report.Remove('pending_search')
        return $observed
    }

    try {
        $null = Wait-Until $ready 'The first original native history did not become editable' 20 20
        $report.first_observed_editable_ms = $LaunchClock.Elapsed.TotalMilliseconds
        $report.window_handle = $originalHandle.ToInt64()
        $report.visible_resources = @(& $snapshot)
        foreach ($number in @(9,65,14,98,21,57,33,75,3,69,18,82)) {
            $report.searches += & $search $number
        }
        $null = & $search 0
        $historyName = [Windows.Automation.PropertyCondition]::new(
            [Windows.Automation.AutomationElement]::NameProperty, 'Clipboard history')
        $point = Wait-Until {
            & $readUI {
                param($tree)
                $history = $tree.FindFirst($scope, $historyName)
                if ($history -and !$history.Current.IsOffscreen -and !$history.Current.BoundingRectangle.IsEmpty) {
                    $history.Current.BoundingRectangle
                }
            }
        } 'Expected the original native history viewport' 5 20
        $cursorPoint = [MyGoInput+Point]::new()
        $cursorPoint.x = [int]($point.Left + $point.Width/2)
        $cursorPoint.y = [int]($point.Top + $point.Height/2)
        if ([MyGoInput]::GetAncestor([MyGoInput]::WindowFromPoint($cursorPoint), 2) -ne $originalHandle) {
            throw 'Native history viewport is obscured before wheel input'
        }
        & $foreground
        $report.pending_pagination = [ordered]@{
            x = $cursorPoint.x; y = $cursorPoint.y
            initial_ids = @((& $visibleRows).id | Where-Object { $null -ne $_ })
            last_ids = @()
            lowest_visible_id = 112
            wheel_events = 0
        }
        if ($report.pending_pagination.initial_ids -notcontains 112 -or
            @($report.pending_pagination.initial_ids | Where-Object { $_ -le 72 }).Count) {
            throw 'Native history was not on the first loaded page before wheel input'
        }
        $watch = [Diagnostics.Stopwatch]::StartNew()
        for ($issued = 1; $issued -le 120; $issued++) {
            [MyGoInput]::SendHistoryWheel($originalHandle, $cursorPoint)
            Start-Sleep -Milliseconds 20
            $ids = @((& $visibleRows).id | Where-Object { $null -ne $_ })
            if ($ids.Count) {
                $report.pending_pagination.last_ids = $ids
                $report.pending_pagination.lowest_visible_id = [Math]::Min(
                    $report.pending_pagination.lowest_visible_id, ($ids | Measure-Object -Minimum).Minimum)
            }
            $report.pending_pagination.wheel_events = $issued
            if ($ids | Where-Object { $_ -le 72 }) {
                $report.pagination = [ordered]@{ ms = $watch.Elapsed.TotalMilliseconds; wheel_events = $issued; visible_ids = $ids }
                break
            }
        }
        if (!$report.pagination) { throw 'Native wheel input never reached the next page' }
        $report.Remove('pending_pagination')
        $null = & $search 9
        $null = & $search 0
        $report.visible_resources = @(& $snapshot)
        for ($attempt = 0; $attempt -lt 3; $attempt++) {
            & $foreground
            [Windows.Forms.SendKeys]::SendWait('^+{F8}')
            $null = Wait-Until { ![MyGoInput]::IsWindowVisible($originalHandle) } 'Original native main did not hide' 12 20
            if ($attempt -eq 0) { $report.hidden_initial_resources = @(& $snapshot) }
            Start-Sleep -Seconds 3
            if ($attempt -eq 0) { $report.hidden_resources = @(& $snapshot) }
            $watch = [Diagnostics.Stopwatch]::StartNew()
            [Windows.Forms.SendKeys]::SendWait('^+{F8}')
            $null = Wait-Until $ready 'Original native main did not reopen with its history' 12 20
            if ($Main.MainWindowHandle -ne $originalHandle) { throw 'Reopen replaced the measured native HWND' }
            $report.reopens += $watch.Elapsed.TotalMilliseconds
        }
        $report.reopened_resources = @(& $snapshot)
        $report.status = 'passed'
    } catch {
        $report.error = $_.Exception.Message
        throw
    } finally {
        [IO.File]::WriteAllText($Path, ($report | ConvertTo-Json -Depth 10), [Text.UTF8Encoding]::new($false))
    }
}
