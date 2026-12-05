# Installer execution and acceptance checks shared by the Windows fixture and its tests.

function Run-Installer([string]$Path, [string[]]$Arguments, [string]$ExpectedSha256, [switch]$ExpectFailure) {
    $resolved = Resolve-RunnerFixturePath $Path -RequireFile
    $digest = (Get-FileHash -LiteralPath $resolved -Algorithm SHA256).Hash
    if ($ExpectedSha256 -and $digest -ne $ExpectedSha256) { throw 'Installer changed after its provenance was validated.' }
    $record = [ordered]@{ path = $resolved; sha256 = $digest; expectedSha256 = $ExpectedSha256; arguments = $Arguments; expectedFailure = $ExpectFailure.IsPresent; startedAt = [DateTime]::UtcNow.ToString('o'); status = 'running' }
    $runEvidence.installers += $record
    Save-RunEvidence
    $process = $null
    try {
        $process = Start-Process -FilePath $resolved -ArgumentList $Arguments -WindowStyle Hidden -PassThru
        $record.processId = $process.Id
        if (-not $process.WaitForExit(120000)) { throw 'Fixture installer timed out.' }
        $record.exitCode = $process.ExitCode
        if ($ExpectFailure) {
            if ($process.ExitCode -notin @(1, 2)) { throw "Expected an ordinary NSIS abort (1 or 2), received $($process.ExitCode)." }
        } elseif ($process.ExitCode -ne 0) { throw "Installer failed with $($process.ExitCode)." }
        $record.status = 'passed'
    } catch { $record.status = 'failed'; $record.error = $_.Exception.Message; throw }
    finally {
        if ($process -and -not $process.HasExited) { $process.Kill($true); $process.WaitForExit(20000) | Out-Null }
        $record.finishedAt = [DateTime]::UtcNow.ToString('o')
        Save-RunEvidence
    }
}

function Compare-RestoredDacl($Before, $After) {
    foreach ($snapshot in @($Before, $After)) {
        if ($null -eq $snapshot -or ($snapshot.controlFlags -isnot [int] -and $snapshot.controlFlags -isnot [long]) -or $snapshot.controlFlags -lt 0 -or $snapshot.controlFlags -gt 65535 -or ($snapshot.controlFlags -band 4) -eq 0) { throw 'A present DACL and integer descriptor flags are required.' }
        foreach ($name in @('ownerSid', 'groupSid')) {
            if ($snapshot.$name -isnot [string] -or $snapshot.$name.Length -gt 184 -or $snapshot.$name -cnotmatch '^S-1-(?:[0-9]+-)*[0-9]+$') { throw 'Canonical owner and group SID values are required.' }
        }
        if ($snapshot.daclBase64 -isnot [string] -or $snapshot.daclBase64.Length -gt 87380) { throw 'Bounded canonical DACL bytes are required.' }
        $decoded = [Convert]::FromBase64String($snapshot.daclBase64)
        if ($decoded.Length -lt 8 -or $decoded.Length -gt 65535 -or [Convert]::ToBase64String($decoded) -cne $snapshot.daclBase64) { throw 'Canonical nonempty DACL bytes are required.' }
    }
    $difference = $Before.controlFlags -bxor $After.controlFlags
    $autoInheritedAdded = $difference -eq 1024 -and ($Before.controlFlags -band 1024) -eq 0 -and ($After.controlFlags -band 1024) -ne 0
    $sameDacl = $Before.daclBase64 -ceq $After.daclBase64
    $sameOwner = $Before.ownerSid -ceq $After.ownerSid
    $sameGroup = $Before.groupSid -ceq $After.groupSid
    $verified = $sameDacl -and $sameOwner -and $sameGroup -and ($difference -eq 0 -or $autoInheritedAdded)
    $reason = if (-not $sameDacl) { 'dacl_binary_changed' } elseif (-not $sameOwner) { 'owner_changed' } elseif (-not $sameGroup) { 'group_changed' } elseif ($difference -ne 0 -and -not $autoInheritedAdded) { 'control_flags_changed' } elseif ($autoInheritedAdded) { 'auto_inherited_flag_added' } else { 'exact_descriptor_state' }
    return [pscustomobject][ordered]@{ verified = $verified; reason = $reason; daclBinaryIdentical = $sameDacl; ownerIdentical = $sameOwner; groupIdentical = $sameGroup; flagsBefore = $Before.controlFlags; flagsAfter = $After.controlFlags; flagsDifference = $difference; autoInheritedFlagAdded = $autoInheritedAdded }
}

function Wait-ActualProcessImage {
    param(
        [Parameter(Mandatory)][string]$ExpectedPath,
        [Parameter(Mandatory)][scriptblock]$ReadProcess,
        [scriptblock]$Delay = { param($Milliseconds) Start-Sleep -Milliseconds $Milliseconds },
        [ValidateRange(1, 10000)][int]$TimeoutMilliseconds = 2000,
        [ValidateRange(1, 1000)][int]$PollMilliseconds = 50,
        [ValidateRange(1, 201)][int]$MaximumAttempts = 41
    )
    $timer = [System.Diagnostics.Stopwatch]::StartNew()
    $result = [ordered]@{ expectedPath = $ExpectedPath; verified = $false; reason = 'image_path_unavailable'; timeoutMilliseconds = $TimeoutMilliseconds; maximumAttempts = $MaximumAttempts; attempts = @() }
    for ($attempt = 1; $attempt -le $MaximumAttempts; $attempt++) {
        try { $snapshot = & $ReadProcess }
        catch { $snapshot = [pscustomobject]@{ observedPath = $null; hasExited = $null; error = $_.Exception.GetType().FullName + ': ' + $_.Exception.Message } }
        $observed = $snapshot.observedPath
        $result.attempts += [pscustomobject]@{ attempt = $attempt; elapsedMilliseconds = $timer.ElapsedMilliseconds; processId = $snapshot.processId; observedPath = $observed; hasExited = $snapshot.hasExited; error = $snapshot.error; pathSource = $snapshot.pathSource }
        if ($snapshot.hasExited -eq $true) { $result.reason = 'process_exited'; break }
        if ($null -ne $observed -and $observed -cne '') {
            if ($observed -isnot [string] -or -not [string]::Equals($observed, $ExpectedPath, [System.StringComparison]::OrdinalIgnoreCase)) {
                $result.reason = 'unexpected_image_path'
                break
            }
            if ($snapshot.hasExited -is [bool] -and -not $snapshot.hasExited) {
                $result.verified = $true
                $result.reason = 'identity_verified'
                break
            }
            $result.reason = 'process_state_unavailable'
        }
        $remaining = $TimeoutMilliseconds - $timer.ElapsedMilliseconds
        if ($attempt -eq $MaximumAttempts -or $remaining -le 0) { break }
        & $Delay ([int][Math]::Min($PollMilliseconds, $remaining))
    }
    $result.elapsedMilliseconds = $timer.ElapsedMilliseconds
    return [pscustomobject]$result
}
