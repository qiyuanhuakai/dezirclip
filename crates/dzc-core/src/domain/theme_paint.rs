//! Check the same decoration vocabulary the installed renderer consumes.
//! Keep author values intact for export. All expressions are data.
use super::{contract, Layer};
use serde_json::{Map, Value};
use std::collections::{HashMap, HashSet};

type Check = Result<(), String>;
type Fields = Map<String, Value>;

fn range(v: &Value, min: f64, max: f64) -> bool {
    v.as_f64().is_some_and(|x| (min..=max).contains(&x))
}
fn lengths(v: &Value, len: usize, max: f64) -> bool {
    v.as_array()
        .is_some_and(|a| a.len() == len && a.iter().all(|x| range(x, 0.0, max)))
}

fn allowed(map: &Fields, keys: &[&str]) -> Check {
    if let Some(name) = map.keys().find(|s| !keys.contains(&s.as_str())) {
        return Err(format!("unknown field {name:?}"));
    }
    Ok(())
}

fn expression(root: &Value) -> Check {
    let mut pending = vec![root];
    let rules = contract();
    let max = rules.limits["expressionNodes"];
    let mut nodes = 0;
    while let Some(v) = pending.pop() {
        nodes += 1;
        if nodes > max {
            return Err(format!("expression exceeds {max} nodes"));
        }
        match v {
            Value::String(s) if rules.inputs.contains(s) => (),
            Value::Array(items) => {
                let op = items
                    .first()
                    .and_then(Value::as_str)
                    .ok_or("expression expects a prefix operator")?;
                if rules.operators.get(op) != Some(&(items.len() - 1)) {
                    return Err(format!(
                        "expression: unknown operator or wrong arity for {op:?}"
                    ));
                }
                pending.extend(&items[1..]);
            }
            _ if range(v, -1e6, 1e6) => (),
            _ => return Err("expression: use a finite scalar, input or allowed operator".into()),
        }
    }
    Ok(())
}

fn animation(v: &Value, has_expr: bool) -> Check {
    let fields = v.as_object().ok_or("animation must be an object")?;
    allowed(fields, &["durationMs", "loop", "easing", "keyframes"])?;
    let limits = &contract().limits;
    if !v["durationMs"]
        .as_u64()
        .is_some_and(|d| d >= 1 && d <= limits["durationMs"] as u64)
        || v.get("loop").is_some_and(|v| !v.is_boolean())
        || v.get("easing")
            .is_some_and(|v| !contract().easing.iter().any(|name| v == name))
    {
        return Err(
            "animation: use durationMs 1..60000, boolean loop and a supported easing".into(),
        );
    }
    let Some(frames) = v.get("keyframes") else {
        return if has_expr {
            Ok(())
        } else {
            Err("animation requires keyframes or an expression".into())
        };
    };
    let frames = frames
        .as_array()
        .ok_or("animation.keyframes must be an array")?;
    if frames.is_empty() && has_expr {
        return Ok(());
    }
    if !(2..=limits["keyframes"]).contains(&frames.len()) {
        return Err("animation requires 2..32 keyframes".into());
    }
    let mut prev = -1f32;
    for (i, f) in frames.iter().enumerate() {
        allowed(f.as_object().ok_or("invalid keyframe")?, &["at", "value"])?;
        let pos = f["at"].as_f64().unwrap_or(-1.) as f32;
        if !range(&f["at"], 0., 1.)
            || !range(&f["value"], 0., 1.)
            || pos <= prev
            || (i == 0 && pos != 0.)
        {
            return Err(format!(
                "animation.keyframes[{i}] must increase from 0 to 1, value within 0..1"
            ));
        }
        prev = pos;
    }
    if prev != 1. {
        return Err("last keyframe must be at 1".into());
    }
    Ok(())
}

pub(super) fn contour(v: &Value) -> Check {
    let commands = v
        .as_array()
        .ok_or("commands expects arrays beginning with M and ending in Z")?;
    if !(4..=contract().limits["commands"]).contains(&commands.len()) {
        return Err("commands requires 4..256 segments".into());
    }
    for (i, r) in commands.iter().enumerate() {
        let row = r.as_array().ok_or("command must be an array")?;
        let op = row.first().and_then(Value::as_str).unwrap_or("");
        let n = match op {
            "M" | "L" => 2,
            "Q" => 4,
            "C" => 6,
            "Z" => 0,
            _ => return Err(format!("commands[{i}]: expected M, L, Q, C or Z")),
        };
        if row.len() != n + 1
            || (op == "M") != (i == 0)
            || (op == "Z") != (i + 1 == commands.len())
            || !row[1..].iter().all(|p| range(p, 0., 1.))
        {
            return Err(format!(
                "commands[{i}]: use a single closed contour with normalized coordinates"
            ));
        }
    }
    Ok(())
}

fn color(v: &Value, recipe: &Value) -> Check {
    let role = v.as_str().unwrap_or("");
    if role.is_empty()
        || role.len() > 64
        || !role
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || b == b'-' || b == b'_')
        || !["light", "dark"]
            .iter()
            .all(|mode| recipe["modes"][mode]["colors"].get(role).is_some())
    {
        return Err(format!(
            "color must name a palette role in both modes: {role:?}"
        ));
    }
    Ok(())
}

fn stops(v: &Value, recipe: &Value) -> Check {
    let points = v.as_array().ok_or("stops must be an array")?;
    if !(2..=contract().limits["stops"]).contains(&points.len()) {
        return Err("stops requires 2..16 color stops".into());
    }
    let mut prev = -1f32;
    for (i, stop) in points.iter().enumerate() {
        allowed(
            stop.as_object().ok_or("invalid color stop")?,
            &["at", "color"],
        )?;
        let pos = stop["at"].as_f64().unwrap_or(-1.) as f32;
        if !range(&stop["at"], 0., 1.) || pos <= prev {
            return Err(format!("stops[{i}].at must increase within 0..1"));
        }
        color(&stop["color"], recipe).map_err(|e| format!("stops[{i}]: {e}"))?;
        prev = pos;
    }
    Ok(())
}

fn validate_item(l: &Layer, recipe: &Value, assets: &HashMap<&str, &str>, advanced: bool) -> Check {
    let contract = contract();
    let target = contract.targets.get(&l.target).ok_or("unknown target")?;
    let kind = l.kind();
    let state = l.state();
    if !target.states.iter().any(|s| s == state) {
        return Err(format!("unsupported state {state:?} on {}", l.target));
    }
    if !target.paint.iter().any(|s| s == kind) {
        return Err(format!("unsupported paint {kind:?} on {}", l.target));
    }
    let p = &l.paint;
    let fields = p.as_object().ok_or("paint must be an object")?;
    let [required, optional] = &contract.parameters[kind];
    let geometry = matches!(kind, "path" | "corners" | "chamfer");
    if geometry && advanced && state != "default" {
        return Err("a shared custom contour requires the default state".into());
    }
    for key in required {
        if !fields.contains_key(key) {
            return Err(format!("{kind} requires {key}"));
        }
    }
    for (key, v) in fields {
        if key == "type" || required.contains(key) || optional.contains(key) {
            continue;
        }
        if advanced && !geometry {
            match key.as_str() {
                "opacity" if range(v, 0., 1.) => continue,
                "expression" => {
                    expression(v)?;
                    continue;
                }
                "animation" => {
                    animation(v, fields.contains_key("expression"))?;
                    continue;
                }
                _ => (),
            }
        }
        return Err(format!("unsupported or invalid {key} on {kind}"));
    }
    if let Some(c) = p.get("color") {
        color(c, recipe)?;
    }
    match kind {
        "path" => contour(&p["commands"])?,
        "chamfer" if !range(&p["size"], 1., 16.) => return Err("chamfer.size outside 1..16".into()),
        "stroke" if !lengths(&p["widths"], 4, 4.) => {
            return Err("widths needs four lengths in 0..4".into())
        }
        "corners" if !lengths(&p["radii"], 4, 64.) => {
            return Err("radii needs four lengths in 0..64".into())
        }
        "shadow" | "innerGlow" => {
            if ["x", "y"]
                .iter()
                .any(|k| p.get(k).is_some_and(|n| !range(n, -16., 16.)))
                || !range(&p["blur"], 0., 32.)
                || p.get("spread").is_some_and(|n| !range(n, -8., 8.))
                || p.get("inset").is_some_and(|n| !n.is_boolean())
            {
                return Err("invalid shadow offset, blur, spread or inset".into());
            }
        }
        "radial" | "linear" => {
            stops(&p["stops"], recipe)?;
            if p.get("angle").is_some_and(|v| !range(v, -360., 360.))
                || p.get("center").is_some_and(|v| !lengths(v, 2, 1.))
                || p.get("radius").is_some_and(|v| !range(v, 0., 4.))
            {
                return Err("invalid gradient angle, center or radius".into());
            }
        }
        "grid" | "stripes" => {
            if !range(&p["step"], 4., 256.)
                || !p["width"].as_f64().is_some_and(|x| {
                    x > 0. && x <= 8f64.min(p["step"].as_f64().unwrap_or_default() / 2.)
                })
            {
                return Err("use step 4..256 and positive width up to min(step/2, 8)".into());
            }
        }
        "texture" | "icon" => {
            let id = p["asset"].as_str().ok_or("asset must be a resource ID")?;
            let mime = assets.get(id).ok_or_else(|| {
                format!(
                    "missing offline asset {id:?}, use a theme package with a declared resource"
                )
            })?;
            if kind == "icon"
                && (*mime != "image/svg+xml"
                    || !range(&p["x"], 0., 1.)
                    || !range(&p["y"], 0., 1.)
                    || !range(&p["size"], 4., 128.))
            {
                return Err("icon requires a static SVG, size 4..128 and normalized x/y".into());
            }
            if kind == "texture" && !matches!(*mime, "image/png" | "image/webp") {
                return Err("texture must reference PNG or WebP".into());
            }
        }
        _ => (),
    }
    Ok(())
}

pub(super) fn validate(
    layers: &[Layer],
    recipe: &Value,
    assets: &HashMap<&str, &str>,
    easing: bool,
) -> Check {
    let limits = &contract().limits;
    if layers.len() > limits["layers"] {
        return Err("native.layers exceeds 32 layers".into());
    }
    // Legacy state-dependent corners have no animation and still use the
    // simple renderer. The advanced renderer has one clip path per target.
    let mut advanced = HashSet::new();
    let mut strokes = HashSet::new();
    for l in layers {
        if !matches!(l.target.as_str(), "card" | "section") {
            continue;
        }
        if easing
            || !matches!(l.kind(), "corners" | "chamfer" | "shadow" | "stroke")
            || l.kind() == "stroke" && !strokes.insert((&l.target, l.state()))
            || matches!(l.state(), "disabled" | "dragging" | "focus")
            || l.target == "section" && matches!(l.state(), "hover" | "pressed")
            || ["opacity", "animation", "expression"]
                .iter()
                .any(|&k| l.paint.get(k).is_some())
        {
            advanced.insert(&l.target);
        }
    }
    let mut contours = HashSet::new();
    let mut shadows = HashMap::new();
    for (i, l) in layers.iter().enumerate() {
        let custom = advanced.contains(&l.target);
        let at = |e: &str| format!("native.layers[{i}].paint: {e}");
        if custom
            && matches!(l.kind(), "path" | "chamfer" | "corners")
            && !contours.insert(&l.target)
        {
            return Err(at("use one shared contour per surface"));
        }
        if matches!(l.kind(), "shadow" | "innerGlow") {
            let count = shadows.entry(&l.target).or_insert(0usize);
            *count += 1;
            if *count > limits["shadows"] {
                return Err(at("at most four shadows per surface"));
            }
        }
        validate_item(l, recipe, assets, custom).map_err(|e| at(&e))?;
    }
    Ok(())
}
