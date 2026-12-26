//! Recovery and discovery do not open the active history for writing.
use clap::{Args, Subcommand};
use dzc_core::api;
use std::path::PathBuf;

#[derive(Args)]
pub(super) struct ProfileArgs {
    #[command(subcommand)]
    command: Command,
    /// Machine readable report with counts only, no record contents.
    #[arg(long, global = true)]
    json: bool,
}
#[derive(Subcommand)]
enum Command {
    /// List active and ambiguous installed locations and retained snapshots.
    List {
        /// Inspect this profile directory instead of the active location.
        #[arg(long)]
        directory: Option<PathBuf>,
    },
    /// Choose a listed installed directory when both editions have data.
    #[cfg(not(target_os = "macos"))]
    Choose {
        /// Installed data folder from profile list. Close other clients before choosing.
        directory: PathBuf,
    },
    /// Check all files of an upgrade snapshot without replacing anything.
    Verify {
        /// Snapshot directory containing recovery.json.
        snapshot: PathBuf,
    },
    /// Restore a checked recovery copy into a new, unused directory.
    Recover {
        /// Snapshot directory containing recovery.json.
        snapshot: PathBuf,
        /// New, unused profile directory. This command leaves the active directory unchanged.
        #[arg(long)]
        output: PathBuf,
    },
}

pub(super) fn run(args: ProfileArgs) -> Result<(), String> {
    let report = match args.command {
        Command::List { directory } => {
            let db = if let Some(dir) = directory {
                if dir.join("history.sqlite3").is_file() {
                    dir.join("history.sqlite3")
                } else {
                    dir.join("clipboard.db")
                }
            } else {
                super::database_path()?
            };
            let root = db.parent().ok_or("no profile directory")?;
            let copies = if root.is_dir() {
                api::recovery_copies(root)?
            } else {
                vec![]
            };
            #[cfg(not(target_os = "macos"))]
            let choices = dzc_host::profile_choice::candidates()?;
            #[cfg(target_os = "macos")]
            let choices = Vec::<String>::new();
            serde_json::json!({"database":db,"summary":api::inspect_profile(&db).ok(),"choices":choices,"recovery":copies})
        }
        #[cfg(not(target_os = "macos"))]
        Command::Choose { directory } => {
            dzc_host::profile_choice::choose(&directory)?;
            serde_json::json!({"selected":directory})
        }
        Command::Verify { snapshot } => {
            serde_json::json!({"verified":true,"summary":api::verify_recovery(&snapshot)?})
        }
        Command::Recover { snapshot, output } => {
            serde_json::json!({"restored":output,"summary":api::recover_profile_copy(&snapshot,&output)?,"active_directory_changed":false})
        }
    };
    println!(
        "{}",
        if args.json {
            report.to_string()
        } else {
            serde_json::to_string_pretty(&report).map_err(|e| e.to_string())?
        }
    );
    Ok(())
}
