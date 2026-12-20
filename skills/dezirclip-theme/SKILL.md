---
name: dezirclip-theme
description: Create or revise DezirClip Native V3, portable V2 and legacy CSS V1 themes, including light and dark materials, controls, geometry and interaction states.
---

# DezirClip themes

Deliver a UTF-8 `.theme.json` file for DezirClip → Settings → Appearance → Import theme. Keep the existing format when revising a theme unless the user requests a migration. Write to the requested destination or the task output directory. Apply a theme only when asked.

## Native V3 and portable V2

For new MyGo Native designs, use `dzc theme init --template cove --output my.theme.json` for a translucent window or `--template folio` for an opaque surface. RC.3 also includes `--template scifi` for a gridded console. Use new output paths. If the target is beta.17, deliver a V2 copy. Keep V1 for existing CSS designs. The combined limit is 32 imported files of at most 256 KiB each.

1. Use a unique lowercase, hyphen-separated ID and a readable name. Preserve authorship and license notices. Keep the compiled `recipe` and its light and dark modes. Check colors for normal, hover, selected, pressed, disabled and focus states. The outer file uses `format: "dezirclip-theme"` and `version: 3`.
2. Choose `native.material` from `opaque`, `blur`, `mica` or `liquid-glass`. Supply opaque fallback colors. Omit the outer `base`. Optional `native.extends` inherits geometry from one of the six older preset IDs listed below.
3. Set `native.controls` using `toggle` (switch, split, check, binary), `toolbar` (button, circle, bare, console), `search` (field, capsule, underline), `tabs` (segment, pill, line) and `cards` (card, floating, ruled). Density accepts compact, regular or relaxed. Keep `transitionMs` within 0–500.
4. Use the template's `native.layers` for strokes, independent corners and shadows. On card and section layers, `chamfer` takes a size from 1 to 16 and a color role for the marks. At most 32 layers may reference local color roles. Keep the document offline and declarative. Do not add scripts, network assets or arbitrary layout logic.
5. Validate the final file. In a source checkout, `pnpm run theme:preview -- my.theme.json preview-output` renders the actual MyGo UI using fixture history and a new output directory. Report the limits of simulated wallpaper blur and Tauri's portable fallback.
6. When targeting older clients, run `dzc theme compile my.theme.json --target v2 --id my-theme-v2 --output my-theme-v2.theme.json`. This preserves the portable recipe and compatible shell while dropping Native shapes, layers, density and motion. Validate the V2 output separately and keep the original V3 file.

## Legacy CSS V1

Start with [Forest](assets/forest.theme.json).

- `format: "dezirclip-theme"`, `version: 1`.
- `id`: 1–48 characters matching `^[a-z0-9]+(?:-[a-z0-9]+)*$`; imports refuse an existing ID, so give revisions a new ID or remove the old imported theme first. Stored selection is `custom:<id>`.
- `name`: 1–80 printable Unicode characters. Optional `author` (80) and `description` (240). Unknown fields are rejected.
- `base`: `mica`, `acrylic`, `liquid-glass`, `retro`, `macos` or `scifi`, used for the native window material. Imported CSS owns the visual design and does not inherit that built-in theme's selectors. `macos` is a visual name, not platform support.
- `css`: nonempty stylesheet text. Maximum package size 256 KiB; at most 32 imported themes.

Build the package with a JSON serializer so CSS newlines and quotes are escaped correctly. Do not write a palette-only `modes` field.

### Write the CSS design

The runtime adds `.theme-custom` to both `html` and `body`, and `.light-mode` / `.dark-mode` for the current mode. Scope your rules to `.theme-custom`; define root variables with `:root.theme-custom` and provide a `.dark-mode` counterpart. Native material selection and the app's `--surface-opacity` control remain separate.

New shared controls consume the following semantic variables. Define them in both modes, then add CSS for the desired shapes, materials and states. Legacy controls still use aliases such as `--bg-window`, `--text-primary`, `--border-dark`, `--accent-color` and `--icon-btn-*`; the starter demonstrates those mappings.

| Role | Tokens |
| --- | --- |
| Surfaces | `--dc-surface-window`, `--dc-surface-panel`, `--dc-surface-raised`, `--dc-surface-input`, `--dc-surface-hover`, `--dc-surface-active` |
| Text | `--dc-text-primary`, `--dc-text-secondary`, `--dc-text-muted`, `--dc-text-on-accent` |
| Borders | `--dc-border`, `--dc-border-strong` |
| Accent | `--dc-accent`, `--dc-accent-hover`, `--dc-accent-soft` |
| Status | `--dc-success`, `--dc-warning`, `--dc-danger`, `--dc-info` |
| Geometry | `--dc-radius` (a CSS length) |

Use shared component/state variables before adding selector overrides. Do not solve every control with `!important`. Preserve user-assigned tag colors (`data-tag` elements); do not flatten them into one accent. Keep list virtualization and fixed/flexible container sizing intact. Prefer window/panel-level material; avoid a separate backdrop blur on every history or tag card. Honor `prefers-reduced-motion` where animation is added.

No external resources: do not use `@import`, `@font-face`, `@namespace`, `@document`, `url()`, `src()`, `image-set()` or vendor variants, including escaped spellings. No remote/local/data URLs, scripts or image/font assets. Gradients, shadows, CSS shapes, `calc()`, custom properties, media/container rules and interaction states can express the design locally.

## Validate and review

Use the application's authoritative parser without importing or opening history:

```text
dzc theme validate /absolute/path/to/my.theme.json --json
```

If installed `dzc` predates this command, use a current source build or matching release. In a source checkout, `cargo run --locked -p dzc-cli --bin dzc -- theme validate /absolute/path/to/my.theme.json --json` runs the same parser. Never claim a JSON-only check proves CSS is safe. Check the contracts in `src/shared/lib/themePackage.ts`, `crates/dzc-core/src/domain/theme.rs` and `crates/dzc-core/src/domain/native_theme.rs`.

When application access and applying the theme are authorized, inspect history, tags, settings, menus, confirmation dialogs and Quick Paste in both modes, including hover/selected/focus states and transparency endpoints. Check readable contrast, clipping and narrow-window behavior. Otherwise deliver the package and the short import path. Browser screenshots demonstrate appearance; do not describe them as native desktop GPU measurements.
