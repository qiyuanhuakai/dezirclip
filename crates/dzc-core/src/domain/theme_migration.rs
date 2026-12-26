//! Conservative, offline conversions. Never execute CSS or try to infer the
//! appearance of a selector from a substring of its name.
use super::{native::Material, valid_theme_id, ThemePackage};
use cssparser::{ParseError, Parser, ParserInput, Token};
use serde::Serialize;
use serde_json::{json, Value};
use std::collections::BTreeSet;

pub const MINIMAL: &[u8] = include_bytes!("../../../../design/minimal.theme.json");

#[derive(Debug, Serialize)]
pub struct Report {
    pub version: u32,
    pub material: Material,
    pub id: String,
    pub mapped: BTreeSet<String>,
    pub losses: BTreeSet<String>,
}

pub fn plan(
    mut theme: ThemePackage,
    id: Option<&str>,
    material: Option<Material>,
) -> Result<(ThemePackage, Report), String> {
    if !matches!(theme.version, 1 | 2) {
        return Err("Migration accepts only V1 CSS and V2 recipes. Use compile for V3.".into());
    }
    let suggestion = format!(
        "{}-v3",
        theme.id[..theme.id.len().min(45)].trim_end_matches('-')
    );
    let id = id.unwrap_or(&suggestion);
    if !valid_theme_id(id) || id == theme.id {
        return Err("choose a new valid theme ID distinct from the original".into());
    }
    let shell = theme.base.clone();
    let preferred = match shell.as_str() {
        "liquid-glass" => Material::LiquidGlass,
        "mica" => Material::Mica,
        "acrylic" => Material::Acrylic,
        _ => Material::Opaque,
    };
    let mut report = Report {
        version: theme.version,
        id: id.into(),
        material: material.unwrap_or(preferred),
        mapped: Default::default(),
        losses: Default::default(),
    };
    if theme.version == 1 {
        let mut recipe = ThemePackage::single(MINIMAL)?
            .recipe
            .ok_or("minimal palette unavailable")?;
        recipe["id"] = json!(id);
        recipe["name"] = json!(theme.name);
        recipe["author"] = json!(theme.author.as_deref().unwrap_or("Unknown"));
        recipe["license"] = json!(theme.license.as_deref().unwrap_or("NOASSERTION"));
        for mode in ["light", "dark"] {
            recipe["modes"][mode]["id"] = json!(id);
        }
        let omissions = map_css(&theme.css, &mut recipe, &mut report.mapped)?;
        report.losses.insert(format!("{omissions} unsupported CSS rules or declarations omitted. Unmapped roles use the minimal palette. Check contrast in both modes."));
        report.losses.insert("Selector cascade, fonts, transitions and CSS expressions do not transfer. Keep the original file.".into());
        theme.recipe = Some(recipe);
        theme.css.clear();
    } else {
        report
            .mapped
            .insert("Portable palette, components, both modes, and attribution preserved".into());
        report.losses.insert("V2 shell-specific rendering is replaced by the selected material and its opaque fallback.".into());
    }
    // Preserve the original geometry as an explicit suggestion; neither
    // this nor the palette is a hidden switch for the window material.
    theme.native = Some(
        serde_json::from_value(json!({"material":report.material,"extends":shell}))
            .map_err(|e| e.to_string())?,
    );
    theme.id = id.into();
    theme.version = 3;
    theme.base.clear();
    theme.validate()?;
    Ok((theme, report))
}

fn root_modes(list: &str) -> Option<&'static [&'static str]> {
    let mut modes = None;
    for part in list.split(',') {
        let part = part.trim();
        let suffix = part
            .strip_prefix(":root")
            .or_else(|| part.strip_prefix("body"))
            .unwrap_or(part);
        let suffix = suffix.strip_prefix(".theme-custom").unwrap_or(suffix);
        let next: &[&str] = match suffix {
            "" if !part.is_empty() => &["light", "dark"],
            ".light-mode" => &["light"],
            ".dark-mode" => &["dark"],
            _ => return None,
        };
        if modes.is_some_and(|old| old != next) {
            return None;
        }
        modes = Some(next);
    }
    modes
}

fn map_css(css: &str, recipe: &mut Value, mapped: &mut BTreeSet<String>) -> Result<usize, String> {
    let mut input = ParserInput::new(css);
    let mut parser = Parser::new(&mut input);
    let mut skipped = 0;
    while !parser.is_exhausted() {
        parser.skip_whitespace();
        let start = parser.position();
        let mut end = start;
        let mut block = false;
        while !parser.is_exhausted() {
            end = parser.position();
            match parser.next() {
                Ok(Token::CurlyBracketBlock) => {
                    block = true;
                    break;
                }
                Ok(Token::Semicolon) | Err(_) => break,
                _ => {}
            }
        }
        if !block {
            skipped += 1;
            continue;
        }
        let Some(modes) = root_modes(parser.slice(start..end)) else {
            skipped += 1;
            continue;
        };
        parser
            .parse_nested_block(|child| -> Result<(), ParseError<'_, ()>> {
                while !child.is_exhausted() {
                    child.skip_whitespace();
                    let from = child.position();
                    let mut to = from;
                    while !child.is_exhausted() {
                        to = child.position();
                        if matches!(child.next(), Err(_) | Ok(Token::Semicolon)) {
                            break;
                        }
                        to = child.position();
                    }
                    let raw = child.slice(from..to).trim();
                    if raw.is_empty() {
                        continue;
                    }
                    let Some((key, value)) = raw.split_once(':') else {
                        skipped += 1;
                        continue;
                    };
                    if let Some(role) = apply(key.trim(), value.trim(), modes, &mut recipe["modes"])
                    {
                        mapped.insert(format!("{} → {} ({})", key.trim(), role, modes.join(", ")));
                    } else {
                        skipped += 1
                    }
                }
                Ok(())
            })
            .map_err(|_| "css: cannot read declarations")?;
    }
    Ok(skipped)
}

fn apply(key: &str, raw: &str, modes: &[&str], out: &mut Value) -> Option<&'static str> {
    if key == "--dc-radius" {
        let radius = raw.strip_suffix("px")?.trim().parse::<f64>().ok()?;
        if !(0.0..=64.0).contains(&radius) {
            return None;
        }
        for &mode in modes {
            out[mode]["tokens"]["radius"] = json!(radius);
            out[mode]["recipes"]["card"]["default"]["radius"] = json!(radius);
        }
        return Some("radius");
    }
    let role = match key {
        "--dc-surface-window" => "background",
        "--dc-surface-panel" => "surface",
        "--dc-surface-raised" => "popup",
        "--dc-text-primary" => "text",
        "--dc-text-muted" => "muted",
        "--dc-text-on-accent" => "onAccent",
        "--dc-border" => "border",
        "--dc-accent" => "accent",
        "--dc-accent-hover" => "accentHover",
        "--dc-accent-soft" => "selected",
        "--dc-success" => "success",
        "--dc-warning" => "warning",
        "--dc-danger" => "danger",
        "--dc-focus" => "focus",
        _ => return None,
    };
    let hex = raw.strip_prefix('#')?;
    if !matches!(hex.len(), 6 | 8) || !hex.bytes().all(|b| b.is_ascii_hexdigit()) {
        return None;
    }
    for &mode in modes {
        let fields = &mut out[mode];
        fields["colors"][role] = json!(raw);
        if role == "accentHover" {
            fields["recipes"]["primaryButton"]["hover"] = json!({"fill":role});
        } else {
            fields["tokens"][role] = json!(raw);
        }
        if role == "surface" {
            fields["tokens"]["popupFallback"] = json!(&raw[..7]);
        }
    }
    Some(role)
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn portable_keeps_exact_recipe_and_css_conversion_does_not_leak_selector_values() {
        let css = r##"/* theme */ :root.theme-custom, body.theme-custom{ --dc-accent: #123456; --dc-radius: 12px; --dc-accent-hover: #321456}
            .dark-mode{--dc-accent:#abcdef} .unrelated:hover{--dc-accent:#feeefe} @media print{ :root{--dc-accent:#aaaaaa}}"##;
        let package=ThemePackage::parse(&serde_json::to_vec(&json!({"id":"demo","name":"Demo","format":"dezirclip-theme","version":1,"base":"mica","css":css})).unwrap()).unwrap();
        assert!(plan(package.clone(), Some("demo"), None).is_err());
        let (mut v3, report) = plan(package, Some("copy"), Some(Material::Opaque)).unwrap();
        let recipe = v3.recipe.clone().unwrap();
        let light = &recipe["modes"]["light"];
        assert_eq!(light["tokens"]["accent"], "#123456");
        assert_eq!(light["colors"]["accent"], "#123456");
        assert_eq!(
            light["recipes"]["primaryButton"]["hover"]["fill"],
            "accentHover"
        );
        assert_eq!(light["tokens"]["radius"], 12.);
        assert_eq!(recipe["modes"]["dark"]["colors"]["accent"], "#abcdef");
        assert!(!report.losses.is_empty());
        v3.native = None;
        v3.version = 2;
        v3.validate().unwrap();
        let (migrated, _) = plan(v3, None, Some(Material::Blur)).unwrap();
        assert_eq!(migrated.recipe.unwrap(), recipe);
        assert_eq!(migrated.native.unwrap().material, Material::Blur);
    }
}
