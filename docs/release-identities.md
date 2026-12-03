# Historical release identity receipts

The retired identity collector and its tests can be reviewed at
[`7cd1d8f`](https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/.github/workflows/release-identities.yml).
The current Release workflow validates the exact executable members of each
desktop package and obtains native Windows and Linux runtime receipts before
sealing the candidate. Shared package validation, profile isolation and
bounded diagnostic helpers are used by those checks. See [CI and release](ci.md).

The historical collector operated on the original draft archives. Its four jobs neither
rebuild products nor substitute the compatible standalone CLI for a desktop
sidecar. Each standalone archive is checked against its checksum, and each of
the ten desktop containers is extracted independently. Every final member has
its own relative path, size and SHA-256; AppImage, Debian, RPM and Flatpak bytes
are not assumed equal after packaging or RPATH changes. AppImage extraction
locates its bounded SquashFS superblock and does not execute the AppImage runtime.
Flatpak import uses a disposable OSTree repository, without installation of the
application, and metadata executes against the matching final Platform runtime.
Its extracted files and metadata remain read-only. A separate disposable writable
`var` mount supplies the `tmp` and `lib` directories required by `flatpak build`,
including when its `--readonly` option is enabled.
Nested Flatpak also receives five empty synthetic `/sys` directories for its
standard bind setup; the collector does not expose the host's sysfs tree.

CLI `build-info --json` and Service `--build-info` output are captured directly.
Desktop metadata comes from the actual WebView's existing `get_build_info`
bridge, using CDP on Windows and WebKitWebDriver on Linux. The collector does
not synthesize BuildInfo or change its target. Every role must report the exact
clean tag source, version, target, schema24, protocol1.0 and linked inventory
(Core/Platform/Protocol/Host, plus Service for that role).

The existing Windows ARM build remains a cross build. Its original bytes are
downloaded to `windows-11-arm`, their PE ARM64 machine is checked, and only
successful native Python, CLI, Service and Desktop execution produces a native
receipt. Failure blocks the gate; it never falls back to invented static JSON.
The runner is listed in GitHub's [official hosted runner reference](https://docs.github.com/en/actions/reference/runners/github-hosted-runners).
Linux ARM likewise requires the matching actual native runner.

Linux product processes run under separate user/PID/net/IPC/UTS namespaces,
private HOME, DBus, Xvfb and an explicit Secret Service seeded with a fixed
synthetic QA key. The QA helper refuses an existing credential and verifies
its marker, owner, mode and socket boundary. An inherited seccomp filter denies
`add_key`, `request_key` and `keyctl` before any product process starts. Native
safe-invalid probes must see EPERM and an allowed getpid; pure tests also check
the AArch64 and x32 instruction paths. The AArch64 syscall constants follow the
Linux [generic syscall UAPI](https://github.com/torvalds/linux/blob/master/include/uapi/asm-generic/unistd.h)
and [audit ABI definitions](https://github.com/torvalds/linux/blob/master/include/uapi/linux/audit.h).
Windows execution is restricted to matching disposable GitHub-hosted runners,
with a new profile beneath RUNNER_TEMP. Downloaded Windows products receive
only an OS/profile environment, not Actions or publishing credentials. Service
metadata does not start a standalone service. Startup of the real Desktop may
initialize its private capture host; there is no native clipboard test command.

Each original report records the actual run URL, job number, source, runner,
asset digest and member digests with actual JSON. Reading this run's job identity
metadata uses only `contents: read` and `actions: read`; it does not fetch CI
diagnostics or logs. Reports are printed with a 256 KiB bound and preserved in
`release-identities-<target>-attempt-<attempt>` Actions artifacts. Attempts retain
separate names so an earlier failure is not overwritten. The aggregate artifact
`release-identities-provenance-attempt-<attempt>` binds all four original report
hashes into the acceptance controller's four standalone and ten container
receipts, without adding anything to the 24 public assets.

To reproduce the historical source and synthetic report checks, use a detached
checkout of the archived tooling revision. The Linux mount and syscall cases
require the corresponding native Linux facilities.

```powershell
git worktree add --detach ../dezirclip-historical-identity-gate 7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a
Set-Location ../dezirclip-historical-identity-gate
python -I -B -m unittest discover -s scripts/tests -p test_release_identities.py -v
python -I -B -m unittest discover -s scripts/tests -p test_release_identity_inputs.py -v
python -I -B -m unittest discover -s scripts/tests -p test_release_identity_windows_env.py -v
node --check scripts/release-identity-desktop.mjs
cargo check --locked -p dzc-platform --example release_receipt_preseed
```
