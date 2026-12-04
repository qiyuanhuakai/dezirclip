function New-FixtureWebViewEnvironment([int]$Port, [string]$UserDataDirectory) {
    if ($Port -lt 1024 -or $Port -gt 65535 -or [string]::IsNullOrWhiteSpace($UserDataDirectory)) { throw 'A fixture WebView port and private user-data directory are required.' }
    return @{ WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS = "--remote-debugging-port=$Port"; WEBVIEW2_USER_DATA_FOLDER = $UserDataDirectory }
}

function Get-FixtureWebViewEnvironmentPath([string]$Name) {
    switch -Exact -CaseSensitive ($Name) {
        'WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS' { 'Env:WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS' }
        'WEBVIEW2_USER_DATA_FOLDER' { 'Env:WEBVIEW2_USER_DATA_FOLDER' }
        default { throw 'Only the two fixture WebView environment entries may be restored.' }
    }
}

function Restore-FixtureWebViewEnvironmentEntry([string]$Name, [hashtable]$Prior) {
    $environmentPath = Get-FixtureWebViewEnvironmentPath $Name
    if ($Prior.existed -isnot [bool] -or ($Prior.existed -and $Prior.value -isnot [string])) { throw 'An original environment-entry presence and string value are required.' }
    if ($Prior.existed) {
        Set-Item -LiteralPath $environmentPath -Value $Prior.value -ErrorAction Stop
    } elseif (Test-Path -LiteralPath $environmentPath) {
        Remove-Item -LiteralPath $environmentPath -ErrorAction Stop
    }
    if ((Test-Path -LiteralPath $environmentPath) -ne $Prior.existed) { throw 'The original environment-entry presence was not restored.' }
    if ($Prior.existed -and (Get-Item -LiteralPath $environmentPath).Value -cne $Prior.value) { throw 'The original environment-entry value was not restored.' }
}

function Get-OriginalGuiHint([System.Diagnostics.Process]$Application, [string]$Stage, $Identity) {
    $hint = [ordered]@{ stage = $Stage; observedAt = [DateTime]::UtcNow.ToString('o'); processId = $Application.Id; hasExited = $null; exitCode = $null; startTimeUtc = $null; mainWindowHandle = $null; pathFromVerifiedIdentity = $(if ($Identity -and $Identity.verified) { $Identity.expectedPath } else { $null }); errors = @(); scope = 'Same original Process object. A zero main-window handle does not establish whether a WebView was created.' }
    try {
        $Application.Refresh(); $hint.hasExited = $Application.HasExited
        $hint.startTimeUtc = $Application.StartTime.ToUniversalTime().ToString('o')
        if ($hint.hasExited) { $hint.exitCode = $Application.ExitCode }
        elseif ($Identity -and $Identity.verified) {
            $hint.mainWindowHandle = $Application.MainWindowHandle.ToInt64().ToString([Globalization.CultureInfo]::InvariantCulture)
            $Application.Refresh(); $hint.hasExited = $Application.HasExited
            if ($hint.hasExited) { $hint.mainWindowHandle = $null; $hint.exitCode = $Application.ExitCode }
        }
    } catch { $hint.errors += $_.Exception.GetType().FullName + ': ' + $_.Exception.Message }
    return [pscustomobject]$hint
}

function Get-FixtureWebViewEnvironmentEntry([string]$Name) {
    $environmentPath = Get-FixtureWebViewEnvironmentPath $Name
    $present = Test-Path -LiteralPath $environmentPath
    return @{ existed = $present; value = $(if ($present) { (Get-Item -LiteralPath $environmentPath).Value } else { $null }) }
}

function New-FixtureWebViewBuildOverride($Configuration) {
    if (-not $Configuration.app.windows) { throw 'Production window configuration is required.' }
    return @{ bundle = @{ createUpdaterArtifacts = $false }; app = @{ windows = $Configuration.app.windows } }
}

function New-FixtureWebViewPaths([string]$RunnerTemporaryRoot, [string]$ScenarioId) {
    if ($ScenarioId -cnotmatch '^[a-f0-9]{32}$') { throw 'An isolated fixture scenario ID is required.' }
    $temporary = [IO.Path]::GetFullPath($RunnerTemporaryRoot)
    $report = Join-Path $temporary ('dezirclip-upgrade-' + $ScenarioId)
    $policy = Join-Path $temporary ('dezirclip-nsis-webview-' + $ScenarioId)
    return @{ report = $report; profile = (Join-Path $report 'profile'); policy = $policy; browser = (Join-Path $policy 'browser') }
}

function Test-FixtureOriginalWebViewClosed([bool]$ApplicationPresent, [bool]$WaitConfirmed, $Final, [bool]$PortFree) {
    return $ApplicationPresent -and $WaitConfirmed -and $Final.hasExited -eq $true -and $PortFree
}

function Start-FixtureWebViewApplication(
    [hashtable]$Policy, [scriptblock]$RequireFresh, [scriptblock]$Configure,
    [scriptblock]$SetEnvironment, [scriptblock]$Launch
) {
    if ($Policy.configureAttempted) { throw 'The current fixture already attempted WebView policy configuration.' }
    & $RequireFresh
    $Policy.configureAttempted = $true
    & $Configure
    $Policy.configured = $true
    & $SetEnvironment
    $Policy.launchAttempted = $true
    & $Launch
}

function Invoke-FixtureWebViewInspection(
    [System.Diagnostics.Process]$Application, $Identity, [scriptblock]$Inspect, [scriptblock]$VerifyGui
) {
    if (-not $Identity.verified) { throw "Launched GUI process identity was not verified: $($Identity.reason)." }
    $Application.Refresh()
    if ($Application.HasExited) { throw 'The original GUI exited before its token was inspected.' }
    $creationTime = $Application.StartTime.ToFileTimeUtc().ToString([Globalization.CultureInfo]::InvariantCulture)
    $processId = $Application.Id.ToString([Globalization.CultureInfo]::InvariantCulture)
    & $Inspect $processId $creationTime
    $Application.Refresh()
    if ($Application.HasExited) { throw 'The original GUI exited during token inspection.' }
    & $VerifyGui
}

function Complete-FixtureWebViewPolicy(
    [hashtable]$Policy, [string]$Snapshot, [bool]$OriginalClosed,
    [System.Management.Automation.ErrorRecord]$PrimaryError, [string[]]$CleanupErrors,
    [scriptblock]$Restore, [scriptblock]$Preserve
) {
    $result = @{ restored = $false; withheld = $false; errors = @($CleanupErrors) }
    if (-not $Policy.configureAttempted) { return $result }

    if (Test-Path -LiteralPath $Snapshot -PathType Leaf) {
        if (-not $Policy.launchAttempted -or $OriginalClosed) {
            try {
                & $Restore
                $result.restored = $true
            } catch { $result.errors += 'WebView policy restoration: ' + $_.Exception.Message }
        } else {
            $result.withheld = $true
            $result.errors += 'WebView policy preserved because the original GUI launch or its exit/port release is unconfirmed.'
        }
    } elseif ($Policy.configured) {
        $result.errors += 'The configured original WebView policy snapshot disappeared; restoration is unconfirmed.'
    }
    try {
        $requireComplete = -not $PrimaryError -and $result.errors.Count -eq 0 -and $result.restored
        & $Preserve $requireComplete
    } catch { $result.errors += 'WebView policy receipt preservation: ' + $_.Exception.Message }
    return $result
}

function Assert-FixtureWebViewSucceeded([System.Management.Automation.ErrorRecord]$PrimaryError, [string[]]$CleanupErrors, [bool]$PolicyRestored) {
    if ($PrimaryError) { throw $PrimaryError }
    if ($CleanupErrors.Count) { throw ($CleanupErrors -join '; ') }
    if (-not $PolicyRestored) { throw 'Successful GUI acceptance requires confirmed original WebView policy restoration.' }
}

function Assert-FixtureWebViewEnvironmentRestoration([string]$FixtureRoot) {
    if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or $env:OS -ne 'Windows_NT' -or -not $env:RUNNER_TEMP) { throw 'Environment restoration acceptance requires a disposable GitHub-hosted Windows runner.' }
    Test-FixtureWebViewEnvironmentRestoration $FixtureRoot
}

function Test-FixtureWebViewEnvironmentRestoration([string]$FixtureRoot) {
    $paths = @{ WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS = 'Env:WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS'; WEBVIEW2_USER_DATA_FOLDER = 'Env:WEBVIEW2_USER_DATA_FOLDER' }
    $original = @{}
    foreach ($name in $paths.Keys) {
        $original[$name] = Get-FixtureWebViewEnvironmentEntry $name
    }
    $receipt = [ordered]@{ policy = 'webview-env-provider-restoration-v2'; powershellVersion = $PSVersionTable.PSVersion.ToString(); status = 'running'; cases = @(); originalEnvironmentRestored = $false; scope = 'Only the two known Env-provider entries. The synthetic exception is not an actual Start-Process failure.' }
    $firstError = $null
    $restoreFailed = $false
    $environmentTouched = $false
    try {
        if ($PSVersionTable.PSVersion -lt [version]'7.5') { throw 'Environment restoration acceptance requires PowerShell 7.5 or later for present empty-string support.' }
        $states = @(@{ label = 'absent'; existed = $false; value = $null }, @{ label = 'empty'; existed = $true; value = '' }, @{ label = 'text'; existed = $true; value = 'synthetic-original-webview-value' })
        $environmentTouched = $true
        foreach ($name in $paths.Keys) {
            foreach ($state in $states) {
                foreach ($mode in @('normal', 'synthetic-exception')) {
                    $case = [ordered]@{ key = $name; testPriorState = $state.label; mode = $mode; syntheticExceptionObserved = $false; status = 'running'; originalEnvironmentRestored = $false }
                    $caseError = $null
                    $synthetic = [System.InvalidOperationException]::new('Synthetic fixture launch-path exception')
                    try {
                        Restore-FixtureWebViewEnvironmentEntry $name $state
                        try {
                            Restore-FixtureWebViewEnvironmentEntry $name @{ existed = $true; value = 'synthetic-webview-override' }
                            if ($mode -eq 'synthetic-exception') { throw $synthetic }
                        } catch {
                            if ($mode -eq 'synthetic-exception' -and $_.Exception -eq $synthetic) { $case.syntheticExceptionObserved = $true }
                            else { $caseError = $_ }
                        } finally {
                            try { Restore-FixtureWebViewEnvironmentEntry $name $state }
                            catch { if (-not $caseError) { $caseError = $_ } }
                        }
                        if ($mode -eq 'synthetic-exception' -and -not $case.syntheticExceptionObserved -and -not $caseError) { throw 'The synthetic exception did not enter the restoration path.' }
                    } catch { if (-not $caseError) { $caseError = $_ } }
                    finally {
                        $caseRestored = $true
                        foreach ($restoreName in $paths.Keys) {
                            try { Restore-FixtureWebViewEnvironmentEntry $restoreName $original[$restoreName] }
                            catch { $caseRestored = $false; $restoreFailed = $true; if (-not $caseError) { $caseError = $_ } }
                        }
                        $case.originalEnvironmentRestored = $caseRestored
                    }
                    $case.status = $(if ($caseError) { 'failed' } else { 'passed' })
                    $receipt.cases += [pscustomobject]$case
                    if ($caseError) { throw $caseError }
                }
            }
        }
        if ($receipt.cases.Count -ne 12) { throw 'All twelve environment-restoration cases are required.' }
    } catch { $firstError = $_ }
    finally {
        $finalRestored = $true
        if ($environmentTouched) {
            foreach ($name in $paths.Keys) {
                try { Restore-FixtureWebViewEnvironmentEntry $name $original[$name] }
                catch { $finalRestored = $false; $restoreFailed = $true; if (-not $firstError) { $firstError = $_ } }
            }
        }
        $receipt.originalEnvironmentRestored = $finalRestored
        $receipt.status = $(if ($firstError -or $restoreFailed) { 'failed' } else { 'passed' })
        try { $receipt | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath (Join-Path $fixtureRoot 'webview-environment-restoration.json') -Encoding utf8 }
        catch { if (-not $firstError) { $firstError = $_ } }
    }
    if ($firstError) { throw $firstError }
    if ($restoreFailed) { throw 'An environment-restoration operation failed.' }
}
