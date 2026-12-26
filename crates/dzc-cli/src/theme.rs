//! The authoring commands operate on local files only. Import and export
//! require an explicit, already running Host. Only preview starts MyGo.
use clap::{Args, Subcommand, ValueEnum};
use dzc_core::domain::theme::{archive, native, ThemePackage, MAX_THEME_BYTES};
use serde_json::{json, Value};
use std::path::{Path, PathBuf};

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
        #[arg(long, default_value = "cove")]
        template: String,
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
        path: PathBuf,
        #[arg(long, value_enum, default_value = "v3")]
        target: Target,
        #[arg(short, long)]
        output: PathBuf,
        /// Use a separate ID to install both versions.
        #[arg(long)]
        id: Option<String>,
    },
    /// Report V1/V2 changes first. Writing needs --output, --material and a new --id.
    Migrate {
        path: PathBuf,
        #[arg(long,value_parser=["opaque","blur","mica","acrylic","liquid-glass"])]
        material: Option<String>,
        #[arg(long)]
        id: Option<String>,
        #[arg(short, long)]
        output: Option<PathBuf>,
        #[arg(long)]
        json: bool,
    },
    /// Produce a validated .dzctheme or .dezirotheme from a local author directory.
    Pack {
        directory: PathBuf,
        #[arg(short, long)]
        output: PathBuf,
        /// Acknowledge losing app layout when producing a portable archive.
        #[arg(long)]
        strip_layout: bool,
    },
    /// Open a synthetic Native preview or export fixed-time PNGs. No history is read.
    Preview(preview::Options),
    /// Restore the standard desktop layout without touching colors, history or user preferences.
    ResetLayout,
    /// Install via the current Host, without selecting the theme.
    Import { path: PathBuf },
    /// Copy the original installed file or explicitly request a compatibility copy.
    Export {
        id: String,
        #[arg(short, long)]
        output: PathBuf,
        #[arg(long, value_enum)]
        target: Option<Target>,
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

fn validate(path: &Path, machine: bool, render: bool) -> Result<(), String> {
    let (theme,bytes)=read(path).map_err(|e|{
        if machine {println!("{}",json!({"schemaVersion":1,"valid":false,"diagnostics":[diagnose(&e)],"capabilities":native::capabilities()}))}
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
              "version":theme.version,"native":theme.native,"capabilities":native::capabilities(),"layout":theme.layout,
              "bundle":theme.bundle,"diagnostics":[],"fallbacks":notes,"renderer":"runtime-dependent"})
        )
    } else {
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
    if let Some(id) = id {
        theme.id = id
    }
    theme.validate()?;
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
        command => installed::run(command),
    }
}
