use cssparser::{BasicParseErrorKind, ParseError, Parser, ParserInput, Token};
use serde::{Deserialize, Serialize};

// Only the original six geometry parents are valid in published V1–V3 files.
pub const LEGACY_BASES: &[&str] = &["retro", "mica", "acrylic", "liquid-glass", "macos", "scifi"];
#[path = "theme_archive.rs"]
pub mod archive;
#[path = "theme_json.rs"]
mod json;
#[path = "theme_layout.rs"]
pub mod layout;
pub const MAX_THEME_BYTES: usize = 256 * 1024;
pub const MAX_CUSTOM_THEMES: usize = 32;
pub const MAX_CSS_DEPTH: usize = 128;
#[path = "builtin_themes.rs"]
mod builtin_themes;
#[path = "native_theme.rs"]
pub mod native;
#[path = "theme_recipe.rs"]
mod portable_recipe;
#[path = "theme_migration.rs"]
pub mod migration;
pub use builtin_themes::{
    builtin_windows_backdrop, native_builtin_base, native_builtin_bytes, BUILTIN_THEMES,
    DEFAULT_BUILTIN_THEME,
};

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct ThemePackage {
    pub format: String,
    pub version: u32,
    pub id: String,
    pub name: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub author: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub description: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub source: Option<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub notices: Vec<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub license: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub layout: Option<layout::Layout>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub bundle: Option<archive::Bundle>,
    #[serde(default)]
    pub base: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub native: Option<native::NativeTheme>,
    #[serde(default)]
    pub css: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub recipe: Option<serde_json::Value>,
}

fn check_label(value: &str, maximum: usize, field: &str) -> Result<(), String> {
    if value.trim().is_empty()
        || value.chars().count() > maximum
        || value.chars().any(char::is_control)
    {
        return Err(format!(
            "theme {field} must contain 1..{maximum} printable characters"
        ));
    }
    Ok(())
}

pub fn valid_theme_id(id: &str) -> bool {
    !id.is_empty()
        && id.len() <= 48
        && id.split('-').all(|part| {
            !part.is_empty()
                && part
                    .bytes()
                    .all(|byte| byte.is_ascii_lowercase() || byte.is_ascii_digit())
        })
}

fn inspect_css<'i>(
    input: &mut Parser<'i, '_>,
    css: &'i str,
    depth: usize,
    declarations: bool,
    closing: Option<u8>,
) -> Result<bool, ParseError<'i, String>> {
    if depth > MAX_CSS_DEPTH {
        return Err(input.new_custom_error("theme CSS nesting exceeds 128 blocks".to_string()));
    }
    let mut has_content = false;
    let mut statement_start = true;
    loop {
        let start = input.position();
        let token = match input.next_including_whitespace_and_comments() {
            Ok(token) => token.clone(),
            Err(error) if matches!(error.kind, BasicParseErrorKind::EndOfInput) => {
                if closing.is_some()
                    && css.as_bytes().get(input.position().byte_index()).copied() != closing
                {
                    return Err(
                        input.new_custom_error("theme CSS contains an unclosed block".to_string())
                    );
                }
                break;
            }
            Err(error) => return Err(error.into()),
        };
        if token.is_parse_error() {
            return Err(input.new_custom_error("theme CSS contains an invalid token".to_string()));
        }
        match token {
            Token::WhiteSpace(_) => continue,
            Token::Comment(value) => {
                if !input.slice_from(start).ends_with("*/") {
                    return Err(input
                        .new_custom_error("theme CSS contains an unclosed comment".to_string()));
                }
                let marker = value.trim_start();
                let directive = marker
                    .strip_prefix('#')
                    .or_else(|| marker.strip_prefix('@'))
                    .and_then(|value| value.trim_start().split_once('='))
                    .map(|(name, _)| name.trim());
                if directive.is_some_and(|name| {
                    name.eq_ignore_ascii_case("sourceURL")
                        || name.eq_ignore_ascii_case("sourceMappingURL")
                }) {
                    return Err(input.new_custom_error(
                        "theme CSS cannot reference source maps or source URLs".to_string(),
                    ));
                }
                continue;
            }
            Token::QuotedString(_) => {
                let raw = input.slice_from(start).as_bytes();
                let slashes = raw[..raw.len().saturating_sub(1)]
                    .iter()
                    .rev()
                    .take_while(|byte| **byte == b'\\')
                    .count();
                if raw.len() < 2 || raw.first() != raw.last() || slashes % 2 != 0 {
                    return Err(
                        input.new_custom_error("theme CSS contains an unclosed string".to_string())
                    );
                }
            }
            Token::AtKeyword(name)
                if [
                    "import",
                    "font-face",
                    "namespace",
                    "document",
                    "-moz-document",
                ]
                .iter()
                .any(|blocked| name.eq_ignore_ascii_case(blocked)) =>
            {
                return Err(input.new_custom_error(format!("theme CSS cannot contain @{name}")));
            }
            Token::UnquotedUrl(_) => {
                return Err(
                    input.new_custom_error("theme CSS cannot contain resource URLs".to_string())
                );
            }
            Token::Function(name) => {
                if [
                    "url",
                    "src",
                    "image",
                    "image-set",
                    "-webkit-image-set",
                    "expression",
                ]
                .iter()
                .any(|blocked| name.eq_ignore_ascii_case(blocked))
                {
                    return Err(input.new_custom_error(format!(
                        "theme CSS cannot contain the resource function {name}()"
                    )));
                }
                input.parse_nested_block(|nested| {
                    inspect_css(nested, css, depth + 1, false, Some(b')'))
                })?;
            }
            Token::CurlyBracketBlock => {
                input.parse_nested_block(|nested| {
                    inspect_css(nested, css, depth + 1, true, Some(b'}'))
                })?;
                statement_start = true;
                has_content = true;
                continue;
            }
            Token::ParenthesisBlock => {
                input.parse_nested_block(|nested| {
                    inspect_css(nested, css, depth + 1, false, Some(b')'))
                })?;
            }
            Token::SquareBracketBlock => {
                input.parse_nested_block(|nested| {
                    inspect_css(nested, css, depth + 1, false, Some(b']'))
                })?;
            }
            Token::Ident(name)
                if declarations
                    && statement_start
                    && ["behavior", "-moz-binding"]
                        .iter()
                        .any(|blocked| name.eq_ignore_ascii_case(blocked))
                    && input.try_parse(|parser| parser.expect_colon()).is_ok() =>
            {
                return Err(
                    input.new_custom_error(format!("theme CSS cannot contain the property {name}"))
                );
            }
            Token::Semicolon => {
                statement_start = true;
                has_content = true;
                continue;
            }
            _ => {}
        }
        has_content = true;
        statement_start = false;
    }
    Ok(has_content)
}

/// Inspect decoded CSS tokens without rewriting the original stylesheet.
pub fn validate_theme_css(css: &str) -> Result<(), String> {
    if css.len() > MAX_THEME_BYTES {
        return Err("theme CSS exceeds 256 KiB".into());
    }
    let mut source = ParserInput::new(css);
    let mut parser = Parser::new(&mut source);
    let has_content = inspect_css(&mut parser, css, 0, false, None)
        .map_err(|error| format!("invalid theme CSS: {error:?}"))?;
    if !has_content {
        return Err("theme CSS must contain stylesheet rules".into());
    }
    Ok(())
}

impl ThemePackage {
    pub fn parse(bytes: &[u8]) -> Result<Self, String> {
        if bytes.starts_with(b"PK") {
            return archive::open(bytes).map(|p| p.theme);
        }
        Self::single(bytes)
    }

    pub fn single(bytes: &[u8]) -> Result<Self, String> {
        if bytes.len() > MAX_THEME_BYTES {
            return Err("theme file exceeds 256 KiB".into());
        }
        let bytes = bytes.strip_prefix(&[0xef, 0xbb, 0xbf]).unwrap_or(bytes);
        let value: serde_json::Value = json::read(bytes, "theme.json")?;
        if value.get("bundle").is_some() {
            return Err(
                "theme.json: use a package for external assets, do not supply bundle".into(),
            );
        }
        for key in ["native", "recipe", "layout"] {
            if let Some(v) = value.get(key) {
                json::concrete(v, key)?
            }
        }
        let mut package: Self = serde_path_to_error::deserialize(value)
            .map_err(|e| format!("theme.json at {}: {}", e.path(), e.inner()))?;
        package.validate()?;
        Ok(package)
    }

    pub fn validate(&mut self) -> Result<(), String> {
        if self.format != "dezirclip-theme" || !matches!(self.version, 1..=3) {
            return Err("unsupported theme format or version".into());
        }
        if !valid_theme_id(&self.id) {
            return Err("theme id must be 1..48 lowercase letters, digits or hyphens".into());
        }
        self.name = self.name.trim().to_string();
        check_label(&self.name, 80, "name")?;
        self.author = self
            .author
            .take()
            .map(|value| value.trim().to_string())
            .filter(|value| !value.is_empty());
        self.description = self
            .description
            .take()
            .map(|value| value.trim().to_string())
            .filter(|value| !value.is_empty());
        if let Some(author) = &self.author {
            check_label(author, 80, "author")?;
        }
        if let Some(description) = &self.description {
            check_label(description, 240, "description")?;
        }
        if let Some(v) = &self.source {
            check_label(v, 1024, "source")?
        }
        if let Some(v) = &self.license {
            check_label(v, 256, "license")?;
            if let Some(r) = &self.recipe {
                if r["license"].as_str() != Some(v) {
                    return Err("license differs from recipe.license".into());
                }
            }
        }
        if self.notices.len() > 32 || self.notices.iter().any(|v| v.len() > 4096) {
            return Err("notices: use at most 32 notices of 4096 bytes each".into());
        }
        if self.version != 3 && (self.bundle.is_some() || self.layout.is_some()) {
            return Err("layout and bundle require a V3 theme".into());
        }
        if let Some(layout) = &self.layout {
            layout.validate()?
        }
        if self.version == 3 {
            let native = self.native.as_ref().ok_or("v3 requires native.material")?;
            let fallback = native.material.shell();
            if !self.base.is_empty() && self.base != fallback {
                return Err("v3 derives its shell from native.material, omit base".into());
            }
            self.base = fallback.into();
        } else if self.native.is_some() {
            return Err("native controls require theme version 3".into());
        } else if !LEGACY_BASES.contains(&self.base.as_str()) {
            return Err("unknown base theme".into());
        }
        match (self.version, &self.recipe) {
            (1, None) => validate_theme_css(&self.css)?,
            (2 | 3, Some(recipe)) if self.css.is_empty() => {
                portable_recipe::validate_portable_recipe(recipe)?;
                if let Some(native) = &self.native {
                    if let Some(bundle) = &self.bundle {
                        if bundle.format == archive::PORTABLE && self.layout.is_some() {
                            return Err("portable archives have no app layout".into());
                        }
                        let assets = bundle.validate()?;
                        native.validate_with_assets(recipe, &assets)?;
                    } else {
                        native.validate(recipe)?;
                    }
                }
            }
            _ => return Err("theme must contain either legacy CSS or a portable recipe".into()),
        }
        if serde_json::to_vec(self)
            .map_err(|error| error.to_string())?
            .len()
            > MAX_THEME_BYTES
        {
            return Err("theme file exceeds 256 KiB".into());
        }
        Ok(())
    }

    pub fn export_bytes(&self) -> Result<Vec<u8>, String> {
        if self.bundle.is_some() {
            return Err("preserve package assets by exporting the original archive".into());
        }
        // V3 authors never need to know the derived V2 shell or legacy CSS field.
        if self.version != 3 {
            return export_bounded(self);
        }
        let mut document = serde_json::to_value(self).map_err(|e| e.to_string())?;
        if let Some(object) = document.as_object_mut() {
            object.remove("base");
            object.remove("css");
        }
        export_bounded(&document)
    }
}

fn export_bounded(document: &impl Serialize) -> Result<Vec<u8>, String> {
    let pretty = serde_json::to_vec_pretty(document).map_err(|error| error.to_string())?;
    if pretty.len() <= MAX_THEME_BYTES {
        return Ok(pretty);
    }
    let compact = serde_json::to_vec(document).map_err(|error| error.to_string())?;
    if compact.len() > MAX_THEME_BYTES {
        return Err("theme file exceeds 256 KiB".into());
    }
    Ok(compact)
}

pub fn parse_theme_library(raw: Option<&str>) -> Result<Vec<ThemePackage>, String> {
    let raw = raw.unwrap_or("[]");
    if raw.len() > MAX_THEME_BYTES * MAX_CUSTOM_THEMES + MAX_CUSTOM_THEMES + 1 {
        return Err("saved theme library exceeds its size limit".into());
    }
    let mut themes: Vec<ThemePackage> = json::read(raw.as_bytes(), "saved theme library")?;
    if themes.len() > MAX_CUSTOM_THEMES {
        return Err("theme library exceeds 32 themes".into());
    }
    let mut ids = std::collections::HashSet::new();
    for theme in &mut themes {
        theme.validate()?;
        if !ids.insert(theme.id.clone()) {
            return Err("duplicate theme id in library".into());
        }
    }
    Ok(themes)
}

pub(crate) fn parse_theme_libraries(raw: [Option<&str>; 3]) -> Result<Vec<ThemePackage>, String> {
    let mut themes = Vec::new();
    let mut ids = std::collections::HashSet::new();
    for (i, source) in raw.into_iter().enumerate() {
        let entries = parse_theme_library(source)?;
        if themes.len() + entries.len() > MAX_CUSTOM_THEMES {
            return Err("theme library exceeds 32 themes".into());
        }
        for entry in entries {
            if entry.version as usize != i + 1 {
                return Err("theme is in the wrong library".into());
            }
            if !ids.insert(entry.id.clone()) {
                return Err("duplicate theme id in library".into());
            }
            themes.push(entry);
        }
    }
    Ok(themes)
}

#[cfg(test)]
pub(crate) mod tests {
    use super::*;
    pub(super) fn sample() -> ThemePackage {
        ThemePackage {
            format: "dezirclip-theme".into(),
            version: 1,
            id: "sample".into(),
            name: "示例".into(),
            author: None,
            description: None,source:None,notices:Vec::new(),license:None,layout:None,bundle:None,
            base: "mica".into(),
            css: ":root.light-mode{--dc-accent:#156c44}.dark-mode .dc-tag-grid{grid-template-columns:1fr 1fr}".into(),
            native: None,
            recipe: None,
        }
    }

    pub(crate) fn portable_sample() -> ThemePackage {
        let colors = serde_json::json!({
            "background":"#ffffff", "surface":"#eeeeee", "popup":"#333333bc",
            "text":"#000000", "muted":"#777777", "accent":"#123456", "onAccent":"#ffffff",
            "border":"#777777", "focus":"#223344", "selected":"#eeddff",
            "success":"#0f803a", "warning":"#876500", "danger":"#a52222",
        });
        let mut tokens = colors.clone();
        for (key, value) in [("radius", 12), ("borderWidth", 1), ("blur", 8)] {
            tokens[key] = value.into();
        }
        let mode = |name: &str| {
            serde_json::json!({
                "id":"reviewed-source", "mode":name, "tokens": tokens, "colors": colors,
                "recipes": { "dialog": { "default": { "fill": "popup" } } },
            })
        };
        let mut theme = sample();
        theme.version = 2;
        theme.id = "reviewed-copy".into();
        theme.css.clear();
        theme.recipe = Some(serde_json::json!({
            "format":"deziro-compiled-theme", "schemaVersion":1, "id":"reviewed-source",
            "author":"Test author", "license":"NOASSERTION", "name":"Reviewed source", "revision":"1",
            "modes": {"light":mode("light"), "dark":mode("dark")},
        }));
        theme.validate().unwrap();
        theme
    }

    #[test]
    fn native_themes_round_trip_without_a_preset_or_css() {
        for (id, shell) in [("cove", "acrylic"), ("folio", "retro"), ("scifi", "retro")] {
            let bytes = native_builtin_bytes(id).unwrap();
            let theme = ThemePackage::parse(bytes).unwrap();
            assert_eq!(theme.id, id);
            assert_eq!(theme.base, shell);
            assert_eq!(theme.native.as_ref().unwrap().extends, None);
            assert_eq!(native_builtin_base(id), Some(shell));
            let exported = theme.export_bytes().unwrap();
            let json: serde_json::Value = serde_json::from_slice(&exported).unwrap();
            assert!(json.get("base").is_none() && json.get("css").is_none());
            assert_eq!(ThemePackage::parse(&exported).unwrap(), theme);
            let wire = serde_json::to_vec(&theme).unwrap();
            assert_eq!(ThemePackage::parse(&wire).unwrap(), theme);
        }
        assert!(native_builtin_bytes("custom:cove").is_none());
    }

    #[test]
    fn native_appearance_rejects_unsupported_actions_and_unbounded_effects() {
        use serde_json::json;
        let mut doc: serde_json::Value =
            serde_json::from_slice(native_builtin_bytes("cove").unwrap()).unwrap();
        let valid = |doc: &serde_json::Value| {
            ThemePackage::parse(&serde_json::to_vec(doc).unwrap()).is_ok()
        };
        doc["native"] = json!({"material":"blur", "extends":"scifi"});
        assert!(valid(&doc));
        for native in [
            json!({}),
            json!({"material":"url"}),
            json!({"material":"blur", "extends":"custom:other"}),
            json!({"material":"blur", "controls":{"action":"delete"}}),
            json!({"material":"blur", "controls":{"search":"script"}}),
            json!({"material":"mica", "transitionMs":501}),
            json!({"material":"mica", "file":"../image.png"}),
            json!({"material":"opaque", "script":"run"}),
        ] {
            doc["native"] = native;
            assert!(!valid(&doc));
        }
        let edge =
            json!({"target":"card","paint":{"type":"stroke","widths":[0,0,0,3],"color":"accent"}});
        let shadow = json!({"target":"toolbar","paint":{"type":"shadow","color":"text","x":1,"y":2,"blur":3}});
        doc["native"] = json!({"material":"opaque","layers":[edge,shadow]});
        assert!(valid(&doc));
        for layers in [
            vec![edge.clone(); 33],
            vec![shadow; 5],
            vec![json!({"target":"card","paint":{"type":"corners","radii":[0,0,1,65]}})],
            vec![json!({"target":"card","paint":{"type":"chamfer","size":17,"color":"accent"}})],
            vec![json!({"target":"tab","paint":{"type":"chamfer","size":8,"color":"accent"}})],
            vec![
                json!({"target":"card","paint":{"type":"stroke","widths":[-1,0,0,0],"color":"text"}}),
            ],
            vec![json!({"target":"search","state":"hover","paint":edge["paint"]})],
            vec![
                json!({"target":"toolbar","paint":{"type":"shadow","color":"text","blur":33,"x":0,"y":0}}),
            ],
        ] {
            doc["native"]["layers"] = json!(layers);
            assert!(!valid(&doc));
        }
        doc["native"]["layers"] = json!([edge]);
        doc["native"]["layers"][0]["paint"]["color"] = json!("lightOnly");
        doc["recipe"]["modes"]["light"]["colors"]["lightOnly"] = json!("#efffff");
        assert!(!valid(&doc));
        doc["native"] = json!({"material":"opaque"});
        doc["base"] = json!("mica");
        assert!(!valid(&doc));
        doc["base"] = json!("retro");
        doc["css"] = json!("body{color:red}");
        assert!(!valid(&doc));
        doc["css"] = json!("");
        doc["version"] = json!(2);
        assert!(!valid(&doc));
    }

    #[test]
    fn an_invalid_mode_cannot_partially_activate_a_portable_theme() {
        let original = sample();
        let mut theme = portable_sample();
        assert_eq!(
            ThemePackage::parse(&theme.export_bytes().unwrap()).unwrap(),
            theme
        );
        let catalog = serde_json::to_string(&vec![original.clone(), theme.clone()]).unwrap();
        assert_eq!(parse_theme_library(Some(&catalog)).unwrap()[0], original);

        let mut invalid = theme.clone();
        invalid.recipe.as_mut().unwrap()["modes"]["dark"]["tokens"]["accent"] =
            "url(https://invalid.example)".into();
        assert!(invalid.validate().is_err());
        let mut invalid = theme.clone();
        invalid.recipe.as_mut().unwrap()["modes"]["dark"]["recipes"]["dialog"]["default"]["fill"] =
            "unknown".into();
        assert!(invalid.validate().is_err());
        theme.css = ".legacy {color: red}".into();
        assert!(theme.validate().is_err());
    }

    #[test]
    fn accepts_bounded_window_and_text_roles_from_deziro_0_6_2() {
        let mut theme = portable_sample();
        let recipe = theme.recipe.as_mut().unwrap();
        recipe["modes"]["light"]["tokens"]["letterSpacing"] = 0.26.into();
        recipe["modes"]["light"]["recipes"]["window"] = serde_json::json!({
            "default": {
                "gradient": {"from":"background","to":"surface","angle":120},
                "opaqueFill": "surface",
                "backdropBlur": 20,
                "backdropSaturation": 1.6,
            },
        });
        recipe["modes"]["dark"]["recipes"]["button"] = serde_json::json!({
            "default": {"typography":{"weight":600,"lineHeight":1.2}},
        });
        theme.validate().unwrap();
        let mut invalid = theme.clone();
        invalid.recipe.as_mut().unwrap()["modes"]["light"]["recipes"]["window"]["default"]
            ["opaqueFill"] = "popup".into();
        assert!(invalid.validate().is_err());
        let mut invalid = theme.clone();
        invalid.recipe.as_mut().unwrap()["modes"]["dark"]["recipes"]["button"]["default"]
            ["typography"]["weight"] = 650.into();
        assert!(invalid.validate().is_err());
    }

    #[test]
    fn preserves_complete_css_and_normalizes_only_metadata() {
        let mut theme = sample();
        theme.name = " 示例 ".into();
        theme.author = Some(" ".into());
        theme.css = "  :root { --dc-accent: #ABCDEF; }\r\n.dark-mode .dc-tag-entry:hover { transform:scale(1.01) }  ".into();
        let original = theme.css.clone();
        theme.validate().unwrap();
        assert_eq!(theme.css, original);
        assert_eq!(theme.author, None);
        assert_eq!(theme.name, "示例");
        let mut bytes = vec![0xef, 0xbb, 0xbf];
        bytes.extend(theme.export_bytes().unwrap());
        assert_eq!(ThemePackage::parse(&bytes).unwrap(), theme);
    }

    #[test]
    fn allows_layout_materials_states_modes_and_nested_rules() {
        let css = r#"
            /* A resource word in documentation, url(https://example.invalid), is text. */
            @layer custom {
              @media (prefers-color-scheme: dark) {
                :root.dark-mode { --background: linear-gradient(120deg,#123,#456); }
              }
              @supports (display: grid) {
                .dc-tag-grid { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); }
                .dc-tag-entry { backdrop-filter:blur(12px); &:hover { transform:translateY(-1px); } }
              }
            }
            @keyframes pulse { from { opacity:.8 } to { opacity:1 } }
            [data-label="url(https://example.invalid)"]::after { content:"@import is only text"; }
            .behavior:hover { color:var(--dc-text-primary,#abc); width:calc(100% - 2px); }
        "#;
        validate_theme_css(css).unwrap();
    }

    #[test]
    fn rejects_resource_rules_functions_urls_and_escaped_spellings() {
        for css in [
            "@import 'https://example.invalid/theme.css';",
            r#"@\69mport/**/"https://example.invalid/theme.css";"#,
            "@FONT-FACE { font-family:Example; src:local(Arial) }",
            r#"@f\6f nt-face { font-family:Example; }"#,
            "@namespace x 'https://example.invalid/ns';",
            "@document domain('example.invalid') {body{color:red}}",
            "@-moz-document domain('example.invalid') {body{color:red}}",
            ".x{background:url(https://example.invalid/x)}",
            r#".x{background:u\72l('https://example.invalid/x')}"#,
            ".x{--resource:URL('file:///private/image.png')}",
            ".x{background:var(--x,src('https://example.invalid/x'))}",
            ".x{background:image('https://example.invalid/x',red)}",
            ".x{background:IMAGE-SET('https://example.invalid/x' 1x)}",
            r#".x{background:-webkit-image-\73 et('https://example.invalid/x' 1x)}"#,
            ".x{color:expression(alert(1))}",
            ".x{background:url(data:image/png;base64,AAAA)}",
            ".x{mask:url(#local-symbol)}",
            "/*# sourceMappingURL=https://example.invalid/x.map */ .x{color:red}",
            "/*# sourceURL=https://example.invalid/x.css */ .x{color:red}",
            ".x{color:red} /* @ sourceMappingURL = https://example.invalid/x.map */",
        ] {
            assert!(validate_theme_css(css).is_err(), "accepted {css}");
        }
    }

    #[test]
    fn rejects_binding_declarations_without_rejecting_identifiers_in_text() {
        for css in [
            ".x{behavior:'https://example.invalid/x'}",
            r#".x{b\65 havior/**/:none}"#,
            ".x{color:red;BEHAVIOR:inherit}",
            ".x{-moz-binding:initial}",
            "@layer a{@supports(display:grid){.x{color:red;-moz-binding:inherit}}}",
        ] {
            assert!(validate_theme_css(css).is_err(), "accepted {css}");
        }
        validate_theme_css(".behavior:hover{--behavior:'-moz-binding';content:'behavior:'}")
            .unwrap();
    }

    #[test]
    fn rejects_bad_tokens_and_bounded_nesting() {
        for css in [
            ".x{color:'bad\nstring'}",
            ".x{color:red)}",
            ".x{background:url(\"bad\nurl)}",
        ] {
            assert!(validate_theme_css(css).is_err(), "accepted {css}");
        }
        for css in [
            ".x{color:red",
            "@media all{.x{color:red}",
            ".x{width:calc(1px + 2px",
            "[x=\"value\"",
            ".x{content:\"unclosed",
            r#".x{content:"unclosed\""#,
            "/*unclosed",
        ] {
            assert!(validate_theme_css(css).is_err(), "accepted {css}");
        }
        assert!(validate_theme_css(" /* comments only */ ").is_err());
        let nested = format!(
            "{}color:red{}",
            "{".repeat(MAX_CSS_DEPTH + 1),
            "}".repeat(MAX_CSS_DEPTH + 1)
        );
        assert!(validate_theme_css(&nested).is_err());
    }

    #[test]
    fn rejects_old_contract_unknown_fields_invalid_metadata_and_library_duplicates() {
        let mut value = serde_json::to_value(sample()).unwrap();
        value["modes"] = serde_json::json!({"light":{},"dark":{}});
        assert!(ThemePackage::parse(&serde_json::to_vec(&value).unwrap()).is_err());
        value.as_object_mut().unwrap().remove("modes");
        value["url"] = "https://example.invalid/theme.css".into();
        assert!(ThemePackage::parse(&serde_json::to_vec(&value).unwrap()).is_err());
        for id in ["../escape", "-sample", "sample-", "Sample"] {
            let mut theme = sample();
            theme.id = id.into();
            assert!(theme.validate().is_err());
        }
        let mut theme = sample();
        theme.name = "bad\nname".into();
        assert!(theme.validate().is_err());
        let mut theme = sample();
        theme.base = "unknown".into();
        assert!(theme.validate().is_err());
        assert!(parse_theme_library(Some(
            &serde_json::to_string(&vec![sample(), sample()]).unwrap()
        ))
        .is_err());
        assert!(parse_theme_library(Some(
            &serde_json::to_string(&vec![sample(); MAX_CUSTOM_THEMES + 1]).unwrap()
        ))
        .is_err());
    }

    #[test]
    fn exact_size_boundary_exports_a_reimportable_package() {
        let mut theme = sample();
        let overhead = serde_json::to_vec(&theme).unwrap().len();
        theme.css.push_str(&" ".repeat(MAX_THEME_BYTES - overhead));
        theme.validate().unwrap();
        let bytes = theme.export_bytes().unwrap();
        assert_eq!(bytes.len(), MAX_THEME_BYTES);
        assert_eq!(ThemePackage::parse(&bytes).unwrap(), theme);
        theme.css.push(' ');
        assert!(theme.validate().is_err());
        assert!(ThemePackage::parse(&vec![b' '; MAX_THEME_BYTES + 1]).is_err());
    }

    #[test]
    fn published_skill_starter_uses_the_native_import_contract() {
        let theme = ThemePackage::parse(include_bytes!(
            "../../../../skills/dezirclip-theme/assets/forest.theme.json"
        ))
        .unwrap();
        assert_eq!(theme.id, "forest");
        assert!(theme.css.contains(".theme-custom"));
        assert!(theme.css.contains(".dark-mode"));
    }
}
