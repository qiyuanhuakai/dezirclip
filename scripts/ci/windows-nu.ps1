$ErrorActionPreference = 'Stop'
$archive = 'nu-0.116.0-x86_64-pc-windows-msvc.zip'
$sha = '745b165d847e34b5dea80c2cfc867383c02b907d288a59a44b25e39bcac14015'
$target = Join-Path $env:RUNNER_TEMP 'nu'
$zip = Join-Path $env:RUNNER_TEMP $archive
Invoke-WebRequest -Uri "https://github.com/nushell/nushell/releases/download/0.116.0/$archive" -OutFile $zip -MaximumRetryCount 3
if ((Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash -ne $sha) { throw 'Nushell digest mismatch' }
Expand-Archive -LiteralPath $zip -DestinationPath $target
$nu = @(Get-ChildItem -LiteralPath $target -Filter nu.exe -Recurse -File)
if ($nu.Count -ne 1 -or (& $nu[0].FullName --version) -ne '0.116.0') { throw 'Unexpected Nushell payload' }
Add-Content -LiteralPath $env:GITHUB_PATH -Value $nu[0].DirectoryName
