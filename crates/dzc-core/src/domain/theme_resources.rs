//! Asset validation for both theme package formats. Asset names never reach
//! a file-system resolver at read time, including paths embedded in SVG.
use super::{digest, MAX_EXPANDED};
use serde::{Deserialize, Serialize};
use std::collections::{HashMap, HashSet};
use std::io::Cursor;

const MAX_DIMENSION: u32 = 4096;
const MAX_PIXELS: u64 = 16 << 20;
const SVG_NS: &str = "http://www.w3.org/2000/svg";

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Resource {
    pub id: String,
    pub path: String,
    #[serde(rename = "type")]
    pub mime: String,
    pub size: u32,
    pub sha256: String,
}

fn component(name: &str) -> bool {
    if name.is_empty() || matches!(name, "con" | "prn" | "aux" | "nul") {
        return false;
    }
    if name.len() == 4
        && (name.starts_with("com") || name.starts_with("lpt"))
        && name.as_bytes()[3].is_ascii_digit()
    {
        return false;
    }
    name.bytes()
        .all(|b| b.is_ascii_lowercase() || b.is_ascii_digit() || matches!(b, b'_' | b'-'))
}

pub fn asset_type(name: &str) -> Option<&'static str> {
    if name == "preview.webp" {
        return Some("image/webp");
    }
    if name.len() > 192 {
        return None;
    }
    let (stem, extension) = name.strip_prefix("assets/")?.rsplit_once('.')?;
    if !stem.split('/').all(component) {
        return None;
    }
    match extension {
        "png" => Some("image/png"),
        "webp" => Some("image/webp"),
        "svg" => Some("image/svg+xml"),
        _ => None,
    }
}

pub(super) fn validate_list(list: &[Resource]) -> Result<HashMap<&str, &str>, String> {
    if list.len() > super::MAX_ENTRIES - 2 {
        return Err("resources: too many asset declarations".into());
    }
    let mut names = HashSet::new();
    let mut types = HashMap::new();
    let mut total = 0u64;
    for (i, r) in list.iter().enumerate() {
        let id = &r.id;
        total += u64::from(r.size);
        if id.len() > 64
            || !id.starts_with(|c: char| c.is_ascii_lowercase())
            || !id
                .bytes()
                .all(|b| b.is_ascii_lowercase() || b.is_ascii_digit() || matches!(b, b'_' | b'-'))
            || types.insert(id.as_str(), r.mime.as_str()).is_some()
        {
            return Err(format!("resources[{i}].id: unknown syntax or duplicate ID"));
        }
        if asset_type(&r.path) != Some(r.mime.as_str()) || !names.insert(&r.path) {
            return Err(format!(
                "resources[{i}].path: unsafe, duplicate or mismatched asset type"
            ));
        }
        if r.size == 0 || total > MAX_EXPANDED as u64 {
            return Err(format!("resources[{i}].size: empty or over budget"));
        }
        if !super::is_digest(&r.sha256) {
            return Err(format!(
                "resources[{i}].sha256: expected a lowercase hexadecimal SHA-256"
            ));
        }
    }
    Ok(types)
}

fn number(value: &str) -> Option<f64> {
    value
        .parse::<f64>()
        .ok()
        .filter(|n| (0.0..=f64::from(MAX_DIMENSION)).contains(n))
}

fn svg(data: &[u8]) -> Result<(), String> {
    if data.len() > 64 << 10 || data.iter().any(|b| matches!(b, b'&' | b'!' | b'?')) {
        return Err("only static SVG up to 64 KiB is accepted".into());
    }
    let raw = std::str::from_utf8(data).map_err(|_| "SVG must be UTF-8")?;
    let doc = roxmltree::Document::parse_with_options(
        raw,
        roxmltree::ParsingOptions {
            nodes_limit: 1024,
            ..Default::default()
        },
    )
    .map_err(|e| format!("invalid SVG: {e}"))?;
    let root = doc.root_element();
    if !root.has_tag_name((SVG_NS, "svg"))
        || root.attributes().len() != 1
        || root.namespaces().len() != 1
        || root.default_namespace() != Some(SVG_NS)
    {
        return Err("expected svg with xmlns and viewBox only".into());
    }
    let dims = root
        .attribute("viewBox")
        .unwrap_or_default()
        .split_whitespace()
        .collect::<Vec<_>>();
    if dims.len() != 4
        || dims[..2] != ["0", "0"]
        || dims[2..].iter().any(|v| number(v).is_none_or(|n| n < 1.0))
    {
        return Err("invalid SVG viewBox, expected 0 0 width height".into());
    }
    let mut commands = 0;
    for element in root.descendants().skip(1) {
        if element.is_text() && element.text().is_some_and(|s| s.trim().is_empty()) {
            continue;
        }
        if element.parent() != Some(root)
            || !element.has_tag_name((SVG_NS, "path"))
            || element
                .attributes()
                .any(|a| a.namespace().is_some() || !matches!(a.name(), "d" | "fill"))
            || element.namespaces().len() != 1
        {
            return Err("SVG allows only local path elements with d and optional fill".into());
        }
        if let Some(color) = element.attribute("fill") {
            if color != "currentColor"
                && !color
                    .strip_prefix('#')
                    .is_some_and(|v| v.len() == 6 && v.bytes().all(|b| b.is_ascii_hexdigit()))
            {
                return Err("SVG fill must be currentColor or #rrggbb".into());
            }
        }
        let items = element
            .attribute("d")
            .unwrap_or_default()
            .split_whitespace()
            .collect::<Vec<_>>();
        if items.len() < 10 || items[0] != "M" || items.last() != Some(&"Z") {
            return Err("SVG path must be closed with spaced absolute commands".into());
        }
        let mut i = 0;
        while i < items.len() {
            let op = items[i];
            let args = match op {
                "M" | "L" => 2,
                "Q" => 4,
                "C" => 6,
                "Z" => 0,
                _ => return Err("unknown SVG path command".into()),
            };
            commands += 1;
            if commands > 256
                || i + args >= items.len()
                || (op == "M") != (i == 0)
                || (op == "Z") != (i + 1 == items.len())
                || items[i + 1..i + 1 + args]
                    .iter()
                    .any(|s| number(s).is_none())
            {
                return Err("invalid SVG command, coordinate or segment count".into());
            }
            i += args + 1;
        }
    }
    if commands == 0 {
        return Err("missing SVG paths".into());
    }
    Ok(())
}

pub(super) fn verify(asset: &Resource, bytes: &[u8], pixels: &mut u64) -> Result<(), String> {
    if asset.size as usize != bytes.len() || digest(bytes) != asset.sha256 {
        return Err("size or SHA-256 mismatch".into());
    }
    if asset.mime == "image/svg+xml" {
        return svg(bytes);
    }
    let format = match asset.mime.as_str() {
        "image/png" => image::ImageFormat::Png,
        "image/webp" => image::ImageFormat::WebP,
        _ => return Err("unsupported asset type".into()),
    };
    if image::guess_format(bytes).ok() != Some(format) {
        return Err("file header differs from the declared bitmap type".into());
    }
    let reader = || {
        let mut r = image::ImageReader::with_format(Cursor::new(bytes), format);
        let mut limits = image::Limits::default();
        limits.max_image_width = Some(MAX_DIMENSION);
        limits.max_image_height = Some(MAX_DIMENSION);
        limits.max_alloc = Some(128 << 20);
        r.limits(limits);
        r
    };
    let (w, h) = reader()
        .into_dimensions()
        .map_err(|e| format!("invalid bitmap dimensions: {e}"))?;
    if w == 0 || h == 0 || w > MAX_DIMENSION || h > MAX_DIMENSION {
        return Err("expected a bitmap up to 4096 by 4096".into());
    }
    *pixels += u64::from(w) * u64::from(h);
    if *pixels > MAX_PIXELS {
        return Err("combined image pixel limit exceeded".into());
    }
    // Decode one image at a time. Corrupt data cannot be committed for a
    // renderer to discover on the next launch.
    let image = reader()
        .decode()
        .map_err(|e| format!("invalid bitmap: {e}"))?;
    if image.width() != w || image.height() != h {
        return Err("decoded image dimensions changed".into());
    }
    Ok(())
}
