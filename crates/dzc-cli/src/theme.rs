//! The authoring commands operate on local files only. Import and export
//! require an explicit, already running Host. Only preview starts MyGo.
use clap::{Args, Subcommand, ValueEnum};
use dzc_core::domain::theme::{archive, native, ThemePackage, MAX_THEME_BYTES};
use serde_json::{json, Value};
use std::path::{Path, PathBuf};

#[cfg(not(target_os = "macos"))]
mod installed;
mod preview;
mod project;

#[derive(Args)]
pub(super) struct ThemeCliArgs {
    #[command(subcommand)]
    command: ThemeCommand,
}

#[derive(Clone, Copy, ValueEnum)]
enum Target {
    V2,
    V3,
}

#[derive(Subcommand)]
enum ThemeCommand {
    /// Start from one of the eight native skins, iris or minimal.
    Init {
        /// Choose minimal, iris, retro, mica, acrylic, liquid-glass, macos, scifi, cove or folio.
        #[arg(long, default_value = "cove")]
        template: String,
        /// New theme JSON file or, with --directory, a new project folder.
        #[arg(short, long)]
        output: PathBuf,
        /// Generate a new project folder. Iris includes local artwork and a responsive layout.
        #[arg(long)]
        directory: bool,
    },
    /// Inspect a theme, .dzctheme or .dezirotheme offline.
    Validate {
        path: PathBuf,
        #[arg(long)]
        json: bool,
        /// Internal renderer transport. All assets stay bound to a verified package digest.
        #[arg(long, hide = true, conflicts_with = "json")]
        render: bool,
    },
    /// Write a new normalized file or a V2 compatibility copy. Preserves the original.
    Compile {
        /// V2 or V3 input without external assets. For V1 use migrate.
        path: PathBuf,
        /// V2 keeps the portable recipe and drops Native layers, material and layout.
        #[arg(long, value_enum, default_value = "v3")]
        target: Target,
        /// New theme JSON file.
        #[arg(short, long)]
        output: PathBuf,
        /// Use a separate ID to install both versions.
        #[arg(long)]
        id: Option<String>,
    },
    /// Report V1/V2 changes first. Writing needs --output, --material and a new --id.
    Migrate {
        /// Original V1 or V2 theme. Omit the output to inspect changes first.
        path: PathBuf,
        /// Window material to use in the new V3 theme.
        #[arg(long,value_parser=["opaque","blur","mica","acrylic","liquid-glass"])]
        material: Option<String>,
        /// New theme ID distinct from the original. Use lowercase letters, digits or hyphens.
        #[arg(long)]
        id: Option<String>,
        /// New V3 file. Keep the source for rollback.
        #[arg(short, long)]
        output: Option<PathBuf>,
        #[arg(long)]
        json: bool,
    },
    /// Produce a validated .dzctheme or .dezirotheme from a local author directory.
    Pack {
        /// Source folder containing theme.json and optional local artwork and layout.
        directory: PathBuf,
        /// New .dzctheme (app) or .dezirotheme (portable) file, outside the project folder.
        #[arg(short, long)]
        output: PathBuf,
        /// Acknowledge losing app layout when producing a portable archive.
        #[arg(long)]
        strip_layout: bool,
    },
    /// Open a synthetic Native preview or export fixed-time PNGs. No history is read.
    Preview(preview::Options),
    /// Restore the standard desktop layout without touching colors, history or user preferences.
    #[cfg(not(target_os = "macos"))]
    ResetLayout,
    /// Install via the current Host, without selecting the theme.
    #[cfg(not(target_os = "macos"))]
    Import {
        /// File to add to the theme library of the running desktop.
        path: PathBuf,
    },
    /// Copy the original installed file or explicitly request a compatibility copy.
    #[cfg(not(target_os = "macos"))]
    Export {
        /// ID of the installed theme, without the custom: prefix.
        id: String,
        /// New destination file. Match the original format when exporting unchanged.
        #[arg(short, long)]
        output: PathBuf,
        /// Convert to a single-file copy. Omit to keep the complete original.
        #[arg(long, value_enum)]
        target: Option<Target>,
        /// Theme ID for the converted copy.
        #[arg(long, requires = "target")]
        new_id: Option<String>,
    },
}

fn read(path: &Path) -> Result<(ThemePackage, usize), String> {
    let bytes =
        dzc_core::filesystem::read_bounded_nofollow(path, archive::MAX_ARCHIVE).map_err(|e| {
            format!("theme source must be a regular JSON file or supported archive: {e}")
        })?;
    if bytes.len() > MAX_THEME_BYTES && !bytes.starts_with(b"PK") {
        return Err("theme.json exceeds the 256 KiB size limit".into());
    }
    let theme = ThemePackage::parse(&bytes)?;
    Ok((theme, bytes.len()))
}

fn save(path: &Path, bytes: &[u8]) -> Result<(), String> {
    dzc_core::filesystem::write_new(path, bytes)
        .map_err(|e| format!("cannot write a new file {}: {e}", path.display()))?;
    println!("{}", path.display());
    Ok(())
}

fn diagnose(error: &str) -> Value {
    let field = error
        .split_once(':')
        .map(|(at, _)| at.trim())
        .filter(|s| s.len() < 192 && !s.is_empty())
        .unwrap_or("theme.json");
    let (code, advice) = if error.contains("capability") {
        (
            "unsupported_capability",
            "Use the reported renderer capabilities or update both the CLI and the desktop.",
        )
    } else if error.contains("size limit") || error.contains("KiB") || error.contains("MiB") {
        (
            "limit_exceeded",
            "Reduce the descriptions or local art. Do not inline images in JSON.",
        )
    } else if error.contains("asset") || error.contains("resource") || error.contains("ZIP") {
        (
            "invalid_asset",
            "Check the source artwork, its manifest ID and digest, then pack the directory again.",
        )
    } else if error.contains("layout") {
        (
            "invalid_layout",
            "Start with the Iris layout and check required slots, breakpoints and sizes.",
        )
    } else {
        (
            "invalid_theme",
            "Check the field and its type against a fresh template from this version.",
        )
    };
    json!({"code":code,"field":field,"message":error,"suggestion":advice})
}

// 0.3.3 rejects unknown properties even inside an otherwise valid V3.
// Give a floor only for extensions that require the new release.
fn minimum_client(theme: &ThemePackage) -> Option<&'static str> {
    let extended = theme.layout.is_some()
        || theme.bundle.is_some()
        || theme.source.is_some()
        || theme.license.is_some()
        || !theme.notices.is_empty()
        || theme.native.as_ref().is_some_and(|n| {
            n.material == native::Material::Acrylic
                || n.controls.set.is_some()
                || !n.requires.is_empty()
                || !n.typography.is_empty()
                || n.easing.is_some()
                || n.layers.iter().any(|layer| {
                    let state = layer.state.as_deref().unwrap_or("default");
                    let old_state = match layer.target.as_str() {
                        "card" | "toolbar" => {
                            matches!(state, "default" | "hover" | "pressed" | "selected")
                        }
                        "tab" | "section" => matches!(state, "default" | "selected"),
                        "search" => state == "default",
                        _ => false,
                    };
                    !old_state
                        || !matches!(
                            layer.paint["type"].as_str(),
                            Some("corners" | "stroke" | "shadow" | "chamfer")
                        )
                        || ["opacity", "animation", "expression"]
                            .iter()
                            .any(|key| layer.paint.get(*key).is_some())
                })
        });
    extended.then_some("0.4.0-rc.1")
}

fn announce_reader(theme: &ThemePackage) {
    if let Some(version) = minimum_client(theme) {
        eprintln!("This format requires DezirClip {version} or later. Older readers reject its extensions.");
    }
}

// A V2 file for the old strict reader cannot carry V3 metadata keys.
// The compiled recipe already holds the matching license. Preserve all
// attribution in the supported description or decline a lossy export.
fn v2_attribution(theme: &mut ThemePackage) -> Result<(), String> {
    if theme.source.is_some() || !theme.notices.is_empty() {
        let text = theme
            .description
            .iter()
            .chain(theme.source.iter())
            .chain(&theme.notices)
            .map(String::as_str)
            .collect::<Vec<_>>()
            .join(" · ");
        if text.chars().count() > 240
            || text.chars().any(char::is_control)
            || text.trim().is_empty()
        {
            return Err("Cannot preserve all source and notice text in a V2 description (240 single-line characters). Export the original instead.".into());
        }
        theme.description = Some(text);
        theme.source = None;
        theme.notices.clear();
        eprintln!("The V2 copy preserves the source and notices in its description.");
    }
    theme.license = None;
    Ok(())
}

fn validate(path: &Path, machine: bool, render: bool) -> Result<(), String> {
    let (theme, bytes) = read(path).map_err(|e| {
        if machine {
            println!(
                "{}",
                json!({
                    "schemaVersion": 1,
                    "valid": false,
                    "diagnostics": [diagnose(&e)],
                    "capabilities": native::capabilities()
                })
            );
        }
        e
    })?;
    if render {
        println!("{}", json!(theme));
        return Ok(());
    }
    let mut notes = Vec::new();
    if theme.version == 1 {
        notes.push("V1 uses the legacy CSS adapter. Migrate a copy before editing.")
    }
    if let Some(skin) = &theme.native {
        if skin.material != native::Material::Opaque {
            notes.push("Backdrop depends on window support and transparency settings. Unsupported backdrops use the opaque fallback.")
        }
        if skin.transition_ms.unwrap_or_default() > 0 || !skin.layers.is_empty() {
            notes.push("Reduced motion uses the static state. Hidden previews stop sampling.")
        }
    }
    if theme.layout.is_some() {
        notes.push("The application layout is optional. The standard layout remains available on small windows.")
    }
    if machine {
        println!(
            "{}",
            json!({"schemaVersion":1,"valid":true,"id":theme.id,"name":theme.name,"base":theme.base,"bytes":bytes,
              "version":theme.version,"minimumClient":minimum_client(&theme),"native":theme.native,"capabilities":native::capabilities(),"layout":theme.layout,
              "bundle":theme.bundle,"diagnostics":[],"fallbacks":notes,"renderer":"runtime-dependent"})
        )
    } else {
        announce_reader(&theme);
        println!("Valid DezirClip v{} theme: {}", theme.version, theme.id);
        for note in notes {
            println!("{note}")
        }
    }
    Ok(())
}

fn compile(
    mut theme: ThemePackage,
    target: Target,
    id: Option<String>,
    output: &Path,
) -> Result<(), String> {
    if theme.version == 1 {
        return Err("Use 'dzc theme migrate' for CSS, keeping the original file.".into());
    }
    if let Some(bundle) = &theme.bundle {
        if !bundle.resources.is_empty() {
            return Err("External assets require an archive. Export the original or replace all asset references and pack the edited source.".into());
        }
    }
    theme.bundle = None;
    match (theme.version, target) {
        (3, Target::V2) => {
            if theme.layout.take().is_some() {
                eprintln!("The V2 copy omits the application layout.")
            }
            theme.version = 2;
            theme.native = None;
            eprintln!("V2 keeps the portable recipe and compatible shell. Native materials, typography, control variants, layers, density and motion are omitted.");
        }
        (2, Target::V3) => {
            return Err("Choose a material with 'dzc theme migrate --material ...'.".into())
        }
        _ => {}
    }
    if theme.version == 2 {
        v2_attribution(&mut theme)?;
    }
    if let Some(id) = id {
        theme.id = id
    }
    theme.validate()?;
    announce_reader(&theme);
    save(output, &theme.export_bytes()?)
}

pub(super) fn run_theme(args: ThemeCliArgs) -> Result<(), String> {
    match args.command {
        ThemeCommand::Init {
            template,
            output,
            directory,
        } => project::init(&template, &output, directory),
        ThemeCommand::Validate { path, json, render } => validate(&path, json, render),
        ThemeCommand::Compile {
            path,
            target,
            id,
            output,
        } => compile(read(&path)?.0, target, id, &output),
        ThemeCommand::Migrate {
            path,
            material,
            id,
            output,
            json,
        } => project::migrate(read(&path)?.0, material, id, output, json),
        ThemeCommand::Pack {
            directory,
            output,
            strip_layout,
        } => project::pack(&directory, &output, strip_layout),
        ThemeCommand::Preview(options) => preview::run(options),
        #[cfg(not(target_os = "macos"))]
        command => installed::run(command),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn compatible_copy_keeps_attribution_and_drops_unknown_keys() {
        let mut t =
            ThemePackage::single(include_bytes!("../../../design/themes/iris.theme.json")).unwrap();
        assert_eq!(minimum_client(&t), Some("0.4.0-rc.1"));
        let source = t.source.clone().unwrap();
        let notice = t.notices[0].clone();
        let license = t.recipe.as_ref().unwrap()["license"]
            .as_str()
            .unwrap()
            .to_owned();
        t.license = Some(license.clone());
        t.version = 2;
        t.native = None;
        t.layout = None;
        v2_attribution(&mut t).unwrap();
        t.validate().unwrap();
        assert_eq!(minimum_client(&t), None);
        let restored = ThemePackage::single(&t.export_bytes().unwrap()).unwrap();
        let description = restored.description.unwrap();
        assert!(description.contains(&source) && description.contains(&notice));
        assert_eq!(restored.recipe.unwrap()["license"], license);
        t.notices.push("a".repeat(241));
        assert!(v2_attribution(&mut t).is_err());
        assert_eq!(t.notices[0].len(), 241);
    }

    #[test]
    fn reader_notice_is_scoped_to_new_features() {
        let mut t = ThemePackage::single(dzc_core::domain::theme::migration::MINIMAL).unwrap();
        assert_eq!(minimum_client(&t), None);
        t.native.as_mut().unwrap().controls.set = Some("mist".into());
        assert!(minimum_client(&t).is_some());
    }
}
