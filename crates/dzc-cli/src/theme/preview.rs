use dzc_core::protocol::build_info::{BuildInfo, Component};
use std::{path::PathBuf, process::Command};

#[derive(clap::Args)]
pub(super) struct Options {
    /// Local theme file or archive. Use the dzc included in the matching desktop build.
    path: PathBuf,
    /// Export PNGs to a new folder instead of opening a window.
    #[arg(short, long)]
    output: Option<PathBuf>,
    /// Defaults to history interactively and all scenes for export.
    #[arg(long,value_parser=["all","history","search","tags","settings","menu","dialog","quick","ring","single-ring","preview"])]
    scene: Option<String>,
    /// Defaults to light interactively and both for export.
    #[arg(long,value_parser=["both","light","dark"])]
    mode: Option<String>,
    /// Logical preview width in DIP, from 320 to 1600.
    #[arg(long,default_value_t=640,value_parser=clap::value_parser!(u32).range(320..=1600))]
    width: u32,
    /// Logical preview height in DIP, from 320 to 1200.
    #[arg(long,default_value_t=680,value_parser=clap::value_parser!(u32).range(320..=1200))]
    height: u32,
    /// Display scale from 0.75 to 2.
    #[arg(long, default_value_t = 1.)]
    scale: f32,
    /// Language of the sample data and controls, independent of the active profile.
    #[arg(long,default_value="en",value_parser=["en","zh","tw"])]
    language: String,
    /// Simulate a collapsed-side orientation for ring samples.
    #[arg(long,default_value="none",value_parser=["none","top","left","right"])]
    dock: String,
    /// Freeze the animation clock, in milliseconds from the start.
    #[arg(long,value_parser=clap::value_parser!(u32).range(0..=60000))]
    time_ms: Option<u32>,
    /// Show compact history rows.
    #[arg(long)]
    compact: bool,
    /// Show the theme fallback when blur is unavailable.
    #[arg(long)]
    no_blur: bool,
    /// Show the reduced motion state.
    #[arg(long)]
    reduce_motion: bool,
    /// Reload when the file changes. Invalid edits leave the last good frame on screen.
    #[arg(long, conflicts_with = "output")]
    watch: bool,
}

fn binary() -> Result<PathBuf, String> {
    let exe = std::env::current_exe().map_err(|e| e.to_string())?;
    let parent = exe.parent().ok_or("cannot locate the CLI directory")?;
    let sibling = parent.join(format!("dzc-desktop{}", std::env::consts::EXE_SUFFIX));
    #[cfg(target_os = "macos")]
    let sibling = if parent.ends_with("Contents/Helpers") {
        parent
            .parent()
            .ok_or("invalid application bundle")?
            .join("MacOS/DezirClip")
    } else {
        sibling
    };
    if !sibling.is_file() {
        return Err("Install the matching DezirClip Native desktop and use its bundled dzc for preview. Local validation works with the standalone CLI.".into());
    }
    let identity = Command::new(&sibling)
        .arg("--build-info")
        .output()
        .map_err(|e| e.to_string())?;
    let cli = BuildInfo::current(Component::Cli, dzc_core::api::DATABASE_SCHEMA_VERSION);
    let info: serde_json::Value = serde_json::from_slice(&identity.stdout)
        .map_err(|_| "Native preview identity unavailable")?;
    if !identity.status.success()
        || info["component"] != "mygo-desktop"
        || info["component_version"] != cli.component_version
        || cli
            .build_id
            .as_ref()
            .is_some_and(|v| info["build_id"] != v.as_str())
    {
        return Err("Preview requires dzc and the Native desktop from the same build.".into());
    }
    Ok(sibling)
}

pub(super) fn run(args: Options) -> Result<(), String> {
    if !(0.75..=2.).contains(&args.scale) {
        return Err("Use a scale from 0.75 to 2.".into());
    }
    let exporting = args.output.is_some();
    let scene = args
        .scene
        .as_deref()
        .unwrap_or(if exporting { "all" } else { "history" });
    let mode = args
        .mode
        .as_deref()
        .unwrap_or(if exporting { "both" } else { "light" });
    if !exporting && (mode == "both" || scene == "all") {
        return Err("Use --output to render more than one scene.".into());
    }
    super::read(&args.path)?;
    let mut cmd = Command::new(binary()?);
    cmd.arg("--theme-preview")
        .arg("--source")
        .arg(std::path::absolute(&args.path).map_err(|e| e.to_string())?)
        .args(["--scene", scene, "--mode", mode])
        .args(["--dock", &args.dock])
        .args(["--language", &args.language])
        .arg("--width")
        .arg(args.width.to_string())
        .arg("--height")
        .arg(args.height.to_string())
        .arg("--scale")
        .arg(args.scale.to_string());
    if let Some(time) = args.time_ms {
        cmd.arg("--time-ms").arg(time.to_string());
    }
    if let Some(folder) = args.output {
        cmd.arg("--output")
            .arg(std::path::absolute(folder).map_err(|e| e.to_string())?);
    }
    for (flag, enabled) in [
        ("--compact", args.compact),
        ("--no-blur", args.no_blur),
        ("--reduce-motion", args.reduce_motion),
        ("--watch", args.watch),
    ] {
        if enabled {
            cmd.arg(flag);
        }
    }
    let scratch = tempfile::Builder::new()
        .prefix("dzc-theme-preview-")
        .tempdir()
        .map_err(|e| e.to_string())?;
    cmd.current_dir(scratch.path())
        .env_remove("DEZIRCLIP_DB_PATH")
        .env_remove("TIEZ_DB_PATH");
    let status = cmd.status().map_err(|e| e.to_string())?;
    if !status.success() {
        return Err(format!("Native theme preview failed ({status})."));
    }
    Ok(())
}
