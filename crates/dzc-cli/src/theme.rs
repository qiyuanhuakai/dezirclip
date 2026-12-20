//! File-only operations. These commands never start a desktop session.
use std::io::Write;
use std::path::{Path, PathBuf};

use clap::{Args, Subcommand, ValueEnum};
use dzc_core::domain::theme::{MAX_THEME_BYTES, ThemePackage, native_builtin_bytes};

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
    /// Copy a bundled native theme to a new editable file.
    Init {
        #[arg(long, default_value = "cove")]
        template: String,
        #[arg(short, long)]
        output: PathBuf,
    },
    /// Validate a local CSS, portable or native package.
    Validate {
        path: PathBuf,
        #[arg(long)]
        json: bool,
    },
    /// Normalize a native package or write a portable compatibility copy.
    Compile {
        path: PathBuf,
        #[arg(long, value_enum, default_value = "v3")]
        target: Target,
        #[arg(short, long)]
        output: PathBuf,
        /// Give the output its own ID so both versions can be installed together.
        #[arg(long)]
        id: Option<String>,
    },
}

fn read(path: &Path) -> Result<(ThemePackage, usize), String> {
    let bytes = dzc_core::filesystem::read_bounded_regular(path, MAX_THEME_BYTES)
        .map_err(|error| error.to_string())?;
    Ok((ThemePackage::parse(&bytes)?, bytes.len()))
}

fn save(path: &Path, bytes: &[u8]) -> Result<(), String> {
    let mut file = std::fs::File::create_new(path)
        .map_err(|error| format!("cannot create {}: {error}", path.display()))?;
    file.write_all(bytes).map_err(|error| error.to_string())?;
    println!("{}", path.display());
    Ok(())
}

pub(super) fn run_theme(args: ThemeCliArgs) -> Result<(), String> {
    match args.command {
        ThemeCommand::Init { template, output } => {
            let bytes = native_builtin_bytes(&template)
                .ok_or_else(|| format!("unknown native theme template: {template}"))?;
            save(&output, bytes)
        }
        ThemeCommand::Validate { path, json } => {
            let (theme, bytes) = read(&path)?;
            if json {
                println!(
                    "{}",
                    serde_json::json!({
                        "valid": true, "id": theme.id, "name": theme.name,
                        "base": theme.base, "bytes": bytes, "version": theme.version,
                        "native": theme.native
                    })
                );
            } else {
                println!("Valid DezirClip v{} theme: {}", theme.version, theme.id);
            }
            Ok(())
        }
        ThemeCommand::Compile {
            path,
            target,
            output,
            id,
        } => {
            let (mut theme, _) = read(&path)?;
            if theme.version == 1 {
                return Err("CSS cannot be converted losslessly. Keep the original and start with 'dzc theme init'.".into());
            }
            match (theme.version, target) {
                (3, Target::V2) => {
                    theme.version = 2;
                    theme.native = None;
                    eprintln!(
                        "V2 keeps the portable recipe and shell. Native control variants, layers, density and timing are omitted."
                    );
                }
                (2, Target::V3) => {
                    return Err(
                        "Choose native.material and set version to 3 first. See 'dzc theme init'."
                            .into(),
                    );
                }
                _ => {}
            }
            if let Some(id) = id {
                theme.id = id;
            }
            theme.validate()?;
            save(&output, &theme.export_bytes()?)
        }
    }
}
