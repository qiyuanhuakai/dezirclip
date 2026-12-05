# Build and installed-artifact checks for the native Windows fixture.

function Get-NsisApplicationProof([string]$Path) {
    $bytes = [System.IO.File]::ReadAllBytes($Path)
    $rawSha256 = [Convert]::ToHexString([System.Security.Cryptography.SHA256]::HashData($bytes))
    $unknown = '__TAURI_BUNDLE_TYPE_VAR_UNK'
    $nsis = [System.Text.Encoding]::ASCII.GetBytes('__TAURI_BUNDLE_TYPE_VAR_NSS')
    $ascii = [System.Text.Encoding]::ASCII.GetString($bytes)
    $offset = $ascii.IndexOf($unknown, [System.StringComparison]::Ordinal)
    if ($bytes.Length -lt 64 -or $bytes[0] -ne 0x4d -or $bytes[1] -ne 0x5a -or $offset -lt 64 -or $ascii.IndexOf($unknown, $offset + $unknown.Length, [System.StringComparison]::Ordinal) -ne -1) {
        throw 'Expected exactly one Tauri bundle-type placeholder in the compiled Windows GUI.'
    }
    # Tauri 2.12.3 patches this token for NSIS, then restores the build output.
    # Predict the exact packaged bytes without changing the compiled executable.
    [Array]::Copy($nsis, 0, $bytes, $offset, $nsis.Length)
    return [pscustomobject]@{
        rawSha256 = $rawSha256
        packagedSha256 = [Convert]::ToHexString([System.Security.Cryptography.SHA256]::HashData($bytes))
        patchOffset = $offset
    }
}
function Get-NsisCompilerInputs([string]$Script, [string]$Application, [string]$StagedBinary, [string]$ExpectedSha256, [ValidateSet('dzc.exe', 'dzc-service.exe')][string]$Destination = 'dzc.exe') {
    if ($ExpectedSha256 -notmatch '^[a-fA-F0-9]{64}$') { throw 'Expected a complete standalone CLI SHA-256.' }
    $text = [System.IO.File]::ReadAllText($Script)
    $main = [regex]::Matches($text, '(?m)^\s*!define MAINBINARYSRCPATH "([^"]+)"\s*$')
    if ($main.Count -ne 1 -or [System.IO.Path]::GetFullPath($main[0].Groups[1].Value) -ine [System.IO.Path]::GetFullPath($Application)) { throw 'NSIS did not select the proven GUI build.' }
    $entries = [regex]::Matches($text, ('(?im)^\s*File\s+/a\s+"/oname=' + [regex]::Escape($Destination) + '"\s+"([^"]+)"\s*$'))
    if ($entries.Count -ne 1) { throw 'Expected exactly one NSIS external helper input; investigate any bundler layout change.' }
    $source = [System.IO.Path]::GetFullPath($entries[0].Groups[1].Value)
    if ($source -ine [System.IO.Path]::GetFullPath($StagedBinary)) { throw 'NSIS selected a CLI source other than the exact staged sidecar.' }
    if ((Get-FileHash -LiteralPath $source -Algorithm SHA256).Hash -ne $ExpectedSha256) { throw 'NSIS selected a CLI other than the proven standalone build.' }
    [pscustomobject]@{ source = $source; destination = $Destination; sha256 = $ExpectedSha256; role = 'external-bin' }
}

function Get-InstalledApplicationProof([string]$Path, $Manifest) {
    $bytes = [System.IO.File]::ReadAllBytes($Path)
    if ([Convert]::ToHexString([System.Security.Cryptography.SHA256]::HashData($bytes)) -ne $Manifest.applicationSha256) { throw 'Installed GUI differs from the exact expected packaged bytes.' }
    $offset = [long]$Manifest.applicationPatchOffset
    $nsis = '__TAURI_BUNDLE_TYPE_VAR_NSS'
    if ($offset -lt 64 -or $offset -gt $bytes.Length - $nsis.Length -or [System.Text.Encoding]::ASCII.GetString($bytes, [int]$offset, $nsis.Length) -ne $nsis) { throw 'Installed GUI lacks the exact expected NSIS package marker.' }
    [Array]::Copy([System.Text.Encoding]::ASCII.GetBytes('__TAURI_BUNDLE_TYPE_VAR_UNK'), 0, $bytes, $offset, $nsis.Length)
    $rawSha256 = [Convert]::ToHexString([System.Security.Cryptography.SHA256]::HashData($bytes))
    if ($rawSha256 -ne $Manifest.applicationRawSha256) { throw 'Installed GUI does not match its original compiled build after the single documented NSIS token patch.' }
    return [pscustomobject]@{ rawSha256 = $rawSha256; patchOffset = $offset }
}

function Assert-CurrentBuildInfo($Info, [string]$Role, [string]$Version, [string]$Revision) {
    if ($Role -notin @('desktop', 'cli', 'service') -or $Version -notin @('0.2.0-alpha.1', '0.2.0-alpha.2') -or $Revision -cnotmatch '^[a-f0-9]{40}$') { throw 'Invalid independent build policy inputs.' }
    if ($null -eq $Info -or $Info.component -cne $Role -or $Info.component_version -cne $Version -or $Info.source_revision -cne $Revision -or $Info.build_id -cne ($Version + '@' + $Revision)) { throw 'Component build identity differs from the independent candidate policy.' }
    if ($Info.source_state -cnotin @('verified_checkout', 'modified_checkout') -or $Info.target -cne 'x86_64-pc-windows-msvc') { throw 'Component source provenance or target is unavailable.' }
    foreach ($field in @('metadata_version', 'database_schema_version')) {
        if ($Info.$field -isnot [int] -and $Info.$field -isnot [long]) { throw 'Build metadata fields must be JSON integers.' }
    }
    if ($Info.metadata_version -ne 1 -or $Info.database_schema_version -ne 24) { throw 'Component metadata or database schema differs from alpha.2 policy.' }
    foreach ($field in @('major', 'minor')) {
        if ($Info.protocol_version.$field -isnot [int] -and $Info.protocol_version.$field -isnot [long]) { throw 'Protocol fields must be JSON integers.' }
    }
    if ($Info.protocol_version.major -ne 1 -or $Info.protocol_version.minor -ne 0) { throw 'Component wire protocol differs from alpha.2 policy.' }
    $names = @('dzc-core', 'dzc-platform', 'dzc-protocol', 'dzc-host')
    if ($Role -eq 'service') { $names += 'dzc-service' }
    $linked = @($Info.linked_components)
    if ($linked.Count -ne $names.Count) { throw 'Actual linked inventory differs from alpha.2 policy.' }
    for ($index = 0; $index -lt $names.Count; $index++) {
        if ($linked[$index].component -cne $names[$index] -or $linked[$index].version -cne $Version) { throw 'Actual linked inventory differs from alpha.2 policy.' }
    }
}
function Assert-NsisCompilerInputManifest($Manifest) {
    if ($Manifest.schemaVersion -ne 5 -or $Manifest.nsisInputLayout -ne 'external-cli-and-service-v2') { throw 'Candidate NSIS input layout is invalid.' }
    $inputs = @($Manifest.nsisInputs)
    if ($inputs.Count -ne 1) { throw 'Candidate must retain exactly one external CLI compiler input.' }
    $cargo = @($Manifest.sidecarPreparation.binaryPaths | Where-Object { $_.role -eq 'external-bin' })
    if ($cargo.Count -ne 1 -or $cargo[0].sha256 -ne $Manifest.sidecarSha256 -or $Manifest.sidecarSha256 -notmatch '^[a-fA-F0-9]{64}$') { throw 'Candidate lacks a unique proven staged CLI.' }
    $input = $inputs[0]
    if ($input.role -ne 'external-bin' -or $input.destination -ne 'dzc.exe' -or $input.sha256 -ne $Manifest.sidecarSha256 -or [System.IO.Path]::GetFullPath($input.source) -ine [System.IO.Path]::GetFullPath($cargo[0].path)) { throw 'Candidate compiler input differs from the exact proven external CLI.' }
    $service = @($Manifest.sidecarPreparation.serviceHelper.binaryPaths | Where-Object { $_.role -eq 'external-bin' })
    $serviceInputs = @($Manifest.serviceInputs)
    if ($service.Count -ne 1 -or $serviceInputs.Count -ne 1 -or $Manifest.serviceSha256 -notmatch '^[a-fA-F0-9]{64}$' -or $service[0].sha256 -ne $Manifest.serviceSha256) { throw 'Candidate lacks a unique proven staged Service.' }
    $input = $serviceInputs[0]
    if ($input.role -ne 'external-bin' -or $input.destination -ne 'dzc-service.exe' -or $input.sha256 -ne $Manifest.serviceSha256 -or [System.IO.Path]::GetFullPath($input.source) -ine [System.IO.Path]::GetFullPath($service[0].path)) { throw 'Service compiler input differs from its standalone helper.' }
}

function Convert-GuiConfigurationJson($Manifest, [string]$ProfileDirectory, [string]$Marker, [bool]$AcquireOwnership, [bool]$VerifyCapture) {
    return (@{ expectedVersion = $Manifest.version; expectedBuildInfo = $Manifest.buildInfo; profileDirectory = $ProfileDirectory; marker = $Marker; acquireOwnership = $AcquireOwnership; verifyCapture = $VerifyCapture } | ConvertTo-Json -Depth 10)
}
