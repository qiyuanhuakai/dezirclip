use super::{archive, save, Path, PathBuf, ThemePackage, MAX_THEME_BYTES};
use dzc_core::{
    domain::theme::{migration, native_builtin_bytes},
    filesystem,
};
use std::{collections::BTreeMap, fs};

type Files = BTreeMap<String, Vec<u8>>;

pub fn init(template: &str, output: &Path, directory: bool) -> Result<(), String> {
    let bytes = match template {
        "minimal" => migration::MINIMAL,
        "iris" => include_bytes!("../../../../design/themes/iris.theme.json"),
        _ => native_builtin_bytes(template)
            .ok_or_else(|| format!("unknown native theme template: {template}"))?,
    };
    super::announce_reader(&ThemePackage::single(bytes)?);
    if !directory {
        return save(output, bytes);
    }
    let files = if template == "iris" {
        archive::iris_project()
    } else {
        Files::from([("theme.json".into(), bytes.to_vec())])
    };
    // Never write into or remove a pre-existing directory. All paths here
    // are embedded in the program, not supplied by an external archive.
    fs::create_dir(output).map_err(|e| format!("create a new project directory: {e}"))?;
    let mut created = Vec::new();
    let mut artwork = false;
    let result = (|| -> std::io::Result<()> {
        for (name, data) in files {
            if name.starts_with("assets/") && !artwork {
                fs::create_dir(output.join("assets"))?;
                artwork = true
            }
            let dst = output.join(name);
            filesystem::write_new(&dst, &data)?;
            created.push(dst);
        }
        Ok(())
    })();
    if let Err(e) = result {
        for path in created {
            let _ = fs::remove_file(path);
        }
        if artwork {
            let _ = fs::remove_dir(output.join("assets"));
        }
        let _ = fs::remove_dir(output);
        return Err(e.to_string());
    }
    println!("{}", output.display());
    Ok(())
}

pub fn migrate(
    theme: ThemePackage,
    material: Option<String>,
    id: Option<String>,
    output: Option<PathBuf>,
    machine: bool,
) -> Result<(), String> {
    if output.is_some() && (material.is_none() || id.is_none()) {
        return Err("Writing a migration requires an explicit --material and a new --id. Omit --output for a dry run.".into());
    }
    let material = material
        .map(|s| serde_json::from_value(s.into()).map_err(|e| e.to_string()))
        .transpose()?;
    let (converted, report) = migration::plan(theme, id.as_deref(), material)?;
    if machine {
        println!(
            "{}",
            serde_json::to_string(&report).map_err(|e| e.to_string())?
        )
    } else {
        println!(
            "V{} → V3 · {} · material: {}",
            report.version,
            converted.id,
            serde_json::json!(report.material)
        );
        for line in &report.mapped {
            println!("  + {line}")
        }
        for line in &report.losses {
            println!("  - {line}")
        }
        if output.is_none() {
            println!("Dry run. Review both modes and set --id, --material and --output to create a separate copy.")
        }
    }
    if let Some(out) = output {
        filesystem::write_new(&out, &converted.export_bytes()?).map_err(|e| e.to_string())?;
        if !machine {
            println!("{}", out.display())
        }
    }
    Ok(())
}

fn is_link(meta: &fs::Metadata) -> bool {
    #[cfg(windows)]
    {
        use std::os::windows::fs::MetadataExt;
        if meta.file_attributes() & 0x400 != 0 {
            return true;
        }
    }
    meta.file_type().is_symlink()
}

#[derive(Default)]
struct Project {
    files: Files,
    size: usize,
    descriptions: usize,
    directories: usize,
}
impl Project {
    fn collect(&mut self, directory: &Path, prefix: &str) -> Result<(), String> {
        let meta = fs::symlink_metadata(directory).map_err(|e| e.to_string())?;
        if !meta.is_dir()
            || is_link(&meta)
            || prefix.len() > 192
            || self.directories >= archive::MAX_ENTRIES
        {
            return Err("expected a bounded project directory without links".into());
        }
        self.directories += 1;
        for child in fs::read_dir(directory).map_err(|e| e.to_string())? {
            let child = child.map_err(|e| e.to_string())?;
            let path = child.path();
            let name = child
                .file_name()
                .into_string()
                .map_err(|_| "non-UTF8 filename")?;
            let dest = format!("{prefix}{name}");
            let meta = fs::symlink_metadata(&path).map_err(|e| e.to_string())?;
            if is_link(&meta) {
                return Err(format!("links are not allowed in a project: {dest:?}"));
            }
            if meta.is_dir()
                && (dest == "assets"
                    || dest.starts_with("assets/")
                        && archive::asset_type(&format!("{dest}/sample.png")).is_some())
            {
                self.collect(&path, &format!("{dest}/"))?;
                continue;
            }
            let document = matches!(
                dest.as_str(),
                "manifest.json" | "theme.json" | "layout.json" | "components.json"
            );
            if !meta.is_file() || (!document && archive::asset_type(&dest).is_none()) {
                return Err(format!("unexpected project entry {dest:?}. Keep only theme files and export outside the project."));
            }
            if self.files.len() >= archive::MAX_ENTRIES {
                return Err("too many project files".into());
            }
            let mut limit = archive::MAX_EXPANDED - self.size;
            if document {
                limit = limit.min(MAX_THEME_BYTES - self.descriptions)
            }
            let bytes = filesystem::read_bounded_nofollow(&path, limit)
                .map_err(|e| format!("{dest}: {e}"))?;
            self.size += bytes.len();
            if document {
                self.descriptions += bytes.len()
            }
            if self.files.insert(dest, bytes).is_some() {
                return Err("duplicate project entry".into());
            }
        }
        Ok(())
    }
}

pub fn pack(source: &Path, output: &Path, strip_layout: bool) -> Result<(), String> {
    let format = output
        .extension()
        .and_then(|v| v.to_str())
        .ok_or("choose .dzctheme or .dezirotheme")?;
    let mut project = Project::default();
    project.collect(source, "")?;
    let bytes = archive::pack(project.files, format, strip_layout)?;
    if strip_layout {
        eprintln!("The portable package excludes the DezirClip application layout. Source files are unchanged.")
    }
    eprintln!("Reading this archive in DezirClip requires 0.4.0-rc.1 or later.");
    save(output, &bytes)
}
