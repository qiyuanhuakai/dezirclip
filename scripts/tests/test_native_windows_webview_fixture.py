"""Behavior checks for the disposable NSIS WebView fixture."""
import base64
import os
from pathlib import Path
import shutil
import subprocess
import unittest

ROOT = Path(__file__).resolve().parents[2]
ENVIRONMENT = ROOT / "scripts/native-windows-webview-environment.ps1"


class WebViewFixtureBehaviorTests(unittest.TestCase):
    def check_powershell(self, assertions):
        shell = shutil.which("pwsh")
        if shell is None and os.name != "nt":
            self.skipTest("PowerShell is unavailable on this host")
        self.assertIsNotNone(shell, "Windows fixture checks require PowerShell")
        script = "$ErrorActionPreference = 'Stop'\n. $env:DZC_TEST_WEBVIEW_HELPER\n" + assertions
        encoded = base64.b64encode(script.encode("utf-16-le")).decode("ascii")
        result = subprocess.run(
            [shell, "-NoProfile", "-NonInteractive", "-EncodedCommand", encoded],
            env={**os.environ, "DZC_TEST_WEBVIEW_HELPER": str(ENVIRONMENT)},
            capture_output=True, text=True, encoding="utf-8", errors="replace", timeout=25,
        )
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_build_override_passes_the_production_windows_with_no_extra_arguments(self):
        self.check_powershell(r"""
$production = @{ app = @{ windows = @(
    [ordered]@{ label = 'main'; additionalBrowserArgs = '--production-only'; transparent = $true },
    [ordered]@{ label = 'preview'; visible = $false }
)}}
$override = New-FixtureWebViewBuildOverride $production
if ($override.bundle.createUpdaterArtifacts -ne $false) { throw 'Ignored fixture updater policy' }
$actual = ConvertTo-Json -InputObject $override.app.windows -Depth 8 -Compress
$expected = ConvertTo-Json -InputObject $production.app.windows -Depth 8 -Compress
if ($actual -cne $expected) { throw 'The build changed the production windows' }
$rejected = $false
try { New-FixtureWebViewBuildOverride @{ app = @{} } | Out-Null } catch { $rejected = $true }
if (-not $rejected) { throw 'Missing production windows were accepted' }
""")

    def test_environment_helper_restores_exact_values_and_rejects_other_entries(self):
        self.check_powershell(r"""
$keys = @('WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS', 'WEBVIEW2_USER_DATA_FOLDER')
$overrides = New-FixtureWebViewEnvironment 9222 'private-user-data'
if ($overrides.Count -ne 2 -or $overrides[$keys[0]] -cne '--remote-debugging-port=9222' -or
    $overrides[$keys[1]] -cne 'private-user-data') { throw 'Unexpected WebView overrides' }
foreach ($name in $keys) {
    foreach ($value in @($null, '', 'original Ư exactly')) {
        $exists = $null -ne $value
        $prior = @{ existed = $exists; value = $value }
        Restore-FixtureWebViewEnvironmentEntry $name $prior
        $saved = Get-FixtureWebViewEnvironmentEntry $name
        if ($saved.existed -ne $exists -or $saved.value -cne $value) { throw 'Incorrect prior state' }
        [Environment]::SetEnvironmentVariable($name, $overrides[$name], 'Process')
        Restore-FixtureWebViewEnvironmentEntry $name $saved
        $after = Get-FixtureWebViewEnvironmentEntry $name
        if ($after.existed -ne $exists -or $after.value -cne $value) { throw 'Original state was lost' }
    }
}
$env:DZC_UNRELATED = 'untouched'
foreach ($action in @(
    { Get-FixtureWebViewEnvironmentEntry 'DZC_UNRELATED' },
    { Restore-FixtureWebViewEnvironmentEntry 'DZC_UNRELATED' @{ existed = $false } },
    { New-FixtureWebViewEnvironment 80 'private-user-data' },
    { New-FixtureWebViewEnvironment 9222 ' ' }
)) {
    $rejected = $false
    try { & $action | Out-Null } catch { $rejected = $true }
    if (-not $rejected) { throw 'Unrelated input was accepted' }
}
if ($env:DZC_UNRELATED -cne 'untouched') { throw 'Unrelated environment was modified' }
""")

    def test_hint_retains_original_process_identity_without_claiming_an_unverified_path(self):
        self.check_powershell(r"""
$original = [System.Diagnostics.Process]::GetCurrentProcess()
$unknown = Get-OriginalGuiHint $original 'unverified' $null
if ($unknown.processId -ne $original.Id -or $unknown.hasExited -ne $false -or
    $unknown.pathFromVerifiedIdentity -or $null -ne $unknown.mainWindowHandle -or
    $unknown.errors.Count -ne 0) { throw 'The original live process was not observed safely' }
$hint = Get-OriginalGuiHint $original 'verified' ([pscustomobject]@{ verified = $true; expectedPath = 'verified-fixture' })
if ($hint.pathFromVerifiedIdentity -cne 'verified-fixture' -or $hint.processId -ne $original.Id -or
    $hint.startTimeUtc -ne $unknown.startTimeUtc) { throw 'Verified hint changed original process identity' }
""")


    def test_fixture_browser_storage_stays_outside_the_uploaded_profile_root(self):
        self.check_powershell(r"""
$root = [IO.Path]::GetTempPath()
$first = New-FixtureWebViewPaths $root ('a' * 32)
$second = New-FixtureWebViewPaths $root ('b' * 32)
$underReport = $first.report + [IO.Path]::DirectorySeparatorChar
if (-not $first.profile.StartsWith($underReport) -or $first.policy.StartsWith($underReport) -or
    $first.browser.StartsWith($underReport) -or $first.browser -eq $second.browser) {
    throw 'WebView assets overlap the uploaded fixture or another scenario'
}
$rejected = $false
try { New-FixtureWebViewPaths $root '../escape' | Out-Null } catch { $rejected = $true }
if (-not $rejected) { throw 'Invalid scenario directory was accepted' }
""")

    def test_reuse_requires_original_exit_and_port_release_and_preserves_first_error(self):
        self.check_powershell(r"""
$exited = @{ hasExited = $true }
if (-not (Test-FixtureOriginalWebViewClosed $true $true $exited $true)) {
    throw 'Confirmed original process cannot release its fixture'
}
foreach ($reusable in @(
    (Test-FixtureOriginalWebViewClosed $false $true $exited $true),
    (Test-FixtureOriginalWebViewClosed $true $false $exited $true),
    (Test-FixtureOriginalWebViewClosed $true $true @{ hasExited = $false } $true),
    (Test-FixtureOriginalWebViewClosed $true $true $null $true),
    (Test-FixtureOriginalWebViewClosed $true $true $exited $false)
)) { if ($reusable) { throw 'Unconfirmed original process allowed reuse' } }
$primary = $null
try { throw 'first failure' } catch { $primary = $_ }
$observed = $null
try { Assert-FixtureWebViewSucceeded $primary @('cleanup failure') $false }
catch { $observed = $_.Exception.Message }
if ($observed -cne 'first failure') { throw 'Cleanup replaced the original failure' }
Assert-FixtureWebViewSucceeded $null @() $true
""")


    def test_environment_restoration_checks_twelve_real_process_cases(self):
        self.check_powershell(r"""
$root = Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString('N'))
$null = New-Item -Path $root -ItemType Directory
$proof = Join-Path $root 'webview-environment-restoration.json'
$arguments = 'WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS'
$userData = 'WEBVIEW2_USER_DATA_FOLDER'
try {
    Restore-FixtureWebViewEnvironmentEntry $arguments @{ existed = $true; value = '' }
    Restore-FixtureWebViewEnvironmentEntry $userData @{ existed = $true; value = 'prior user data' }
    $env:RUNNER_ENVIRONMENT = 'self-hosted'
    $reason = $null
    try { Assert-FixtureWebViewEnvironmentRestoration $root }
    catch { $reason = $_.Exception.Message }
    if ($reason -notlike '*requires a disposable GitHub-hosted Windows runner*' -or (Test-Path -LiteralPath $proof)) {
        throw 'The hosted entry point ran on an ineligible runner'
    }

    # The same Env-provider matrix runs in this dedicated child process.
    Test-FixtureWebViewEnvironmentRestoration $root
    $receipt = Get-Content -LiteralPath $proof -Raw | ConvertFrom-Json
    if ($receipt.policy -cne 'webview-env-provider-restoration-v2' -or $receipt.status -cne 'passed' -or
        $receipt.powershellVersion -cne $PSVersionTable.PSVersion.ToString() -or
        -not $receipt.originalEnvironmentRestored -or $receipt.cases.Count -ne 12) {
        throw 'The restoration matrix did not produce complete passing evidence'
    }
    foreach ($key in @($arguments, $userData)) {
        foreach ($state in @('absent', 'empty', 'text')) {
            foreach ($mode in @('normal', 'synthetic-exception')) {
                $cases = @($receipt.cases | Where-Object {
                    $_.key -ceq $key -and $_.testPriorState -ceq $state -and $_.mode -ceq $mode
                })
                if ($cases.Count -ne 1 -or $cases[0].status -cne 'passed' -or
                    -not $cases[0].originalEnvironmentRestored -or
                    $cases[0].syntheticExceptionObserved -ne ($mode -eq 'synthetic-exception')) {
                    throw "Missing or invalid restoration case for $key $state $mode"
                }
            }
        }
    }
    $afterArguments = Get-FixtureWebViewEnvironmentEntry $arguments
    $afterUserData = Get-FixtureWebViewEnvironmentEntry $userData
    if (-not $afterArguments.existed -or $afterArguments.value -cne '' -or
        -not $afterUserData.existed -or $afterUserData.value -cne 'prior user data') {
        throw 'The original environment did not survive the matrix'
    }
} finally {
    if (Test-Path -LiteralPath $proof) { Remove-Item -LiteralPath $proof }
    Remove-Item -LiteralPath $root
}
""")


    def test_policy_launch_is_ordered_and_never_retries_a_start(self):
        self.check_powershell(r"""
$stages = @('fresh', 'configure', 'environment', 'launch')
foreach ($failure in @($stages) + @('none')) {
    $calls = [Collections.Generic.List[string]]::new()
    $state = @{ configureAttempted = $false; configured = $false; launchAttempted = $false }
    $fresh = { $calls.Add('fresh'); if ($failure -eq 'fresh') { throw $failure } }
    $configure = { $calls.Add('configure'); if ($failure -eq 'configure') { throw $failure } }
    $environment = { $calls.Add('environment'); if ($failure -eq 'environment') { throw $failure } }
    $launch = {
        $calls.Add('launch')
        if ($failure -eq 'launch') { throw $failure }
        [Diagnostics.Process]::GetCurrentProcess()
    }
    $process = $null
    $reported = $null
    try { $process = Start-FixtureWebViewApplication $state $fresh $configure $environment $launch }
    catch { $reported = $_.Exception.Message }
    $last = if ($failure -eq 'none') { 3 } else { [array]::IndexOf($stages, $failure) }
    if (($calls -join ',') -cne ($stages[0..$last] -join ',') -or
        $state.configureAttempted -ne ($last -ge 1) -or
        $state.configured -ne ($last -ge 2) -or
        $state.launchAttempted -ne ($last -eq 3)) {
        throw "Invalid policy stage order or state for $failure"
    }
    if ($failure -eq 'none') {
        if ($reported -or $process.Id -ne $PID) { throw 'The original Process was not returned' }
        $process.Dispose()
    } elseif ($reported -cne $failure -or $process) { throw "Incorrect launch failure for $failure" }
    if ($state.configureAttempted) {
        $reported = $null
        try { Start-FixtureWebViewApplication $state $fresh $configure $environment $launch | Out-Null }
        catch { $reported = $_.Exception.Message }
        if ($reported -notlike '*already attempted*' -or $calls.Count -ne ($last + 1)) {
            throw "Repeated launch or configuration was permitted after $failure"
        }
    }
}
""")

    def test_browser_discovery_requires_the_original_process_token(self):
        self.check_powershell(r"""
$original = [Diagnostics.Process]::GetCurrentProcess()
$calls = [Collections.Generic.List[string]]::new()
$verify = { $calls.Add('verify-gui') }
$inspect = {
    param($processId, $created)
    $calls.Add('inspect-token')
    $time = $original.StartTime.ToFileTimeUtc().ToString([Globalization.CultureInfo]::InvariantCulture)
    if ($processId -cne [string]$original.Id -or $created -cne $time) {
        throw 'Inspection was not bound to the original process instance'
    }
}
try {
    Invoke-FixtureWebViewInspection $original @{ verified = $true } $inspect $verify
    if (($calls -join ',') -cne 'inspect-token,verify-gui') { throw 'GUI discovery ran before token inspection' }
    $calls.Clear()
    $reason = $null
    try { Invoke-FixtureWebViewInspection $original @{ verified = $false; reason = 'wrong-image' } $inspect $verify }
    catch { $reason = $_.Exception.Message }
    if ($calls.Count -or $reason -notlike '*wrong-image*') { throw 'Wrong image entered GUI discovery' }
    $reason = $null
    try { Invoke-FixtureWebViewInspection $original @{ verified = $true } { throw 'wrong token' } $verify }
    catch { $reason = $_.Exception.Message }
    if ($calls.Count -or $reason -cne 'wrong token') { throw 'Token rejection did not stop GUI discovery' }
} finally { $original.Dispose() }

$runtime = [Diagnostics.ProcessStartInfo]::new((Join-Path $PSHOME $(if ($IsWindows) { 'pwsh.exe' } else { 'pwsh' })))
$runtime.UseShellExecute = $false
$runtime.CreateNoWindow = $true
$runtime.RedirectStandardInput = $true
foreach ($arg in @('-NoProfile', '-NonInteractive', '-Command', '$null = [Console]::ReadLine()')) {
    $runtime.ArgumentList.Add($arg)
}
$child = [Diagnostics.Process]::Start($runtime)
try {
    $reason = $null
    try {
        Invoke-FixtureWebViewInspection $child @{ verified = $true } {
            $child.StandardInput.Close()
            if (-not $child.WaitForExit(8000)) { throw 'The synthetic test child did not exit' }
        } $verify
    } catch { $reason = $_.Exception.Message }
    if ($calls.Count -or $reason -notlike '*exited during token inspection*') {
        throw 'The original process exit during inspection did not stop GUI discovery'
    }
    $reason = $null
    try { Invoke-FixtureWebViewInspection $child @{ verified = $true } { $calls.Add('inspect-token') } $verify }
    catch { $reason = $_.Exception.Message }
    if ($calls.Count -or $reason -notlike '*exited before its token was inspected*') {
        throw 'The already exited original process reached token inspection'
    }
} finally {
    if (-not $child.HasExited) { $child.Kill(); $child.WaitForExit() }
    $child.Dispose()
}
""")

    def test_policy_cleanup_requires_original_exit_and_preserves_incomplete_evidence(self):
        self.check_powershell(r"""
$snapshot = [IO.Path]::GetTempFileName()
$calls = [Collections.Generic.List[string]]::new()
$restore = { $calls.Add('restore') }
$preserve = { param([bool]$complete) $calls.Add("preserve:$complete") }
$policy = @{ configureAttempted = $true; configured = $true; launchAttempted = $true }
try {
    $report = Complete-FixtureWebViewPolicy $policy $snapshot $true $null @() $restore $preserve
    if (-not $report.restored -or $report.withheld -or $report.errors.Count -or
        ($calls -join ',') -cne 'restore,preserve:True') { throw 'Verified exit did not enable full restoration' }

    $calls.Clear()
    $report = Complete-FixtureWebViewPolicy $policy $snapshot $false $null @() $restore $preserve
    if ($report.restored -or -not $report.withheld -or $report.errors.Count -ne 1 -or
        ($calls -join ',') -cne 'preserve:False') { throw 'An uncertain launch was restored or marked complete' }

    $first = $null
    try { throw 'original GUI failure' } catch { $first = $_ }
    $calls.Clear()
    $report = Complete-FixtureWebViewPolicy $policy $snapshot $true $first @() {
        throw 'restore failure'
    } $preserve
    $observed = $null
    try { Assert-FixtureWebViewSucceeded $first $report.errors $report.restored }
    catch { $observed = $_.Exception.Message }
    if ($report.restored -or $report.errors[0] -notlike '*restore failure*' -or
        ($calls -join ',') -cne 'preserve:False' -or $observed -cne 'original GUI failure') {
        throw 'Cleanup lost the original failure or marked partial evidence complete'
    }

    $calls.Clear()
    $policy.launchAttempted = $false
    $report = Complete-FixtureWebViewPolicy $policy $snapshot $false $first @() $restore $preserve
    if (-not $report.restored -or ($calls -join ',') -cne 'restore,preserve:False') {
        throw 'Policy was not restored after failure before any launch'
    }
    Remove-Item -LiteralPath $snapshot
    $calls.Clear()
    $report = Complete-FixtureWebViewPolicy $policy $snapshot $true $null @() $restore $preserve
    if ($report.restored -or $report.errors[0] -notlike '*snapshot disappeared*' -or
        ($calls -join ',') -cne 'preserve:False') { throw 'A lost snapshot was treated as success' }

    $calls.Clear()
    $policy.configureAttempted = $false
    $policy.configured = $false
    $report = Complete-FixtureWebViewPolicy $policy $snapshot $false $first @('earlier cleanup') $restore $preserve
    if ($report.restored -or $report.errors.Count -ne 1 -or $calls.Count) {
        throw 'Cleanup touched policy before any configure attempt'
    }
} finally {
    if (Test-Path -LiteralPath $snapshot) { Remove-Item -LiteralPath $snapshot }
}
""")

if __name__ == "__main__":
    unittest.main()
