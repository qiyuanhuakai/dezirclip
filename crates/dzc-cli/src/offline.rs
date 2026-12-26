//! Local authoring and disaster recovery for the signed macOS application.
//! There is no general Service endpoint or history command in this binary.
use clap::{Parser, Subcommand};
use dzc_core::protocol::build_info::{BuildInfo, Component};
use std::{path::PathBuf, process::ExitCode};

mod profile;
mod theme;

#[derive(Parser)]
#[command(
    name = "dzc",
    version,
    about = "DezirClip theme tools and profile recovery"
)]
struct Options {
    #[command(subcommand)]
    command: Command,
}

#[derive(Subcommand)]
enum Command {
    /// Create, check, migrate, package and preview local themes.
    Theme(theme::ThemeCliArgs),
    /// Inspect or restore recovery snapshots into a new directory.
    Profile(profile::ProfileArgs),
    /// Show this binary's build identity.
    BuildInfo {
        #[arg(long)]
        json: bool,
    },
}

fn database_path() -> Result<PathBuf, String> {
    Ok(dirs::data_dir()
        .ok_or("Cannot resolve the application support directory")?
        .join("DezirClip/profile/history.sqlite3"))
}

fn run(command: Command) -> Result<(), String> {
    match command {
        Command::Profile(args) => profile::run(args),
        Command::Theme(args) => theme::run_theme(args),
        Command::BuildInfo { json } => {
            let info = BuildInfo::current(Component::Cli, dzc_core::api::DATABASE_SCHEMA_VERSION);
            if json {
                println!(
                    "{}",
                    serde_json::to_string(&info).map_err(|err| err.to_string())?
                );
            } else {
                println!("dzc {} · {}", info.component_version, info.target);
            }
            Ok(())
        }
    }
}

fn main() -> ExitCode {
    match run(Options::parse().command) {
        Ok(()) => ExitCode::SUCCESS,
        Err(err) => {
            eprintln!("dzc: {err}");
            ExitCode::FAILURE
        }
    }
}
