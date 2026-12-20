//! V3 describes native controls, independently of the host window material.
//! No expressions, selectors, paths or callbacks cross this boundary.
use serde::{Deserialize, Serialize};
use serde_json::Value;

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
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "kebab-case")]
pub enum Material {
    Opaque,
    Blur,
    Mica,
    LiquidGlass,
}

impl Material {
    /// Compatibility hints for shells that predate V3. No component inherits from this ID.
    pub fn shell(self) -> &'static str {
        match self {
            Self::Opaque => "retro",
            Self::Blur => "acrylic",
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

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Target {
    Card,
    Toolbar,
    Search,
    Tab,
    Section,
}

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum State {
    #[default]
    Default,
    Hover,
    Pressed,
    Selected,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Layer {
    pub target: Target,
    #[serde(default)]
    pub state: State,
    pub paint: Paint,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(tag = "type", rename_all = "lowercase", deny_unknown_fields)]
pub enum Paint {
    Chamfer {
        color: String,
        size: f32,
    },
    Stroke {
        color: String,
        widths: [f32; 4],
    },
    Corners {
        radii: [f32; 4],
    },
    Shadow {
        color: String,
        x: f32,
        y: f32,
        blur: f32,
        #[serde(default)]
        spread: f32,
        #[serde(default)]
        inset: bool,
    },
}

impl NativeTheme {
    pub fn validate(&self, recipe: &Value) -> Result<(), String> {
        if self
            .extends
            .as_ref()
            .is_some_and(|id| !super::BUILTIN_THEMES.contains(&id.as_str()))
        {
            return Err("native.extends must identify an installed Deziro UI preset".into());
        }
        let c = &self.controls;
        for (key, value, choices) in [
            (
                "toggle",
                &c.toggle,
                &["switch", "split", "check", "binary"][..],
            ),
            (
                "toolbar",
                &c.toolbar,
                &["button", "circle", "bare", "console"],
            ),
            ("search", &c.search, &["field", "capsule", "underline"]),
            ("tabs", &c.tabs, &["segment", "pill", "line"]),
            ("cards", &c.cards, &["card", "floating", "ruled"]),
        ] {
            if value.as_deref().is_some_and(|v| !choices.contains(&v)) {
                return Err(format!(
                    "native.controls.{key} must be one of {}",
                    choices.join(", ")
                ));
            }
        }
        if self.transition_ms.is_some_and(|ms| ms > 500) {
            return Err("native.transitionMs must be 0..500".into());
        }
        if self.layers.len() > 32 {
            return Err("native.layers exceeds 32 layers".into());
        }
        let mut counts = std::collections::HashMap::new();
        for (
            index,
            Layer {
                target,
                state,
                paint,
            },
        ) in self.layers.iter().enumerate()
        {
            let fail = |reason| format!("native.layers[{index}]: {reason}");
            let allowed = match target {
                Target::Card | Target::Toolbar => true,
                Target::Tab | Target::Section => matches!(state, State::Default | State::Selected),
                Target::Search => *state == State::Default,
            };
            if !allowed {
                return Err(fail("unsupported control state"));
            }
            let valid = |v: &f32, min: f32, max: f32| (min..=max).contains(v);
            let color = match paint {
                Paint::Chamfer { color, size } => {
                    if !matches!(target, Target::Card | Target::Section) || !valid(size, 1., 16.) {
                        return Err(fail("chamfer requires a card or section and size 1..16"));
                    }
                    color
                }
                Paint::Stroke { color, widths } => {
                    if !widths.iter().all(|v| valid(v, 0., 4.)) {
                        return Err(fail("edge width outside 0..4"));
                    }
                    color
                }
                Paint::Corners { radii } => {
                    if !radii.iter().all(|v| valid(v, 0., 64.)) {
                        return Err(fail("corner radius outside 0..64"));
                    }
                    continue;
                }
                Paint::Shadow {
                    color,
                    x,
                    y,
                    blur,
                    spread,
                    ..
                } => {
                    let count = counts.entry(target).or_insert(0);
                    *count += 1;
                    if *count > 4
                        || !valid(x, -16., 16.)
                        || !valid(y, -16., 16.)
                        || !valid(blur, 0., 32.)
                        || !valid(spread, -8., 8.)
                    {
                        return Err(fail(
                            "invalid shadow geometry or more than four shadows per control",
                        ));
                    }
                    color
                }
            };
            if color.is_empty()
                || color.len() > 64
                || !color
                    .bytes()
                    .all(|b| b.is_ascii_alphanumeric() || b == b'-' || b == b'_')
                || !["light", "dark"]
                    .iter()
                    .all(|mode| recipe["modes"][mode]["colors"].get(color).is_some())
            {
                return Err(fail("color must name a palette role in both modes"));
            }
        }
        Ok(())
    }
}
