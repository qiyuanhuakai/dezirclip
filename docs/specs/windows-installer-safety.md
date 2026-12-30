# Windows system-setting ownership and safe upgrades

DezirClip records the exact registry type and raw bytes before it changes
`HKCU\Software\Microsoft\Clipboard\EnableClipboardHistory`,
`EnableCloudClipboard`, or Explorer's `DisabledHotkeys`. A previously missing
value is recorded as missing, rather than replaced by a guessed default.

Receipts live under
`HKCU\Software\io.github.qiyuanhuakai.dezirclip\SystemSettingsOwnership\v1`.
Each receipt is a versioned JSON document stored as `REG_BINARY`, containing
`original` (a raw value or null) and `expected` (the raw value DezirClip wrote).
Only these three fixed destinations can be changed; receipt contents cannot
redirect the restoration to another registry key. Clipboard contents are never
part of this ledger.

Each receipt is persisted before its target value changes. A mutex named
`Global\DezirClip.SystemSettingsOwnership.v1.<current-user-SID>` serializes all
DezirClip processes sharing the user's HKCU, including other Windows sessions.
The SID comes from the current process token; the protected DACL grants access
only to that SID and SYSTEM. Different users receive different names. The
implementation follows Microsoft's
[kernel object namespaces](https://learn.microsoft.com/en-us/windows/win32/termserv/kernel-object-namespaces)
and [CreateMutexW security contract](https://learn.microsoft.com/en-us/windows/win32/api/synchapi/nf-synchapi-createmutexw).
A failure leaves receipts available for
restoration and returns an error. Interrupted batches may retain some overrides
until restoration is retried. The implementation does not depend on Windows
registry transactions, which can be disabled or unavailable. Turning optimization off and uninstalling use the
same restore operation. It restores a value only while its current type and
bytes still match the application's expected value. A later change by the user,
another application, or system policy is preserved. Repeated startup calls
leave such changes alone. If the user confirms a Win+V repair after Explorer
lost the V entry, the interactive journal takes the current hotkeys as the new
restore point for that entry. Rollback restores the previous receipt. The
repair does not replace stale clipboard history or cloud receipts. Existing
settings that already match the requested setting are never claimed as
DezirClip's changes.

`set_clipboard_history(true)` releases only DezirClip's two clipboard
overrides by restoring owned originals; it leaves the Win+V optimization and its
receipt unchanged. It does not force Windows defaults over pre-existing
preferences. Turning history off records owned overrides without
changing unrelated hotkeys. No action deletes the unowned policy values
`DisallowClipboardHistory`, `AllowClipboardHistory`, or
`AllowCrossDeviceClipboard`. If those policies prevent Windows history, the
policy remains authoritative.

## Interactive confirmation and rollback

The GUI uses `begin_win_v_change(enable)`, which returns
`[changed, opaque_token]`. The token refers to a backend-only journal of this
request's successful writes to the three fixed values and their receipts.
Each field is claimed only after its write succeeds. Its original bytes are
read immediately before the write, and its expected bytes are the requested
write value, never a full after-operation snapshot. No raw registry journal is
accepted from the frontend. Pending journals are
limited to 16, and tokens are single use until application exit.

The independent MyGo desktop sends `desktop.system.win_v.get`,
`desktop.system.win_v.begin`, `desktop.system.win_v.finish`, and
`desktop.system.clipboard_history.set` over the local Host protocol. These
operations require a Desktop session with desktop history and privacy-write
permissions; they are advertised only on Windows. The Host uses the `dzc-platform` registry implementation.

The Host associates each pending Win+V journal with its originating connection.
Another connection cannot finish it, even if it knows the token. Disconnecting
attempts rollback through the same ownership checks. MyGo retains that connection
and sends health requests while the confirmation dialog is open, including after
a failed finish so that the caller can retry rollback. Successful confirmation
or cancellation closes the connection; closing the renderer also releases it.

`desktop.system.explorer.restart` uses the same desktop permissions. The shared
platform implementation validates the current desktop Shell process against
Windows' own Explorer executable and retains its process handle while stopping
it. It waits for shell recovery, starts Explorer only if Windows has not already
restarted it, and returns errors to the confirmation flow. It never terminates
other Explorer processes by executable name. Its native restart test is opt-in
and restricted to disposable GitHub-hosted Windows runners.

`desktop.system.admin.get` reports the Rust Host's Windows token elevation.
MyGo checks the Service's token because the Service performs paste. Querying
status does not request elevation or restart either process.

Confirming finishes the token with `finish_win_v_change(token, false)`.
Canceling or failing after begin uses the same command with `rollback: true`.
Rollback restores only values and receipts actually changed by that request,
and only if they still match the recorded expected state. A field that was not
written by this request is never restored, even if an external writer changed
it while begin was still running. For example, an already-unowned V is left
alone when another writer changes DisabledHotkeys to XV during the clipboard
history write; canceling restores this request's clipboard overrides without
removing the external X. An externally changed value on a field written earlier
in begin also remains external because the journal retains the application's
requested value as its expected state. Existing ownership and
newer user changes are preserved. Canceling a disable operation restores the
old active receipts rather than constructing fresh ownership from guessed values.
The toggle is disabled while its confirmation is pending.

A rejected begin does not provide a token; the GUI restores its hotkey and
saved preference without calling the inverse optimization operation. A partial
begin failure attempts its own scoped rollback before returning an error. This
covers both old-value cases: enabling with an unowned V then canceling restores
this request's clipboard overrides; disabling with an unowned V makes no writes
and does not accidentally disable Windows history in the error handler.
If recovery itself fails, write-ahead receipts remain available for retry; the
implementation does not claim filesystem-style atomicity for registry batches.
An old receipt is restored before its target value, whereas a newly created
receipt is removed only after restoring its target value. Each successful
rollback write also advances the token's expected state.
A retry can therefore finish an interrupted value/receipt pair without treating
its own partial progress as an external change; genuinely newer values still remain untouched.

## Installer contract

The current per-user installer is [mygo-installer.nsi](../../scripts/mygo-installer.nsi).
It receives the file inventory from [the bundle tool](../../tools/internal/bundle/nsis.go).
The installation directory must agree with both the registered location and
the owner and directory in `mygo-installation.ini` before uninstallation.

An in-place installation replaces the payload and leaves HKCU ownership intact.
The updater uses `/UPDATEPARENT=<pid>` and waits for the outgoing resident.
An explicit legacy `/UPDATE` uninstall also preserves the overrides for the
replacement. An ordinary silent `/S` uninstall still restores them.

Before an ordinary uninstall removes anything, it checks the desktop,
Service, CLI and native library for locks. It then waits for the installed
`dzc-service.exe --restore-system-settings`. This one-shot Windows entry runs
before the Host, profile access, capture or diagnostics. It takes the same
per-user lock and uses the same raw-value comparisons as the interactive
settings owner. It accepts no extra arguments. No Explorer restart is forced.

A missing, timed-out or failing helper stops the uninstall with exit code 2
and keeps the installation and registration available for repair or retry.
A malformed receipt is retained. An earlier restoration in the same batch
may already have succeeded. Retry processes the remaining receipts. If a
scanner opens a file during removal, the uninstaller retries that file and
keeps the Service until all other payload members have been removed.
Unrelated files, user profiles and the directory ownership marker survive.
Installations with a damaged receipt or missing helper can be repaired by
reinstalling a matching version before uninstalling. A damaged registry
receipt requires separate recovery of its original data.

Prior installers do not acquire the new uninstall behavior until replaced.
Upgrading in place carries existing receipts forward. Unowned registry
values cannot be reconstructed from the preference alone.

## Verification

- Rust tests in [system_settings.rs](../../crates/dzc-platform/src/system_settings.rs)
  cover exact command dispatch, missing originals, raw types, external edits,
  policies, concurrent changes, rollback and retry.
- The [installed package check](../../tools/internal/acceptance/restore_windows.go)
  runs only on disposable GitHub-hosted Windows machines. It preserves the
  fixture's initial registry values, seeds versioned receipts and checks
  overwrite, DLL lock, update handoff, missing helper, malformed receipt,
  repair and normal uninstall. It verifies a missing original, an externally
  changed cloud setting and the exact mixed-case hotkey string.
- [Windows interaction checks](../../scripts/tests/mygo-desktop-windows.ps1)
  exercise the real Win+V confirmation and cancellation UI and native input.
  They require an isolated interactive desktop. Do not run them on a daily
  profile.
