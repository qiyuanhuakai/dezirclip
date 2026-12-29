# DezirClip MyGo Native

This module builds the 0.4 desktop. It uses Go 1.27.3 and MyGo v1.0.0-beta.17 with [reviewed platform patches](../../docs/mygo-patches.md) listed in [mygo-toolkit.json](internal/buildinfo/mygo-toolkit.json). [Deziro UI v0.10.5](https://github.com/qiyuanhuakai/deziro-ui/releases/tag/v0.10.5) supplies native controls, drawing and presets. The application owns the clipboard workflow, layout, platform adapters and user preferences.

## Build and test

Run these commands from the repository root. See [build requirements](../../docs/ci.md) and [system dependencies](../../docs/LINUX_INSTALL.md).

```sh
go -C tools run -mod=readonly ./cmd/dzc-dev generate --check
(cd clients/go && go test ./...)
(cd frontends/dzc-surface && go test ./...)
go -C tools run -mod=readonly ./cmd/dzc-dev build
```

On Windows and Linux, keep `dzc-desktop` with the matching `dzc` and `dzc-service` in `artifacts/dzc-desktop/<target>`. On macOS use the signed app bundle with its Darwin helper and offline tools. An isolated Go executable cannot exercise the complete startup contract. For a safe preview, follow the [offline theme guide](../../docs/THEMES.md). Use synthetic data for fixtures.

## Code map

| Directory | Responsibility |
| --- | --- |
| [cmd/dzc-desktop](cmd/dzc-desktop) | Resident process, window lifecycle, shortcuts, history, settings, previews, dialogs and update handoff |
| [desktop](desktop) | Product state, selection, authorization boundaries, commands and layout |
| [surfaces](surfaces) | Quick paste and capture surfaces |
| [internal/desktop](internal/desktop) | Platform, runtime and host integration |
| [internal/windowappearance](internal/windowappearance) | Window material, clipping, input region and opaque fallback |
| [clients/go](../../clients/go) | Shared protocol and transport to the Rust backend |

Keep system gestures and focus in the platform adapters. Resolve authorization, capture ownership and data access through the backend. Theme changes must retain keyboard focus, drafts and scroll anchors. A hidden window must stop its animation work. Check [0.4 verification](../../docs/verification-v0.4.md) for the scope of the recorded checks.

[0.3 quick paste notes](https://github.com/qiyuanhuakai/dezirclip/blob/v0.3.3/frontends/dzc-surface/README.md) document the previous architecture.
