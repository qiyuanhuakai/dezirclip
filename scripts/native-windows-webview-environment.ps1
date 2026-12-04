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

function Assert-FixtureWebViewSucceeded([System.Management.Automation.ErrorRecord]$PrimaryError, [string[]]$CleanupErrors, [bool]$PolicyRestored) {
    if ($PrimaryError) { throw $PrimaryError }
    if ($CleanupErrors.Count) { throw ($CleanupErrors -join '; ') }
    if (-not $PolicyRestored) { throw 'Successful GUI acceptance requires confirmed original WebView policy restoration.' }
}
