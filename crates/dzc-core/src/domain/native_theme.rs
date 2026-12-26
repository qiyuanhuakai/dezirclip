//! V3 native materials, controls and bounded decoration. The published
//! renderer vocabulary is vendored for offline authoring.
use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::collections::{BTreeMap, HashMap, HashSet};
use std::sync::OnceLock;

#[path = "theme_paint.rs"]
mod paint;

type Names = Vec<String>;
#[derive(Deserialize)]
struct TargetSpec {
    states: Names,
    paint: Names,
}

#[derive(Deserialize)]
struct Contract {
    version: u32,
    capabilities: Names,
    controls: HashMap<String, Names>,
    text: Names,
    targets: HashMap<String, TargetSpec>,
    easing: Names,
    inputs: Names,
    operators: HashMap<String, usize>,
    limits: HashMap<String, usize>,
    parameters: HashMap<String, [Names; 2]>,
}
fn contract() -> &'static Contract {
    static RULES: OnceLock<Contract> = OnceLock::new();
    RULES.get_or_init(|| {
        let rules: Contract =
            serde_json::from_str(include_str!("../../../../design/contract/native.json"))
                .expect("embedded Deziro UI contract");
        assert_eq!(rules.version, 1);
        rules
    })
}

pub(super) fn check_contour(commands: &Value) -> Result<(), String> {
    paint::contour(commands)
}
pub fn capabilities() -> &'static [String] {
    &contract().capabilities
}
pub fn check_required(names: &[String]) -> Result<(), String> {
    let mut seen = HashSet::new();
    for (i, name) in names.iter().enumerate() {
        if !capabilities().contains(name) || !seen.insert(name) {
            return Err(format!(
                "requires[{i}]: unsupported or duplicate capability {name:?}"
            ));
        }
    }
    Ok(())
}
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields, rename_all = "camelCase")]
pub struct NativeTheme {
    pub material: Material,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub extends: Option<String>,
    #[serde(default)]
    pub controls: Controls,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub density: Option<Density>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub transition_ms: Option<u16>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub layers: Vec<Layer>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub requires: Names,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub easing: Option<String>,
    #[serde(default, skip_serializing_if = "BTreeMap::is_empty")]
    pub typography: BTreeMap<String, TextStyle>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "kebab-case")]
pub enum Material {
    Opaque,
    Blur,
    Mica,
    Acrylic,
    LiquidGlass,
}

impl Material {
    /// Compatibility hints for shells that predate V3. No component inherits from this ID.
    pub fn shell(self) -> &'static str {
        match self {
            Self::Opaque => "retro",
            Self::Blur | Self::Acrylic => "acrylic",
            Self::Mica => "mica",
            Self::LiquidGlass => "liquid-glass",
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Density {
    Compact,
    Regular,
    Relaxed,
}

#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Controls {
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub set: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub toggle: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub toolbar: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub search: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub tabs: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub cards: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields, rename_all = "camelCase")]
pub struct TextStyle {
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub families: Option<Names>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub size: Option<f32>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub weight: Option<u16>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub line_height: Option<f32>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub letter_spacing: Option<f32>,
}

impl TextStyle {
    fn check(&self) -> Result<(), String> {
        if self.size.is_some_and(|x| !(8.0..=32.0).contains(&x))
            || self
                .weight
                .is_some_and(|x| !(100..=900).contains(&x) || x % 100 != 0)
            || self.line_height.is_some_and(|x| !(1.0..=2.5).contains(&x))
            || self
                .letter_spacing
                .is_some_and(|x| !(-1.0..=6.0).contains(&x))
        {
            return Err("use size 8..32, weight 100..900 in hundreds, lineHeight 1..2.5 and letterSpacing -1..6".into());
        }
        if let Some(names) = &self.families {
            let mut seen = HashSet::new();
            if !(1..=8).contains(&names.len())
                || names.iter().any(|v| {
                    v.is_empty()
                        || v.len() > 128
                        || v.trim() != v
                        || v.contains([',', '/', '\\', ':'])
                        || v.chars().any(char::is_control)
                        || !seen.insert(v)
                })
            {
                return Err("families: expected 1..8 different local font family names".into());
            }
        }
        Ok(())
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Layer {
    pub target: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub state: Option<String>,
    pub paint: Value,
}
impl Layer {
    fn state(&self) -> &str {
        self.state.as_deref().unwrap_or("default")
    }
    fn kind(&self) -> &str {
        self.paint.get("type").and_then(Value::as_str).unwrap_or("")
    }
}

impl NativeTheme {
    pub fn validate(&self, recipe: &Value) -> Result<(), String> {
        self.validate_with_assets(recipe, &HashMap::new())
    }
    pub(super) fn validate_with_assets(
        &self,
        recipe: &Value,
        assets: &HashMap<&str, &str>,
    ) -> Result<(), String> {
        let rules = contract();
        check_required(&self.requires).map_err(|e| format!("native.{e}"))?;
        if self
            .extends
            .as_ref()
            .is_some_and(|id| !super::LEGACY_BASES.contains(&id.as_str()))
        {
            return Err(
                "native.extends must identify one of the original six geometry parents".into(),
            );
        }
        if self
            .easing
            .as_ref()
            .is_some_and(|name| !rules.easing.contains(name))
        {
            return Err(format!(
                "native.easing must be one of {}",
                rules.easing.join(", ")
            ));
        }
        let c = &self.controls;
        for (key, value) in [
            ("set", &c.set),
            ("toggle", &c.toggle),
            ("toolbar", &c.toolbar),
            ("search", &c.search),
            ("tabs", &c.tabs),
            ("cards", &c.cards),
        ] {
            let choices = &rules.controls[key];
            if value.as_ref().is_some_and(|v| !choices.contains(v)) {
                return Err(format!(
                    "native.controls.{key} must be one of {}",
                    choices.join(", ")
                ));
            }
        }
        if self
            .transition_ms
            .is_some_and(|n| n as usize > rules.limits["transitionMs"])
        {
            return Err("native.transitionMs must be 0..500".into());
        }
        for (name, text) in &self.typography {
            if !rules.text.contains(name) {
                return Err(format!("native.typography.{name}: unsupported text role"));
            }
            text.check()
                .map_err(|e| format!("native.typography.{name}: {e}"))?;
        }
        paint::validate(&self.layers, recipe, assets, self.easing.is_some())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn matches_renderer_examples() {
        let raw = super::super::native_builtin_bytes("macos").unwrap();
        let base: Value = serde_json::from_slice(raw).unwrap();
        let tests: Vec<Value> =
            serde_json::from_str(include_str!("../../../../design/contract/cases.json")).unwrap();
        assert!(tests.len() >= 40);
        for (i, case) in tests.iter().enumerate() {
            let result = serde_json::from_value::<NativeTheme>(case["native"].clone())
                .map_err(|e| e.to_string())
                .and_then(|s| s.validate(&base["recipe"]));
            assert_eq!(
                result.is_ok(),
                case["valid"].as_bool().unwrap(),
                "case {i}: {result:?}"
            );
        }
    }
}
