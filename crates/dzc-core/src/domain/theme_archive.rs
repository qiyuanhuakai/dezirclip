//! Portable and application themes share one reader and one resource budget.
//! Reading directly into bounded buffers avoids extracting author paths.
use super::{json, native, ThemePackage, MAX_THEME_BYTES};
use serde::{Deserialize, Serialize};
use serde_json::{Map, Value};
use sha2::{Digest, Sha256};
use std::collections::{BTreeMap, HashMap};
use std::io::{Cursor, Read, Write};
use zip::{write::SimpleFileOptions, CompressionMethod, ZipArchive, ZipWriter};
#[path = "theme_resources.rs"]
mod resources;
pub use resources::{asset_type, Resource};

pub const MAX_ARCHIVE: usize = 8 << 20;
pub const MAX_EXPANDED: usize = 32 << 20;
pub const MAX_ENTRIES: usize = 128;
pub const PORTABLE: &str = "dezirotheme";
pub const APPLICATION: &str = "dzctheme";

pub fn digest(bytes: &[u8]) -> String {
    format!("{:x}", Sha256::digest(bytes))
}
fn is_digest(value: &str) -> bool {
    value.len() == 64
        && value
            .bytes()
            .all(|b| b.is_ascii_digit() || matches!(b, b'a'..=b'f'))
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
struct Manifest {
    format: String,
    version: u32,
    id: String,
    entry: String,
    author: String,
    license: String,
    requires: Vec<String>,
    resources: Vec<Resource>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    components: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    skin: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    layout: Option<String>,
}

// The settings entry is an index. Blobs live once in the same SQLite
// transaction and are never attached to recurring settings snapshots.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Bundle {
    pub format: String,
    pub sha256: String,
    pub size: u32,
    pub requires: Vec<String>,
    pub resources: Vec<Resource>,
}

impl Bundle {
    pub(super) fn validate(&self) -> Result<HashMap<&str, &str>, String> {
        if !matches!(self.format.as_str(), PORTABLE | APPLICATION)
            || !is_digest(&self.sha256)
            || self.size == 0
            || self.size as usize > MAX_ARCHIVE
        {
            return Err("bundle: invalid type, byte count or digest".into());
        }
        native::check_required(&self.requires).map_err(|e| format!("bundle.{e}"))?;
        resources::validate_list(&self.resources)
    }
}

fn describe<E: std::fmt::Display>(e: E) -> String {
    format!("theme archive: {e}")
}
fn document(path: &str) -> bool {
    matches!(
        path,
        "manifest.json" | "theme.json" | "components.json" | "layout.json"
    )
}
type Files = BTreeMap<String, Vec<u8>>;

fn read_members(bytes: &[u8]) -> Result<Files, String> {
    if bytes.len() > MAX_ARCHIVE || !bytes.starts_with(b"PK\x03\x04") {
        return Err("expected a ZIP up to 8 MiB".into());
    }
    let mut z = ZipArchive::new(Cursor::new(bytes)).map_err(describe)?;
    if z.len() > MAX_ENTRIES || z.offset() != 0 || z.has_duplicate_names() {
        return Err("duplicate, prefixed or more than 128 ZIP entries".into());
    }
    z.validate_header_consistency().map_err(describe)?;
    let (mut total, mut docs) = (0u64, 0u64);
    let mut files = BTreeMap::new();
    for i in 0..z.len() {
        let f = z.by_index_data(i).map_err(describe)?;
        let name =
            std::str::from_utf8(f.name_raw()).map_err(|_| "ZIP member name must be UTF-8")?;
        if !f.is_file()
            || f.encrypted()
            || f.unix_mode()
                .is_some_and(|m| !matches!(m & 0o170000, 0 | 0o100000))
            || !matches!(
                f.compression(),
                CompressionMethod::Stored | CompressionMethod::Deflated
            )
            || (!document(name) && asset_type(name).is_none())
        {
            return Err(format!(
                "member {i}: unsafe path, link, device, encryption or unsupported file type"
            ));
        }
        if f.size() > MAX_EXPANDED as u64 - total {
            return Err("expanded theme exceeds 32 MiB".into());
        }
        total += f.size();
        if document(name) {
            docs += f.size();
            if docs > MAX_THEME_BYTES as u64 {
                return Err("theme descriptions exceed 256 KiB".into());
            }
        }
    }
    for i in 0..z.len() {
        let f = z.by_index(i).map_err(describe)?;
        let size = f.size();
        let name = std::str::from_utf8(f.name_raw())
            .map_err(|_| "entry must be UTF-8")?
            .to_owned();
        let mut buf = Vec::with_capacity(size as usize);
        f.take(size + 1).read_to_end(&mut buf).map_err(describe)?;
        if buf.len() as u64 != size || files.insert(name, buf).is_some() {
            return Err("inconsistent ZIP size or duplicate member".into());
        }
    }
    Ok(files)
}

fn member(files: &mut Files, path: &str) -> Result<Vec<u8>, String> {
    files
        .remove(path)
        .ok_or_else(|| format!("missing or reused {path}"))
}
fn object(bytes: &[u8], file: &str) -> Result<Map<String, Value>, String> {
    let v: Value = json::read(bytes, file)?;
    json::concrete(&v, file)?;
    if let Value::Object(o) = v {
        Ok(o)
    } else {
        Err(format!("{file}: expected an object"))
    }
}

fn manifest(bytes: &[u8]) -> Result<Manifest, String> {
    let raw: Value = json::read(bytes, "manifest.json")?;
    json::concrete(&raw, "manifest.json")?;
    let m: Manifest = json::read(bytes, "manifest.json")?;
    if m.version != 1
        || m.entry != "theme.json"
        || !super::valid_theme_id(&m.id)
        || !matches!(m.components.as_deref(), None | Some("components.json"))
        || !matches!(m.layout.as_deref(), None | Some("layout.json"))
    {
        return Err("manifest.json: expected package version 1, theme.json and optional components.json / layout.json".into());
    }
    super::check_label(&m.author, 80, "manifest.author")?;
    super::check_label(&m.license, 256, "manifest.license")?;
    match m.format.as_str() {
        PORTABLE if m.layout.is_none() && m.skin.is_none() => {}
        APPLICATION if m.skin.as_deref() == Some("native") => {}
        _ => return Err(
            "manifest.json: dezirotheme has no app skin or layout, dzctheme requires skin=native"
                .into(),
        ),
    }
    native::check_required(&m.requires).map_err(|e| format!("manifest.json.{e}"))?;
    resources::validate_list(&m.resources)?;
    Ok(m)
}

fn assemble(m: &Manifest, files: &mut Files) -> Result<ThemePackage, String> {
    let mut entry = object(&member(files, &m.entry)?, "theme.json")?;
    if entry.contains_key("bundle") || entry.contains_key("base") || entry.contains_key("css") {
        return Err("theme.json: a packaged V3 entry must omit bundle, base and css".into());
    }
    if m.format == PORTABLE {
        if entry.contains_key("layout")
            || entry.contains_key("license")
            || entry.get("format").and_then(Value::as_str) != Some("deziro-native-theme")
        {
            return Err("theme.json: expected deziro-native-theme without app fields".into());
        }
        entry.insert("format".into(), "dezirclip-theme".into());
    }
    if let Some(path) = &m.components {
        let obj = object(&member(files, path)?, path)?;
        let common = entry
            .get_mut("native")
            .and_then(Value::as_object_mut)
            .ok_or("theme.json: missing native")?;
        for (k, v) in obj {
            if !matches!(k.as_str(), "controls" | "layers" | "typography")
                || common.insert(k.clone(), v).is_some()
            {
                return Err(format!("components.json: duplicate or unknown field {k:?}"));
            }
        }
    }
    if let Some(path) = &m.layout {
        if entry.contains_key("layout") {
            return Err("layout has two definitions".into());
        }
        let layout = object(&member(files, path)?, path)?;
        entry.insert("layout".into(), Value::Object(layout));
    }
    let theme: ThemePackage =
        json::read(&serde_json::to_vec(&entry).map_err(describe)?, "theme.json")?;
    if theme.version != 3
        || theme.id != m.id
        || theme.author.as_deref() != Some(&m.author)
        || theme.recipe.as_ref().and_then(|v| v["license"].as_str()) != Some(&m.license)
    {
        return Err("theme.json: mismatched V3 identity, author or recipe license".into());
    }
    Ok(theme)
}

/// A validated archive. The renderer only receives the bytes indexed by its manifest.
pub struct Opened {
    pub theme: ThemePackage,
    pub assets: BTreeMap<String, Vec<u8>>,
}

pub fn open(bytes: &[u8]) -> Result<Opened, String> {
    let mut files = read_members(bytes)?;
    let m = manifest(&member(&mut files, "manifest.json")?)?;
    let mut theme = assemble(&m, &mut files)?;
    let mut pixels = 0;
    for (i, r) in m.resources.iter().enumerate() {
        let data = files
            .get(&r.path)
            .ok_or_else(|| format!("resources[{i}]: missing {}", r.path))?;
        resources::verify(r, data, &mut pixels)
            .map_err(|e| format!("resources[{i}] {}: {e}", r.path))?;
    }
    if files.len() != m.resources.len() {
        return Err("undeclared ZIP member or unexpected layout".into());
    }
    theme.bundle = Some(Bundle {
        format: m.format,
        sha256: digest(bytes),
        size: bytes.len() as u32,
        resources: m.resources,
        requires: m.requires,
    });
    theme.validate()?;
    Ok(Opened {
        theme,
        assets: files,
    })
}

/// Build an archive from an already selected directory. The caller supplies
/// bytes only. A source manifest, if present, pins custom IDs and paths. Its
/// digests are recomputed so artists can edit the artwork in place.
pub fn pack(
    mut files: BTreeMap<String, Vec<u8>>,
    format: &str,
    strip_layout: bool,
) -> Result<Vec<u8>, String> {
    if !matches!(format, APPLICATION | PORTABLE) {
        return Err("choose dzctheme or dezirotheme".into());
    }
    if files.len() > MAX_ENTRIES
        || files.values().map(Vec::len).sum::<usize>() > MAX_EXPANDED
        || files
            .iter()
            .filter(|(f, _)| document(f))
            .map(|(_, b)| b.len())
            .sum::<usize>()
            > MAX_THEME_BYTES
    {
        return Err("too many files, total over 32 MiB or descriptions over 256 KiB".into());
    }
    let mut entry = object(&member(&mut files, "theme.json")?, "theme.json")?;
    let original = files
        .remove("manifest.json")
        .map(|b| manifest(&b))
        .transpose()?;
    let name = entry.get("format").and_then(Value::as_str);
    if !matches!(name, Some("deziro-native-theme" | "dezirclip-theme"))
        || entry.get("version").and_then(Value::as_u64) != Some(3)
    {
        return Err("theme.json: supply a V3 author entry".into());
    }
    let id = entry
        .get("id")
        .and_then(Value::as_str)
        .ok_or("missing theme.id")?
        .to_owned();
    let author = entry
        .get("author")
        .and_then(Value::as_str)
        .ok_or("missing theme.author")?
        .to_owned();
    let license = entry
        .get("recipe")
        .and_then(|v| v["license"].as_str())
        .ok_or("missing theme.recipe.license")?
        .to_owned();
    if let Some(m) = &original {
        if m.id != id || m.author != author || m.license != license {
            return Err("please align manifest and theme author, ID and license".into());
        }
    }
    if files.contains_key("layout.json") && entry.contains_key("layout") {
        return Err("layout has two definitions".into());
    }
    if format == PORTABLE {
        if !strip_layout && (files.contains_key("layout.json") || entry.contains_key("layout")) {
            return Err("portable export would drop layout, confirm with --strip-layout".into());
        }
        entry.remove("layout");
        files.remove("layout.json");
        if entry
            .get("license")
            .is_some_and(|v| v.as_str() != Some(&license))
        {
            return Err("conflicting license fields".into());
        }
        entry.remove("license");
        entry.insert("format".into(), "deziro-native-theme".into());
    } else {
        if strip_layout {
            return Err("--strip-layout only applies to a portable package".into());
        }
        entry.insert("format".into(), "dezirclip-theme".into());
    }
    let mut requires = original
        .as_ref()
        .map(|m| m.requires.clone())
        .unwrap_or_default();
    if let Some(list) = entry
        .get("native")
        .and_then(|v| v.get("requires"))
        .and_then(Value::as_array)
    {
        for item in list {
            let name = item
                .as_str()
                .ok_or("native.requires must be a list of capabilities")?;
            if !requires.iter().any(|v| v == name) {
                requires.push(name.to_owned())
            }
        }
    }
    files.insert(
        "theme.json".into(),
        serde_json::to_vec(&entry).map_err(describe)?,
    );
    let mut resources = vec![];
    for (path, bytes) in &files {
        if document(path) {
            continue;
        }
        let mime = asset_type(path)
            .ok_or_else(|| format!("unsafe or unsupported resource {path:?}"))?
            .to_owned();
        let id = if let Some(m) = &original {
            m.resources
                .iter()
                .find(|a| a.path == *path)
                .ok_or_else(|| format!("undeclared resource {path:?}"))?
                .id
                .clone()
        } else {
            path.rsplit('/')
                .next()
                .and_then(|s| s.split('.').next())
                .unwrap_or_default()
                .to_owned()
        };
        resources.push(Resource {
            id,
            path: path.clone(),
            mime,
            size: bytes.len() as u32,
            sha256: digest(bytes),
        });
    }
    if original
        .as_ref()
        .is_some_and(|m| m.resources.len() != resources.len())
    {
        return Err("missing declared resource".into());
    }
    let m = Manifest {
        format: format.to_owned(),
        version: 1,
        id,
        author,
        license,
        requires,
        entry: "theme.json".into(),
        components: files
            .contains_key("components.json")
            .then(|| "components.json".into()),
        skin: (format == APPLICATION).then(|| "native".into()),
        layout: files
            .contains_key("layout.json")
            .then(|| "layout.json".into()),
        resources,
    };
    files.insert(
        "manifest.json".into(),
        serde_json::to_vec(&m).map_err(describe)?,
    );
    let bytes = write_members(&files)?;
    open(&bytes)?;
    Ok(bytes)
}

fn write_members(files: &Files) -> Result<Vec<u8>, String> {
    let mut out = ZipWriter::new(Cursor::new(Vec::new()));
    let options = SimpleFileOptions::default()
        .compression_method(CompressionMethod::Deflated)
        .unix_permissions(0o600);
    for (path, data) in files {
        out.start_file(path, options).map_err(describe)?;
        out.write_all(data).map_err(describe)?;
    }
    let data = out.finish().map_err(describe)?.into_inner();
    if data.len() > MAX_ARCHIVE {
        return Err("compressed theme exceeds 8 MiB".into());
    }
    Ok(data)
}

/// Self-contained author project also shipped by the standalone CLI.
pub fn iris_project() -> BTreeMap<String, Vec<u8>> {
    Files::from([
        (
            "theme.json".into(),
            include_bytes!("../../../../design/iris/theme.json").to_vec(),
        ),
        (
            "layout.json".into(),
            include_bytes!("../../../../design/iris/layout.json").to_vec(),
        ),
        (
            "assets/iris.svg".into(),
            include_bytes!("../../../../design/iris/assets/iris.svg").to_vec(),
        ),
        (
            "assets/grain.png".into(),
            include_bytes!("../../../../design/iris/assets/grain.png").to_vec(),
        ),
    ])
}

#[cfg(test)]
mod tests {
    use super::iris_project as iris;
    use super::*;
    use serde_json::json;

    #[test]
    fn all_standalone_templates_validate_in_both_modes() {
        for id in super::super::BUILTIN_THEMES.iter().copied().chain(["iris"]) {
            let raw = if id == "iris" {
                &include_bytes!("../../../../design/themes/iris.theme.json")[..]
            } else {
                super::super::native_builtin_bytes(id).unwrap()
            };
            let doc = ThemePackage::single(raw).unwrap_or_else(|e| panic!("{id}: {e}"));
            assert_eq!(doc.id, id);
            let bytes = doc.export_bytes().unwrap();
            assert_eq!(ThemePackage::parse(&bytes).unwrap(), doc);
            let zip = pack(Files::from([("theme.json".into(), bytes)]), PORTABLE, false).unwrap();
            let mut decoded = open(&zip).unwrap().theme;
            decoded.bundle = None;
            assert_eq!(decoded, doc);
        }
    }
    #[test]
    fn portable_and_desktop_share_resources_and_composition() {
        let error = pack(iris(), PORTABLE, false).unwrap_err();
        assert!(error.contains("--strip-layout"));
        let portable = pack(iris(), PORTABLE, true).unwrap();
        let desktop = pack(iris(), APPLICATION, false).unwrap();
        let a = open(&portable).unwrap();
        let b = open(&desktop).unwrap();
        assert!(a.theme.layout.is_none());
        assert!(b.theme.layout.is_some());
        assert_eq!(a.theme.native, b.theme.native);
        assert_eq!(a.theme.recipe, b.theme.recipe);
        assert_eq!(a.assets, b.assets);
        assert_eq!(a.assets.len(), 2);
        assert_eq!(a.theme.bundle.as_ref().unwrap().sha256, digest(&portable));
        assert_eq!(
            a.theme.bundle.as_ref().unwrap().resources,
            b.theme.bundle.as_ref().unwrap().resources
        );
        assert!(b.theme.export_bytes().is_err());
        assert_eq!(ThemePackage::parse(&desktop).unwrap(), b.theme);
        assert!(ThemePackage::single(&serde_json::to_vec(&b.theme).unwrap()).is_err());
        let mut split = iris();
        let mut theme: Value = serde_json::from_slice(&split["theme.json"]).unwrap();
        let layers = theme["native"]
            .as_object_mut()
            .unwrap()
            .remove("layers")
            .unwrap();
        split.insert(
            "components.json".into(),
            json!({"layers":layers}).to_string().into_bytes(),
        );
        split.insert("theme.json".into(), theme.to_string().into_bytes());
        let split = open(&pack(split, APPLICATION, false).unwrap()).unwrap();
        assert_eq!(split.theme.native, b.theme.native);
    }
    #[test]
    fn reject_untrusted_attachments_and_bad_manifests() {
        for bad in [
            "../assets/img.svg",
            "assets/A.svg",
            "assets/nul.svg",
            "/tmp/iris.svg",
            "assets/b/../a.png",
            "assets\\iris.svg",
            "assets/nested.zip",
            "assets/x.png/evil.svg",
            "assets/a:b.webp",
        ] {
            let mut data = iris();
            data.insert(bad.into(), vec![0x20; 3]);
            assert!(open(&write_members(&data).unwrap()).is_err(), "{bad}");
        }
        let actual = pack(iris(), APPLICATION, false).unwrap();
        let original = read_members(&actual).unwrap();
        for (field, value) in [
            ("requires", json!(["script"])),
            ("format", json!("tar")),
            ("entry", json!("evil.json")),
            ("author", json!("wrong")),
        ] {
            let mut files = original.clone();
            let mut manifest: Value = serde_json::from_slice(&files["manifest.json"]).unwrap();
            manifest[field] = value;
            files.insert("manifest.json".into(), manifest.to_string().into_bytes());
            assert!(
                ThemePackage::parse(&write_members(&files).unwrap()).is_err(),
                "{field}"
            );
        }
        let mut files = original.clone();
        files.get_mut("assets/iris.svg").unwrap()[8] ^= 1;
        assert!(ThemePackage::parse(&write_members(&files).unwrap())
            .unwrap_err()
            .contains("SHA-256"));
        for bad in [
            b"<svg><script/></svg>".as_slice(),
            b"<svg onload='f()'/>",
            b"<?xml version='1.0'?>",
            b"PK\x03\x04",
        ] {
            let mut files = iris();
            files.insert("assets/iris.svg".into(), bad.to_vec());
            assert!(pack(files, APPLICATION, false).is_err());
        }
        let mut files = iris();
        files.remove("assets/iris.svg");
        assert!(pack(files, APPLICATION, false)
            .unwrap_err()
            .contains("iris"));
        let mut files = iris();
        files.insert("components.json".into(), br#"{"layers":[]}"#.to_vec());
        assert!(pack(files, APPLICATION, false)
            .unwrap_err()
            .contains("duplicate"));
        let mut files = iris();
        files.insert(
            "components.json".into(),
            br#"{"controls":{},"contr\u006fls":{}}"#.to_vec(),
        );
        assert!(pack(files, APPLICATION, false)
            .unwrap_err()
            .contains("duplicate field"));
    }
    #[test]
    fn layout_is_bounded_and_cannot_replace_product_actions() {
        let doc: Value = serde_json::from_slice(&iris()["layout.json"]).unwrap();
        for (path, value) in [
            ("/wide/tree/child/children/1/child/id", json!("navigation")),
            ("/wide/tree/child/width", json!(800)),
            ("/wide/card/1", json!("leading")),
            ("/wide/toolbar/groups/0/0", json!("run")),
            ("/wide/settings/order/4", json!("privacy")),
            ("/narrow/settings/mode", json!("columns")),
            ("/quickPaste/fullSectors", json!(13)),
            (
                "/window",
                json!({"kind":"path","commands":[["M",0,0],["Z"]]}),
            ),
        ] {
            let mut value_copy = doc.clone();
            *value_copy.pointer_mut(path).unwrap() = value;
            let mut files = iris();
            files.insert("layout.json".into(), value_copy.to_string().into_bytes());
            assert!(
                pack(files, APPLICATION, false)
                    .unwrap_err()
                    .contains("layout"),
                "{path}"
            );
        }
    }
}
