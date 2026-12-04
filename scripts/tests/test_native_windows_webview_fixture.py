"""Behavior and remaining integration checks for the disposable NSIS WebView fixture."""
import base64
import os
from pathlib import Path
import re
import shutil
import subprocess
import unittest

ROOT = Path(__file__).resolve().parents[2]
UPGRADE = ROOT / "scripts/test-native-windows-upgrade.ps1"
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

class WebViewFixtureSourceTests(unittest.TestCase):
    def test_cloud_env_regression_is_guarded_bounded_and_has_no_launch(self):
        source = UPGRADE.read_text(encoding="utf-8")
        start = source.index("function Assert-FixtureWebViewEnvironmentRestoration {")
        end = source.index("function Convert-GuiConfigurationJson(")
        cloud = source[start:end]
        guard = cloud.index("requires a disposable GitHub-hosted Windows runner")
        self.assertLess(guard, cloud.index("$original = @{}"))
        self.assertIn("$env:GITHUB_ACTIONS -ne 'true'", cloud)
        self.assertIn("$env:RUNNER_ENVIRONMENT -ne 'github-hosted'", cloud)
        self.assertIn("$env:OS -ne 'Windows_NT'", cloud)
        self.assertIn("$PSVersionTable.PSVersion -lt [version]'7.5'", cloud)
        self.assertIn("powershellVersion = $PSVersionTable.PSVersion.ToString()", cloud)
        self.assertEqual(set(re.findall(r"label = '(absent|empty|text)'", cloud)), {"absent", "empty", "text"})
        self.assertIn("foreach ($mode in @('normal', 'synthetic-exception'))", cloud)
        self.assertIn("$receipt.cases.Count -ne 12", cloud)
        self.assertIn("finally {", cloud)
        self.assertEqual(cloud.count("Restore-FixtureWebViewEnvironmentEntry $restoreName $original[$restoreName]"), 1)
        self.assertEqual(cloud.count("Restore-FixtureWebViewEnvironmentEntry $name $original[$name]"), 1)
        self.assertNotRegex(cloud, r"(?m)^\s*(?:Start-Process|Start-Sleep|Remove-Item|&\s+node)\b")
        self.assertIn("The synthetic exception is not an actual Start-Process failure.", cloud)
        self.assertIn("if (-not $caseError) { $caseError = $_ }", cloud)
        self.assertIn("if (-not $firstError) { $firstError = $_ }", cloud)
        main = source[source.index("\ntry {\n    Assert-FixtureWebViewEnvironmentRestoration"):]
        self.assertLess(main.index("Assert-FixtureWebViewEnvironmentRestoration"), main.index("Initialize-SharedProfile"))
        self.assertLess(main.index("Assert-FixtureWebViewEnvironmentRestoration"), main.index("Run-Installer"))

    def test_policy_lifecycle_is_single_launch_and_failure_preserving(self):
        source = UPGRADE.read_text(encoding="utf-8")
        launch = source[source.index("function Invoke-ActualGui("):source.index("function Assert-Uninstalled {")]
        self.assertLess(launch.index("$policyAdapter fresh"), launch.index("$policyConfigureAttempted = $true"))
        self.assertLess(launch.index("$policyAdapter configure"), launch.index("$launchAttempted = $true"))
        self.assertLess(launch.index("$policyAdapter inspect"), launch.index("& node"))
        self.assertIn("$application.StartTime.ToFileTimeUtc()", launch)
        self.assertIn("if (-not $launchAttempted -or $originalClosed)", launch)
        self.assertIn("$policyRestoreWithheld = $true", launch)
        self.assertIn("} elseif ($policyConfigured) {", launch)
        self.assertIn("snapshot disappeared; restoration is unconfirmed.", launch)
        self.assertIn("'--require-complete'", launch)
        self.assertIn("Assert-FixtureWebViewSucceeded $primaryError $cleanupErrors $policyRestored", launch)
        self.assertEqual(launch.count("Start-Process -FilePath"), 1)
        self.assertIn("if ($primaryError) { throw $primaryError }", launch)



if __name__ == "__main__":
    unittest.main()
