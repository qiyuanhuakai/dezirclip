//! A bounded composition of existing, host-owned desktop slots.
//! No node carries a callback, external reference or user-data expression.
use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::collections::HashSet;

type Check = Result<(), String>;

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", deny_unknown_fields)]
pub struct Layout {
    pub breakpoint: u16,
    pub wide: Branch,
    pub narrow: Branch,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub quick_paste: Option<QuickPaste>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub window: Option<Shape>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", deny_unknown_fields)]
pub struct Branch {
    pub tree: Node,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub card: Option<Vec<String>>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub toolbar: Option<Toolbar>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub settings: Option<Settings>,
}

// The only floating layer allowed in a stack is a product activity indicator.
// Menus, dialogs and privacy prompts stay in the application overlay root.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(
    tag = "kind",
    rename_all = "camelCase",
    rename_all_fields = "camelCase",
    deny_unknown_fields
)]
pub enum Node {
    Container {
        padding: u8,
        child: Box<Node>,
    },
    Stack {
        child: Box<Node>,
        overlay: String,
    },
    Row {
        children: Vec<Node>,
        width: u16,
    },
    Column {
        children: Vec<Node>,
    },
    Grid {
        columns: u8,
        min_width: u16,
        gap: u8,
        child: Box<Node>,
    },
    Slot {
        id: String,
        #[serde(default, skip_serializing_if = "Option::is_none")]
        mode: Option<String>,
    },
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", deny_unknown_fields)]
pub struct Toolbar {
    pub groups: Vec<Vec<String>>,
    pub visible: u8,
    #[serde(default)]
    pub dense: bool,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", deny_unknown_fields)]
pub struct Settings {
    pub mode: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub order: Option<Vec<String>>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", deny_unknown_fields)]
pub struct QuickPaste {
    pub mode: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub full_sectors: Option<u8>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub half_sectors: Option<u8>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub window: Option<Shape>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(tag = "kind", rename_all = "camelCase", deny_unknown_fields)]
pub enum Shape {
    Rect,
    Rounded { radius: u8 },
    Path { commands: Value },
}

impl Shape {
    fn validate(&self) -> Check {
        match self {
            Self::Rect => Ok(()),
            Self::Rounded { radius } if *radius <= 48 => Ok(()),
            Self::Rounded { .. } => Err("radius must be in 0..48".into()),
            Self::Path { commands } => validate_window_path(commands),
        }
    }
}

// The inner 94% must stay available for host chrome, including the
// close and restore commands. Keep each Bézier control hull outside this
// inset. Checking endpoints alone would accept a curve crossing the body.
// For a closed contour avoiding the center, the chord polygon has the
// same winding there as the curves (the straight-line homotopy avoids it).
fn validate_window_path(commands: &Value) -> Check {
    super::native::check_contour(commands)?;
    let rows = commands.as_array().ok_or("commands: expected an array")?;
    let mut first = [0., 0.];
    let mut previous = first;
    let mut inside = false;
    for (i, row) in rows.iter().enumerate() {
        let values = row.as_array().ok_or("commands: expected a segment")?;
        let mut hull = vec![previous];
        for pair in values[1..].chunks_exact(2) {
            hull.push([
                pair[0].as_f64().ok_or("commands: invalid x")?,
                pair[1].as_f64().ok_or("commands: invalid y")?,
            ]);
        }
        if values[0] == "Z" {
            hull.push(first)
        }
        let current = *hull.last().ok_or("commands: missing endpoint")?;
        if i == 0 {
            first = current;
        } else {
            // Convex guard with small corner chamfers. The content inset
            // is shared by history, settings, dialogs and linear quick paste.
            let outside = (0..4).any(|corner| {
                let offset = |[x, y]: [f64; 2]| {
                    [
                        if corner & 1 == 0 { x } else { 1. - x },
                        if corner & 2 == 0 { y } else { 1. - y },
                    ]
                };
                hull.iter().all(|&p| offset(p)[0] <= 0.03 + f64::EPSILON)
                    || hull.iter().all(|&p| offset(p)[1] <= 0.03 + f64::EPSILON)
                    || hull
                        .iter()
                        .all(|&p| offset(p).iter().sum::<f64>() <= 0.06 + f64::EPSILON)
            });
            if !outside {
                return Err(format!("commands[{i}]: keep each window segment and its controls in the 3% edge or 6% corner margin; leave room for required controls"));
            }
            if (previous[1] > 0.5) != (current[1] > 0.5)
                && previous[0]
                    + (0.5 - previous[1]) * (current[0] - previous[0]) / (current[1] - previous[1])
                    > 0.5
            {
                inside = !inside;
            }
        }
        previous = current;
    }
    if !inside {
        return Err(
            "commands: window contour must surround the content and required controls".into(),
        );
    }
    Ok(())
}

fn ordered<'a>(field: &str, items: impl IntoIterator<Item = &'a String>, all: &[&str]) -> Check {
    let mut seen = HashSet::new();
    for item in items {
        if !all.contains(&item.as_str()) {
            return Err(format!("{field}: unknown slot {item:?}"));
        }
        if !seen.insert(item.as_str()) {
            return Err(format!("{field}: duplicate slot {item:?}"));
        }
    }
    for key in all {
        if !seen.contains(key) {
            return Err(format!("{field}: restore required slot {key}"));
        }
    }
    Ok(())
}

impl Layout {
    pub fn validate(&self) -> Check {
        if !(520..=1600).contains(&self.breakpoint) {
            return Err("layout.breakpoint must be 520..1600 DIP".into());
        }
        for (name, branch) in [("narrow", &self.narrow), ("wide", &self.wide)] {
            branch
                .validate((name == "wide").then_some(self.breakpoint))
                .map_err(|e| format!("layout.{name}.{e}"))?;
        }
        if let Some(shape) = &self.window {
            shape.validate().map_err(|e| format!("layout.window.{e}"))?
        }
        if let Some(q) = &self.quick_paste {
            match q.mode.as_str(){
    "list" if q.full_sectors.is_none()&&q.half_sectors.is_none()=>{},
    "ring"|"single-ring" if q.window.is_none() && q.full_sectors.is_none_or(|n|(3..=12).contains(&n))&&q.half_sectors.is_none_or(|n|(3..=8).contains(&n))=>{},
    _=>return Err("layout.quickPaste: use list with optional window, or ring/single-ring with 3..12 fullSectors and 3..8 halfSectors".into())
   }
            if let Some(shape) = &q.window {
                shape
                    .validate()
                    .map_err(|e| format!("layout.quickPaste.window.{e}"))?
            }
        }
        Ok(())
    }
}

impl Branch {
    fn validate(&self, wide: Option<u16>) -> Check {
        let mut root = &self.tree;
        let mut inset = 0u16;
        let mut stack = false;
        for depth in 1.. {
            if depth > 4 {
                return Err("tree: too many nested containers".into());
            }
            match root {
                Node::Container { padding, child } if *padding <= 24 => {
                    inset += 2 * u16::from(*padding);
                    if inset > 48 {
                        return Err("tree: combined padding cannot exceed 24 DIP per side".into());
                    }
                    root = child;
                }
                Node::Stack { overlay, child } if !stack && overlay == "activity" => {
                    stack = true;
                    root = child;
                }
                _ => break,
            }
        }
        let (children, rail) = match root {
            Node::Row { children, width } if wide.is_some() && (84..=256).contains(width) => {
                (children, *width)
            }
            Node::Column { children } => (children, 0),
            _ => {
                return Err("tree: use column, or a wide row with navigation width 84..256".into())
            }
        };
        if children.len() != 2 {
            return Err("tree.children: expected navigation and history exactly once".into());
        }
        let is_nav = |v: &Node| matches!(v,Node::Slot{id,mode:None} if id=="navigation");
        if is_nav(&children[0]) == is_nav(&children[1]) {
            return Err("tree.children: missing or duplicate navigation slot".into());
        }
        let mut history = &children[usize::from(is_nav(&children[0]))];
        let mut required = 280;
        if let Node::Grid {
            columns,
            min_width,
            gap,
            child,
        } = history
        {
            if wide.is_none()
                || !(2..=6).contains(columns)
                || !(220..=560).contains(min_width)
                || *gap > 32
            {
                return Err(
                    "tree.grid: wide layouts allow 2..6 columns, minWidth 220..560 and gap 0..32"
                        .into(),
                );
            }
            required = *min_width;
            history = child;
        }
        if !matches!(history,Node::Slot{id,mode} if id=="history" && matches!(mode.as_deref(), None|Some("list"|"compact")))
        {
            return Err("tree: expected history with optional list or compact mode".into());
        }
        if wide.is_some_and(|w| w < rail + inset + required) {
            return Err(
                "tree: increase the breakpoint to fit navigation and one history column".into(),
            );
        }
        if let Some(parts) = &self.card {
            ordered(
                "card",
                parts,
                &["leading", "heading", "body", "detail", "badges", "actions"],
            )?
        }
        if let Some(t) = &self.toolbar {
            if !(1..=5).contains(&t.visible)
                || t.groups.is_empty()
                || t.groups.iter().any(Vec::is_empty)
            {
                return Err("toolbar: use nonempty groups and 1..5 visible actions".into());
            }
            ordered(
                "toolbar.groups",
                t.groups.iter().flatten(),
                &["pin", "clear", "tags", "emoji", "settings"],
            )?;
        }
        if let Some(s) = &self.settings {
            if s.mode != "single"
                && !(matches!(s.mode.as_str(), "columns" | "rail") && wide.is_some())
            {
                return Err(
                    "settings.mode: choose single, or columns/rail for the wide branch".into(),
                );
            }
            if let Some(order) = &s.order {
                ordered(
                    "settings.order",
                    order,
                    &[
                        "general",
                        "clipboard",
                        "privacy",
                        "appearance",
                        "applications",
                        "data",
                        "tools",
                        "about",
                    ],
                )?
            }
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn window_contours_cannot_hide_required_controls() {
        let window = json!([
            ["M", 0.06, 0],
            ["L", 1, 0],
            ["L", 1, 1],
            ["L", 0, 1],
            ["L", 0, 0.06],
            ["Q", 0, 0, 0.06, 0],
            ["Z"]
        ]);
        validate_window_path(&window).unwrap();
        for invalid in [
            json!([["M", 0, 0], ["L", 1, 0], ["L", 0, 1], ["Z"]]),
            json!([["M", 0, 0], ["L", 0.01, 0], ["L", 0.01, 0.01], ["Z"]]),
            json!([
                ["M", 0, 0],
                ["C", 0.2, 0.9, 0.7, 0.95, 1, 0],
                ["L", 1, 1],
                ["L", 0, 1],
                ["Z"]
            ]),
        ] {
            super::super::native::check_contour(&invalid).unwrap();
            assert!(validate_window_path(&invalid)
                .unwrap_err()
                .contains("required controls"));
        }
    }
}
