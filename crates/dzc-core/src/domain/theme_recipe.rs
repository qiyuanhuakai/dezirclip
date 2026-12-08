use serde_json::{Map, Value};

const PALETTE: &[&str] = &[
    "background",
    "surface",
    "popup",
    "text",
    "muted",
    "accent",
    "onAccent",
    "border",
    "focus",
    "selected",
    "success",
    "warning",
    "danger",
];

type Fields = Map<String, Value>;
type Check = Result<(), String>;

fn object(value: &Value) -> Result<&Fields, String> {
    value
        .as_object()
        .ok_or_else(|| "expected portable theme object".into())
}

fn fields<'a>(value: &'a Value, allowed: &[&str]) -> Result<&'a Fields, String> {
    let map = object(value)?;
    if let Some(unknown) = map.keys().find(|key| !allowed.contains(&key.as_str())) {
        return Err(format!("unknown portable theme field {unknown}"));
    }
    Ok(map)
}

fn number(value: &Value, minimum: f64, maximum: f64) -> bool {
    value
        .as_f64()
        .is_some_and(|value| (minimum..=maximum).contains(&value))
}

fn bounded(map: &Fields, key: &str, min: f64, max: f64, required: bool) -> Check {
    if map
        .get(key)
        .map_or(!required, |value| number(value, min, max))
    {
        return Ok(());
    }
    Err(format!("invalid portable theme number {key}"))
}

fn color(value: &Value) -> bool {
    value.as_str().is_some_and(|value| {
        matches!(value.len(), 7 | 9)
            && value.as_bytes()[0] == b'#'
            && value.as_bytes()[1..].iter().all(u8::is_ascii_hexdigit)
    })
}

fn opaque_color(value: &Value) -> bool {
    color(value)
        && value
            .as_str()
            .is_some_and(|hex| hex.len() == 7 || hex[7..].eq_ignore_ascii_case("ff"))
}

fn color_role(value: &Value, palette: &Fields) -> Check {
    if value
        .as_str()
        .is_some_and(|role| palette.contains_key(role))
    {
        return Ok(());
    }
    Err("unknown portable theme color role".into())
}

fn font_stack(value: &Value) -> Check {
    let names = value
        .as_array()
        .ok_or("expected portable theme font stack")?;
    let mut seen = std::collections::HashSet::new();
    if !(1..=8).contains(&names.len())
        || !names.iter().all(|name| {
            name.as_str().is_some_and(|name| {
                let mut characters = name.chars();
                name.trim() == name
                    && name.chars().count() <= 96
                    && characters.next().is_some_and(char::is_alphanumeric)
                    && characters.all(|ch| ch.is_alphanumeric() || " ._'\x2d".contains(ch))
                    && seen.insert(name)
            })
        })
    {
        return Err("invalid portable theme font stack".into());
    }
    Ok(())
}

fn validate_tokens(value: &Value, colors: &Fields) -> Check {
    let options = [
        "radius",
        "blur",
        "borderWidth",
        "blurStrength",
        "backdropSaturation",
        "controlHeight",
        "controlPadding",
        "fontSize",
        "letterSpacing",
        "fontFamilies",
        "monospaceFontFamilies",
        "popupFallback",
        "tabHeight",
        "tabBorderWidth",
        "tabSurfaceOpacityReference",
    ];
    let tokens = object(value)?;
    if tokens
        .keys()
        .any(|key| !PALETTE.contains(&key.as_str()) && !options.contains(&key.as_str()))
    {
        return Err("unknown portable theme token".into());
    }
    for role in PALETTE {
        if tokens.get(*role).is_none() || tokens.get(*role) != colors.get(*role) {
            return Err(format!(
                "missing or inconsistent portable theme color {role}"
            ));
        }
    }
    for key in ["radius", "blur", "borderWidth"] {
        bounded(tokens, key, 0., 64., true)?;
    }
    for (key, min, max) in [
        ("blurStrength", 0., 1.),
        ("backdropSaturation", 0., 3.),
        ("controlHeight", 24., 64.),
        ("controlPadding", 0., 32.),
        ("fontSize", 8., 32.),
        ("letterSpacing", 0., 4.),
        ("tabHeight", 24., 64.),
        ("tabBorderWidth", 0., 8.),
    ] {
        bounded(tokens, key, min, max, false)?;
    }
    if let Some(value) = tokens.get("tabSurfaceOpacityReference") {
        if !value.as_u64().is_some_and(|v| (1..=100).contains(&v)) {
            return Err("invalid portable theme opacity reference".into());
        }
    }
    if let Some(fallback) = tokens
        .get("popupFallback")
        .or_else(|| tokens.get("surface"))
    {
        if !opaque_color(fallback) {
            return Err("invalid portable theme popup fallback".into());
        }
    }
    for key in ["fontFamilies", "monospaceFontFamilies"] {
        if let Some(value) = tokens.get(key) {
            font_stack(value)?;
        }
    }
    Ok(())
}

fn validate_paint(component: &str, state: &str, value: &Value, palette: &Fields) -> Check {
    let paint = fields(
        value,
        &[
            "fill",
            "text",
            "border",
            "radius",
            "gradient",
            "shadow",
            "backdropBlur",
            "backdropSaturation",
            "opaqueFill",
            "typography",
        ],
    )?;
    for key in ["fill", "text", "border"] {
        if let Some(role) = paint.get(key) {
            color_role(role, palette)?;
        }
    }
    let material = matches!(component, "dialog" | "menu" | "window");
    for (key, permitted, maximum) in [
        ("radius", true, 64.),
        ("backdropBlur", material, 64.),
        ("backdropSaturation", material, 3.),
    ] {
        if paint.contains_key(key) && (state != "default" || !permitted) {
            return Err(format!("unexpected portable theme paint field {key}"));
        }
        bounded(paint, key, 0., maximum, false)?;
    }
    if let Some(role) = paint.get("opaqueFill") {
        if state != "default"
            || !material
            || !role
                .as_str()
                .and_then(|key| palette.get(key))
                .is_some_and(opaque_color)
        {
            return Err("invalid portable theme opaque fill".into());
        }
    }
    if let Some(text) = paint.get("typography") {
        let typography = fields(text, &["weight", "lineHeight"])?;
        if state != "default"
            || !matches!(
                component,
                "button" | "primaryButton" | "tab" | "field" | "dialog" | "menuItem"
            )
            || !typography
                .get("weight")
                .and_then(Value::as_u64)
                .is_some_and(|weight| (100..=900).contains(&weight) && weight % 100 == 0)
        {
            return Err("invalid portable theme typography".into());
        }
        bounded(typography, "lineHeight", 1., 2., true)?;
    }
    if let Some(value) = paint.get("gradient") {
        if paint.contains_key("fill")
            || !matches!(
                component,
                "button" | "primaryButton" | "tab" | "menuItem" | "card" | "window"
            )
        {
            return Err("invalid portable theme gradient".into());
        }
        let gradient = fields(value, &["from", "to", "angle"])?;
        for key in ["from", "to"] {
            color_role(gradient.get(key).unwrap_or(&Value::Null), palette)?;
        }
        bounded(gradient, "angle", 0., 360., true)?;
    }
    if let Some(value) = paint.get("shadow") {
        if component == "menuItem" {
            return Err("unexpected portable theme menu entry shadow".into());
        }
        let shadow = fields(value, &["x", "y", "blur", "color"])?;
        color_role(shadow.get("color").unwrap_or(&Value::Null), palette)?;
        for key in ["x", "y"] {
            bounded(shadow, key, -64., 64., true)?;
        }
        bounded(shadow, "blur", 0., 64., true)?;
    }
    Ok(())
}

/// Validate both resolved modes before they can be persisted or rendered.
/// Every paint value is data with a bounded representation, never arbitrary CSS.
pub(super) fn validate_portable_recipe(recipe: &Value) -> Check {
    let recipe = fields(
        recipe,
        &[
            "format",
            "schemaVersion",
            "id",
            "revision",
            "name",
            "author",
            "license",
            "modes",
        ],
    )?;
    let id = recipe
        .get("id")
        .and_then(Value::as_str)
        .filter(|id| super::valid_theme_id(id));
    if recipe.get("format").and_then(Value::as_str) != Some("deziro-compiled-theme")
        || recipe.get("schemaVersion").and_then(Value::as_u64) != Some(1)
        || id.is_none()
    {
        return Err("unsupported or mismatched portable theme recipe".into());
    }
    for key in ["revision", "name", "author", "license"] {
        if !recipe
            .get(key)
            .and_then(Value::as_str)
            .is_some_and(|value| value.len() <= 240 && !value.chars().any(char::is_control))
        {
            return Err(format!("invalid portable theme metadata {key}"));
        }
    }
    let modes = fields(
        recipe.get("modes").unwrap_or(&Value::Null),
        &["light", "dark"],
    )?;
    for name in ["light", "dark"] {
        let mode = fields(
            modes.get(name).unwrap_or(&Value::Null),
            &["id", "mode", "tokens", "colors", "recipes"],
        )?;
        if mode.get("id").and_then(Value::as_str) != id
            || mode.get("mode").and_then(Value::as_str) != Some(name)
        {
            return Err(format!("inconsistent portable theme mode {name}"));
        }
        let colors = object(mode.get("colors").unwrap_or(&Value::Null))?;
        if !colors.values().all(color) {
            return Err("invalid portable theme palette".into());
        }
        let tokens = mode.get("tokens").unwrap_or(&Value::Null);
        validate_tokens(tokens, colors)?;
        if tokens.get("tabSurfaceOpacityReference").is_some()
            && mode
                .get("recipes")
                .and_then(|value| value.pointer("/tab/default/fill"))
                .is_none()
        {
            return Err("portable theme opacity needs a default tab fill".into());
        }
        if let Some(value) = mode.get("recipes") {
            let recipes = fields(
                value,
                &[
                    "button",
                    "primaryButton",
                    "tab",
                    "field",
                    "dialog",
                    "menu",
                    "menuItem",
                    "card",
                    "window",
                ],
            )?;
            for (component, states) in recipes {
                for (state, paint) in fields(
                    states,
                    &[
                        "default", "hover", "pressed", "invalid", "disabled", "selected",
                    ],
                )? {
                    validate_paint(component, state, paint, colors)?;
                }
            }
        }
    }
    Ok(())
}
