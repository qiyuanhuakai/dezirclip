# Local protocol v1

The desktop-specific methods in this document are private to the matching application and Host. Third-party clients should negotiate Protocol v1 capabilities. See [the public contract](../COMPATIBILITY.md).

## Public v1 methods

The [1.0 compatibility contract](../COMPATIBILITY.md) covers the following wire methods for clients with the corresponding permissions. Check `capabilities` on every session. The Host can withhold a method because of role, platform, privacy state, system permission or the requested grant.

| Area | Methods | Required permission | Conditions |
| --- | --- | --- | --- |
| Session and state | `hello`, `capabilities`, `health`, `service.status`, `surface.capabilities` | — | Start each connection with the handshake and read the granted permissions. |
| Changes | `events.subscribe` | — | Request events after the last sequence, with up to 60,000 ms of waiting. When `resync_required` is true, refresh state and history before using cached entries. |
| History summaries | `history.list`, `history.search`, `surface.history.list`, `surface.history.search` | `history_read` | Restricted summaries are subject to the current privacy policy. |
| History body | `history.get` | `history_body` | Ordinary text, code and URL bodies are limited to 65,536 characters. Check `truncated`. HTML and external attachments stay with the Host. |
| Surface page | `surface.history.page` | `history_read` | A delegated surface reader must supply the current service instance, privacy epoch and history revision. Refresh after a mismatch. |
| Copy | `clipboard.copy`, `surface.copy` | `clipboard_copy` | Requires a working clipboard provider. For a session-only entry include its service instance ID. |
| Paste | `surface.paste` | `clipboard_copy` and `clipboard_paste` | Requires both capabilities. The macOS Host does not offer this public method. A paste failure can occur after copying. |
| Surface control | `surface.activate`, `surface.dismiss` | `surface_control` | Requires activation support from the Host. |
| Privacy state | `privacy.get` | — | Check again when the privacy epoch changes. |
| Privacy controls | `privacy.set`, `privacy.toggle`, `privacy.hotkey.get`, `privacy.hotkey.set` | `privacy_write` | Reading the shortcut also requires the write permission. |
| Service administration | `service.grant`, `service.revoke`, `service.stop`, `service.handoff` | `service_manage` | Handoff additionally requires platform support. |

A dash means no separate permission beyond the authenticated session. Grants can expire or be revoked. When a connection closes, start a new session and fetch current state. Never replay an operation with an unknown outcome. The [permission names](schema/capabilities.schema.json), [event bounds](schema/events.schema.json) and [request definitions](schema/envelope.schema.json) are part of the wire contract.

This table defines method names and behavior where available. It grants no credentials. The private bootstrap, process identity checks, `desktop.*` methods and helper ABI belong to a matching build. The standalone [MCP server](../docs/cli.md#原生只读-mcp) uses a separate read-only stdio contract.

## Private desktop operations

The authenticated Desktop may copy native file drops with `desktop.files.drop`
or resolve a selected image/file card for a native copy drag with
`desktop.files.drag`. Both require the current service instance, privacy epoch,
Desktop control grant and clipboard-copy permission. Drag resolution returns
local paths only to the native Desktop. Sensitive cards require explicit reveal. Image
and archived-file exports use the existing revocable private export lifetime.
Native drag uses Windows OLE `CF_HDROP` or Linux GTK `text/uri-list`, with copy
as the only allowed action; cancellation never deletes original files or
injects a paste shortcut. File drops preserve the existing capture policy.
When the native Wayland compositor omits Data Control, the authenticated
Desktop can use `desktop.files.import` to record its user-initiated drop.
It keeps the local path validation, file-capture setting and original privacy
epoch. It returns whether the grouped file record was saved.

`desktop.clipboard.import.begin` authorizes an explicit front-window capture on
the same desktops. It checks the current instance and privacy epoch before the
native Desktop requests any clipboard data. The Desktop checks clipboard focus,
owner changes, and the KDE privacy format before passing the MIME representations
through `desktop.capture.write`. `desktop.clipboard.import.finish` consumes the
same connection's ticket. The Host uses the Wayland capture parser and the usual
history and privacy settings. Finishing without a body releases the ticket.

When the native Wayland session lacks Data Control, the authenticated Desktop
can request `desktop.clipboard.offer` for an ordinary selected history entry.
It requires clipboard-copy permission and the current instance and privacy
epoch. A session-bound snapshot contains the native MIME representations.
The focused Desktop window publishes them through its toolkit's clipboard.
The same offer channel supports generated emoji and managed favorites through
`desktop.window.emoji.offer`, and derived text through the transform, QR and
OCR offer methods. History-derived offers retain the selected entry's privacy
authorization. Protected entries stay on the existing revocable clipboard path. When
`desktop.quick.begin` returns `foreground_copy: true`, the client redeems the
one-shot ticket using `desktop.quick.offer` with the selected history revision.
It publishes the resulting MIME snapshot while the quick paste window still
has focus, then dismisses the window.

The Screenshot Portal can operate without a background clipboard writer.
When the Host advertises `desktop.screen.save`, the authenticated Desktop
redeems the portal capture token through that method. The Host applies the
original privacy capture ticket and the profile's history policy. The returned
`OperationResult.performed` reports whether the frame was saved.

`schema/*.schema.json` is the wire contract. From the repository root, run
`go -C tools run -mod=readonly ./cmd/dzc-dev generate protocol` to generate
Rust and Go DTOs, both offline schema bundles, settings metadata and the
supported Swift values. Typed integers declare their signedness
and storage width with `x-wire-integer`. Schema bounds are still applied separately.
Opaque fields such as `LibraryCounts.values` preserve their existing wire schema.
The Go tag catalog checks that each value fits an unsigned 64-bit count.
Swift checks the generated handshake
constraints when decoding or constructing those types. Run the generator
with `--check` to detect drift. Shared accepted/rejected messages live in
`fixtures/messages.json`; Rust and Go validate these against
the same schema before decoding DTOs. Existing CLI JSON and MCP JSON-RPC remain
separate interfaces.

Each frame is a four-byte unsigned big-endian byte count followed by one UTF-8
JSON value, at most 1 MiB. Zero lengths, incomplete frames, invalid UTF-8/JSON,
unknown methods and invalid parameters fail. Transport operations have bounded
deadlines. Requests/responses use matching nonempty request IDs. Optional
unknown fields are forward compatible; event data has a closed metadata shape
and cannot contain clipboard bodies. There is no multipart event payload.

The first request is `hello`. Major versions must match; minor versions and
optional capabilities are negotiated. An unknown required capability fails.
`client_role` is descriptive: it does not grant any permission. The Host maps
OS-authenticated current-user sessions and its own explicit grants to Core
authorization. Tokens are never emitted in errors or events. Summary messages
are distinct from trusted embedded database access.

Linux uses a 0700 current-user directory, a 0600 Unix-domain socket, a native
endpoint ownership lock and `SO_PEERCRED`. Windows uses a local-only named pipe
with a protected current-user DACL, first-instance protection, client token SID
and session validation after reading hello. Clients verify the server's user
identity too. Windows Go explicitly requests identification impersonation,
rather than the dependency's anonymous default. These controls do not promise
isolation from a malicious process already executing as the same OS user.
Linux peer UID/PID come from the kernel. Its display name only separates local
endpoint namespaces and is not evidence of a peer's graphical-session identity.
The Windows negative user/session comparisons are unit controls; they do not
claim an actual second Windows account/session was exercised locally.

The reusable Go client has no UI dependency. It uses a bounded synchronous call
at a time, validates responses and closes on transport/correlation failures.
Reconnection requires a new hello and an authoritative state refresh; event
delivery is not durable. A new Host instance resets its sequence under a new
instance ID, while Core owns durable history revision and privacy epoch.

The authenticated Desktop can advertise the optional `desktop.inline_snapshot`
capability in `hello`. The Host may include the snapshot JSON in `inline_json`
for bodies up to 32 KiB, with an all-zero `snapshot_id` and the original UTF-8
byte count. The client checks the instance, privacy epoch, byte count and result
schema before using the body. Older peers and larger snapshots use the original
session-bound descriptor and `desktop.snapshot.read` frames.

The Desktop can discover `desktop.backup.inspect` in its capability report.
Inspection uses the same file and privacy checks as backup preview. JSON backups
include up to ten non-protected preview rows. For a potential encrypted backup,
inspection returns an empty list and requests a passphrase through the format
flag. Authentication takes place during import. The existing JSON-only preview
method remains available to older clients.

The `desktop.backup.inspect_source` method also returns the SHA-256 digest of
the inspected file in `source_sha256`. Current desktop clients require that
value for replacement and send it as `expected_source_sha256` on
`desktop.backup.import`. The Host compares the digest to the bytes it will
parse and returns `backup_source_changed` if they differ. Legacy inspection
and import messages remain valid. Current clients can merge through Hosts that
only support legacy inspection.

## Transport interoperation

Run these commands at the repository root in a clean checkout. Use an explicit `.exe` suffix for the developer tool on Windows.

```sh
go -C tools build -mod=readonly -o ../dist/dzc-dev ./cmd/dzc-dev
cargo build --locked -p dzc-platform --features ipc --example ipc_protocol_fixture
dist/dzc-dev test integration --scenario service-interop
```

The Go client module uses embedded schemas and local transports. These tests use synthetic data. See the [build guide](../docs/ci.md) for the independent consumer and Apple checks.

A client may declare the PNG byte count during `desktop.capture.begin`. Send raw PNG chunks with just the outer transport encoding only if the Host confirms that form. Older peers keep the data URL. Maintain connection ownership, epoch and offset checks through finish and discard partial transfers after cancellation or a broken stream.
