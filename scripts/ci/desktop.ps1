$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$triple = rustc --print host-tuple
$bin = Join-Path $PWD "artifacts/dzc-desktop/$triple"
$tool = Join-Path $PWD 'dist/dzc-dev.exe'
$mode = $env:DZC_CI_MODE
if ($mode -eq 'windows-service-startup') {
    $env:CARGO_PROFILE_RELEASE_DEBUG = '2'
    $env:CARGO_PROFILE_RELEASE_STRIP = 'none'
    & $tool build
    Copy-Item -LiteralPath "target/$triple/release/dzc_service.pdb" -Destination $bin
} elseif ($mode -eq 'mygo-package') {
    & $tool build
} else {
    & $tool build --debug
}
cargo build --locked -p dzc-core --features fixture --example profile_fixture
cargo build --locked -p dzc-service --example windows_service_paste_acceptance
if ($mode -eq 'windows-service-startup') {
    powershell.exe -NoProfile -NonInteractive -STA -ExecutionPolicy Bypass -File scripts/tests/mygo-service-crash-stacks.ps1 -Desktop "$bin/dzc-desktop.exe"
    exit $LASTEXITCODE
}
if ($mode -eq 'native-file-drag') {
    & $tool test desktop --desktop-dir $bin --scenario windows-drag
    exit $LASTEXITCODE
}
cargo build --locked -p dzc-platform --features ipc --example ipc_protocol_fixture --example native_crash_fixture --example video_preview_fixture
powershell.exe -NoProfile -NonInteractive -STA -ExecutionPolicy Bypass -File scripts/tests/test-service-process-receipt.ps1
& $tool test integration --desktop-dir $bin
& $tool test unit --scenario delayed-wheel
$checks = @(
    'offline-preview','windows-viewer','windows-explorer','windows-service','windows-crash','windows-hook','windows-leases',
    'windows-paste','windows-drag','windows-main','windows-symbols','windows-lifecycle','windows-tray','windows-rich',
    'windows-quick','windows-middle','windows-recover','windows-wake','windows-wallpaper','windows-elevation',
    'windows-installed-elevation','windows-disabled','windows-quit','windows-capture','windows-preview'
)
& $tool test desktop --desktop-dir $bin --scenario ($checks -join ',')
if ($mode -eq 'mygo-package') {
    & $tool package desktop --target $env:DZC_TARGET --revision $env:GITHUB_SHA --out "$env:RUNNER_TEMP/mygo"
}
