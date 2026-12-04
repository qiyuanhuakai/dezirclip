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
        pagination_input = 'original-window-arrow-down'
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
                        if (!$bounds.IsEmpty -and $seen.Add($id)) { @{ id = $id } }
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
    $recordFrame = {
        param([string]$Name)
        & $foreground
        $bounds = [MyGoInput+Rect]::new()
        if (![MyGoInput]::GetWindowRect($originalHandle, [ref]$bounds)) { throw 'Original window bounds are unavailable' }
        $width = $bounds.right - $bounds.left
        $height = $bounds.bottom - $bounds.top
        if ($width -le 0 -or $height -le 0 -or $width -gt 1920 -or $height -gt 1200) {
            throw 'Unexpected synthetic window frame dimensions'
        }
        $frame = [Drawing.Bitmap]::new($width, $height)
        $graphics = [Drawing.Graphics]::FromImage($frame)
        try {
            $graphics.CopyFromScreen($bounds.left, $bounds.top, 0, 0, $frame.Size)
            $frame.Save([IO.Path]::ChangeExtension($Path, $Name + '.png'), [Drawing.Imaging.ImageFormat]::Png)
        } finally { $graphics.Dispose(); $frame.Dispose() }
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
        $tagList = [Windows.Automation.AndCondition]::new(
            [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty, 'Tags'),
            [Windows.Automation.PropertyCondition]::new(
                [Windows.Automation.AutomationElement]::ControlTypeProperty, [Windows.Automation.ControlType]::List))
        $tagSuggestionsVisible = {
            & $readUI {
                param($tree)
                $panel = $tree.FindFirst($scope, $tagList)
                return [bool]($panel -and !$panel.Current.IsOffscreen)
            }
        }
        $null = Wait-Until $tagSuggestionsVisible 'Expected tag suggestions after clearing the native search' 5 20
        & $foreground
        [Windows.Forms.SendKeys]::SendWait('{ESC}')
        $null = Wait-Until {
            $visible = & $tagSuggestionsVisible
            ($null -ne $visible -and !$visible) -and (& $editor).focused
        } 'Native tag suggestions did not release keyboard navigation back to the search field' 5 20
        $report.tag_suggestions_dismissed_before_pagination = $true
        & $foreground
        $report.pending_pagination = [ordered]@{
            initial_ids = @((& $visibleRows).id | Where-Object { $null -ne $_ })
            last_ids = @()
            lowest_visible_id = 112
            keypresses = 0
        }
        if ($report.pending_pagination.initial_ids -notcontains 112 -or
            @($report.pending_pagination.initial_ids | Where-Object { $_ -le 72 }).Count) {
            throw 'Native history was not on the first loaded page before navigation'
        }
        & $recordFrame 'before-page'
        $watch = [Diagnostics.Stopwatch]::StartNew()
        for ($issued = 1; $issued -le 80; $issued++) {
            & $foreground
            [Windows.Forms.SendKeys]::SendWait('{DOWN}')
            Start-Sleep -Milliseconds 20
            $ids = @((& $visibleRows).id | Where-Object { $null -ne $_ })
            if ($ids.Count) {
                $report.pending_pagination.last_ids = $ids
                $report.pending_pagination.lowest_visible_id = [Math]::Min(
                    $report.pending_pagination.lowest_visible_id, ($ids | Measure-Object -Minimum).Minimum)
            }
            $report.pending_pagination.keypresses = $issued
            if ($ids | Where-Object { $_ -le 72 }) {
                $report.pagination = [ordered]@{
                    status = 'passed'; ms = $watch.Elapsed.TotalMilliseconds; keypresses = $issued; visible_ids = $ids
                }
                break
            }
        }
        if (!$report.pagination) {
            $report.pagination = [ordered]@{
                status = 'not_observed'; keypresses = $report.pending_pagination.keypresses
                visible_ids = $report.pending_pagination.last_ids
                lowest_visible_id = $report.pending_pagination.lowest_visible_id
            }
        }
        & $recordFrame 'after-page'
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
        $report.status = if ($report.pagination.status -eq 'passed') { 'passed' } else { 'partial' }
    } catch {
        $report.error = $_.Exception.Message
        throw
    } finally {
        [IO.File]::WriteAllText($Path, ($report | ConvertTo-Json -Depth 10), [Text.UTF8Encoding]::new($false))
    }
}
