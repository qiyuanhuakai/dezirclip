---
name: dezirclip-theme
description: Create, migrate, inspect and preview DezirClip Native themes. Use for V3 JSON, Deziro UI resource packages, responsive application skins and existing V1 or V2 files.
---

# DezirClip themes for 0.4

Start in a new working directory. Keep the user's original files and notices. Return the finished theme, source project when applicable, and validation results. Never change the active theme, inspect real clipboard history or replace an installed file unless explicitly asked.

## Pick the deliverable

| Goal | Output |
| --- | --- |
| A design without external artwork | UTF-8 `.theme.json` with `format` set to `dezirclip-theme` and `version` set to 3 |
| Controls, icons and textures for multiple Native apps | `.dezirotheme` |
| Artwork and a DezirClip-specific responsive layout | `.dzctheme` |
| Revisions to existing themes | Retain the requested target version and keep an untouched original for rollback |

Use the user's installed `dzc`. On macOS call `"/Applications/DezirClip.app/Contents/Helpers/dzc"` for offline operations. The standalone Windows and Linux CLI can validate and pack. Use the matching desktop bundle's CLI to render. An older CLI might lack these commands. Report the actual version and any checks you could not run.

## Author and verify offline

```sh
dzc theme init --template minimal -o draft.theme.json
dzc theme validate draft.theme.json --json
dzc theme preview draft.theme.json --language en --time-ms 1000 --width 840 -o plain
```

Use `cove` for frosted cards, `folio` for opaque ruled rows, or `iris` to explore a self-contained design with custom geometry. Other template IDs are `mica`, `acrylic`, `retro`, `macos` (FlatWhite), `liquid-glass` and `scifi`. Change the outer ID to 1–48 lowercase ASCII letters and digits, with optional single hyphens between groups. Keep the readable name, source, authorship and license accurate. There are 32 slots for imports. A duplicate ID will fail.

1. Keep both light and dark modes in `recipe.modes`. Adjust semantic colors and component states together. Verify body text over actual composed fills, including disabled, focus, hover, pressed and selected states.
2. Set `native.material` to `opaque`, `blur`, `mica`, `acrylic` or `liquid-glass`. Provide legible opaque fallbacks. The optional geometry parent `native.extends` is independent of the material. Omit `base` and `css` on V3 files.
3. Inspect the `capabilities` object returned by `validate --json`. Use only the declared variants, targets, states, paint parameters, easing and expression inputs. Inspect the `fallbacks` and `minimumClient` fields. Runtime support depends on platform and user preferences.
4. Use `native.controls`, `typography` and `layers` inside the Native section. A layer uses `target`, `state` and `paint`. Card and section layers support the richer geometry, gradients, inset and outer shadows, textures and icons. Search, tabs and toolbars have smaller state and effect sets. Keep within 32 layers, 256 path commands, 16 gradient stops, 32 keyframes and 64 nodes per expression. Never add scripts, external resources or application logic.

## Package local art and layout

To try an indexed design, copy the repository's `design/airpost-express` example to a new directory and change its ID. With the layout enabled, `native.controls.cards = "ruled"` plus an explicit card order gives compact rows a separate line for metadata and commands. Put `leading` first for row numbers. Use an explicit `settings.order` with `single` or `columns` for a numbered directory. Preview both compact and regular history in the target client. Earlier V3 clients use their original compact rows and settings presentation. A window recipe radius suffices for rounded corners. Check diagonal resizing if using a custom outline.

```sh
dzc theme init --template iris --directory -o studio
dzc theme pack studio -o iris.dzctheme
dzc theme pack studio --strip-layout -o iris.dezirotheme
dzc theme validate iris.dzctheme --json
dzc theme validate iris.dezirotheme --json
dzc theme preview iris.dzctheme --width 1050 --time-ms 2400 -o wide
dzc theme preview iris.dzctheme --width 392 --height 560 --scale 1.5 --compact --dock top --no-blur --reduce-motion --time-ms 0 -o narrow
```

Edit `studio/theme.json` and `studio/layout.json`. The two packages above share an ID. Give them different IDs if both need to be installed. Pack to **new files outside the source tree**. Use `--strip-layout` only for a portable copy. The command generates the manifest, resource sizes and hashes. For separate `components.json`, move controls, layers or typography out of the Native section. Never define a field twice.

- Use offline `assets/` with short lowercase paths. Supported files are PNG, WebP and constrained SVG paths like the sample. Use only `xmlns` and `viewBox` on the SVG root, with paths using space-delimited absolute `M L Q C Z`. Keep all source and license notices. No external links, absolute paths, devices, symlinks or script.
- Up to 256 KiB of JSON combined. Archives are limited to 8 MiB, 32 MiB expanded and 128 files. Raster images are limited to 4096 pixels per side and 16,777,216 pixels combined. Limit SVG to 64 KiB.
- Preserve exactly one navigation and one history slot. Keep every card section and toolbar action. Use a narrow column, a wide rail or column, and a grid only on wide screens. Provide all settings sections. Keep privacy and destructive confirmations accessible. Quick Paste supports `list`, `ring` and `single-ring`.
- Check all ten scenes in light and dark. Compare both widths, especially keyboard focus, cropped text, tab overflow, input padding, selected rows, card actions and preview corners. `--language en|zh|tw` changes fixture language. Use `--watch` for one interactive scene without `-o`. Invalid edits leave the previous valid frame in view. Repack after editing a project. Use fixed timestamps for comparisons. A synthetic render cannot certify real desktop composition.

## Preserve older formats

For legacy CSS V1 edits use [Forest](assets/forest.theme.json). The importer accepts a restricted subset of CSS. Retain `base` and the original `css` string with proper JSON escaping. Keep both color modes. Do not add imports, URLs, fonts, external resources, scripts or executable expressions. Validate with the application parser.

For V1 and V2 migration, inspect the report first. Explicitly select a material and new ID. Review unmapped styles before installing a copy. A portable V2 file drops V3 drawing layers, typography, motion and layout. Preserve all notices. Assets cannot be silently removed from a package.

```sh
dzc theme migrate forest.theme.json --json
dzc theme migrate forest.theme.json --material mica --id forest-native -o forest-native.theme.json
dzc theme compile draft.theme.json --target v2 --id draft-v2 -o draft-v2.theme.json
dzc theme validate draft-v2.theme.json --json
```

To install an approved file use **Settings → Appearance → Import theme**. On Windows and Linux, `dzc theme import FILE` adds a file to a running matching Host without selecting it. `dzc theme export ID -o NEW_FILE` preserves the original. `dzc theme reset-layout` restores the standard arrangement while keeping the design. After an uncertain response inspect the result before attempting another write. [Detailed author guide](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.0-rc.1/docs/THEMES.md).
