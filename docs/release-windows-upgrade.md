# Historical Windows release upgrade gate

The retired reusable workflow and its tests can be reviewed at
[`7cd1d8f`](https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/.github/workflows/release-windows-upgrade.yml).
The current Release workflow verifies the signed predecessor, installs the exact
candidate bytes and exercises upgrade, launch, reinstall and uninstall for both
desktop editions. Historical publication recovery still uses the original
upgrade job and its artifact identities. See [CI and release](ci.md).

The historical preparation verified eight signed updater assets and retained
a hashed input policy. The native jobs installed pinned predecessors
`0.1.20`, `0.2.0-alpha.1` and, in later runs, `0.2.0-alpha.2`. Each scenario
created a profile through the historical CLI and upgraded it in the same
directory with the original final installer. The alpha.1 path required source
`90ba996`, schema21 and a three-component inventory.

The gate compares the three installed programs with members extracted from that
same final NSIS archive. CLI and Service metadata come from their real programs;
Desktop metadata, profile identity and rendered retained history come from its
actual WebView. A synthetic pinned/tagged record and all five frozen preferences
must survive schema24 migration and the real final uninstaller. Typed external
clipboard settings and Explorer identities must remain unchanged. Acceptance
requires at least one active original Explorer before the final
upgrade; a headless runner without one fails instead of accepting empty snapshots.
Native clipboard writes and settings ownership acquisition are disabled in the GUI
bridge for these two upgrade scenarios.

All product execution is restricted to the disposable hosted Windows runner.
Each attempt retains its original inputs, raw observations and failure logs;
an incomplete observation cannot be sealed as a passing report. The aggregate
`windows-upgrade.json` binds both scenario reports to the same source, release,
policy and eight asset identities. It does not promote an update channel.

To reproduce the historical source and synthetic report checks, use a detached
checkout of the archived tooling revision.

```powershell
git worktree add --detach ../dezirclip-historical-windows-gate 7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a
Set-Location ../dezirclip-historical-windows-gate
node --test scripts/tests/release-windows-upgrade.node.mjs
python -I -B scripts/tests/release-windows-upgrade-ps.py
$tokens = $null; $errors = $null
[System.Management.Automation.Language.Parser]::ParseFile((Resolve-Path scripts/test-release-windows-upgrade.ps1), [ref]$tokens, [ref]$errors) | Out-Null
if ($errors.Count) { throw ($errors -join "`n") }
```
