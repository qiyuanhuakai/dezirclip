//! Only the normal installed profile can be ambiguous. An explicit override,
//! portable directory or previous data-move decision always wins.
use crate::data;
use dzc_core::{
    api::{self, HistoryService, ProfileSummary},
    filesystem,
};
use std::{
    env,
    path::{Path, PathBuf},
};

#[derive(serde::Serialize)]
pub struct ProfileCandidate {
    pub directory: PathBuf,
    pub summary: Option<ProfileSummary>,
}

fn describe(path: PathBuf) -> ProfileCandidate {
    let summary = api::inspect_profile(&path.join("clipboard.db")).ok();
    ProfileCandidate {
        directory: path,
        summary,
    }
}

fn candidates_at(current: &Path, legacy: &Path) -> Result<Vec<ProfileCandidate>, String> {
    if current.join("datapath.txt").is_file() || !current.join("clipboard.db").is_file() {
        return Ok(Vec::new());
    }
    let old = api::resolve_desktop_data_dir(legacy, None);
    if !old.join("clipboard.db").is_file() {
        return Ok(Vec::new());
    }
    let a = current.canonicalize().map_err(|e| e.to_string())?;
    let b = old.canonicalize().map_err(|e| e.to_string())?;
    if a == b {
        return Ok(Vec::new());
    }
    Ok(vec![describe(a), describe(b)])
}

pub fn candidates() -> Result<Vec<ProfileCandidate>, String> {
    if env::var_os("DEZIRCLIP_DB_PATH").is_some()
        || env::var_os("TIEZ_DB_PATH").is_some()
        || api::portable_desktop_data_dir(env::current_exe().ok().as_deref().and_then(Path::parent))
            .is_some()
    {
        return Ok(Vec::new());
    }
    let current = data::installed_config_directory()?;
    candidates_at(&current, &current.with_file_name("com.tiez.clipboard"))
}

// A standalone CLI command normally needs no event loop, but the OS
// endpoint constructor registers its listener with a Tokio I/O driver.
fn io_driver() -> Result<Option<tokio::runtime::Runtime>, String> {
    if tokio::runtime::Handle::try_current().is_ok() {
        return Ok(None);
    }
    tokio::runtime::Builder::new_current_thread()
        .enable_io()
        .build()
        .map(Some)
        .map_err(|e| e.to_string())
}

/// Called only when the user explicitly picks one of the current choices.
/// Reserve both endpoints to avoid starting two owners with the same hotkey.
/// The other directory is left intact and no uninstall is attempted.
pub fn choose(selected: &Path) -> Result<(), String> {
    let current = data::installed_config_directory()?;
    let options = candidates()?;
    let selected = selected.canonicalize().map_err(|e| e.to_string())?;
    let Some(candidate) = options
        .iter()
        .find(|x| x.directory == selected && x.summary.is_some())
    else {
        return Err(
            "The chosen profile is not available. Reopen DezirClip to check the locations.".into(),
        );
    };
    let driver = io_driver()?;
    let _enter = driver.as_ref().map(tokio::runtime::Runtime::enter);
    let _reservation = options
        .iter()
        .map(|x| data::reserve_profile(&x.directory))
        .collect::<std::io::Result<Vec<_>>>()
        .map_err(reservation_error)?;
    let db = candidate.directory.join("clipboard.db");
    let summary = api::inspect_profile(&db)?;
    if Some(&summary) != candidate.summary.as_ref() {
        return Err("Profile changed during selection".into());
    }
    drop(HistoryService::open(&db).map_err(|e| e.to_string())?);
    let path = selected
        .to_str()
        .ok_or("Profile directory needs a Unicode name")?;
    if path.trim() != path {
        return Err("Profile ends with whitespace".into());
    }
    filesystem::write_new(&current.join("datapath.txt"), path.as_bytes()).map_err(|e| e.to_string())
}

fn reservation_error(error: std::io::Error) -> &'static str {
    if cfg!(target_os = "linux") && error.kind() != std::io::ErrorKind::AddrInUse {
        "ProfileEndpointUnavailable: check the profile and runtime directory permissions"
    } else {
        "ProfileInUse: exit the previous desktop and Service before upgrading"
    }
}

/// Do large copies outside the normal Service handshake timeout. Other
/// versions see the same endpoint reservation until the database commits.
pub fn prepare_upgrade(database: &Path) -> Result<(), String> {
    if !api::profile_needs_upgrade(database)? {
        return Ok(());
    }
    if !candidates()?.is_empty() {
        return Err("ProfileChoiceRequired: use dzc profile list and dzc profile choose".into());
    }
    let directory = data::canonical_directory(database)?;
    let driver = io_driver()?;
    let _enter = driver.as_ref().map(tokio::runtime::Runtime::enter);
    let _reserved = data::reserve_profile(&directory).map_err(reservation_error)?;
    drop(HistoryService::open(database).map_err(|e| e.to_string())?);
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::fs;
    #[test]
    fn ordinary_cli_has_an_io_driver_for_the_upgrade_reservation() {
        let rt = io_driver().unwrap().unwrap();
        let _entered = rt.enter();
        let root = env::temp_dir().join(format!("dzc-upgrade-owner-{}", uuid::Uuid::new_v4()));
        fs::create_dir(&root).unwrap();
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            fs::set_permissions(&root, fs::Permissions::from_mode(0o700)).unwrap();
        }
        let path = root.canonicalize().unwrap();
        let owner = data::reserve_profile(&path).unwrap();
        assert!(data::reserve_profile(&path).is_err());
        drop(owner);
        fs::remove_dir_all(&root).unwrap();
    }

    #[test]
    fn two_databases_require_a_choice_until_explicit_redirect() {
        let root = env::temp_dir().join(format!("dzc-pick-{}", uuid::Uuid::new_v4()));
        let a = root.join("new");
        let b = root.join("old");
        let init = |p: &Path| drop(HistoryService::open(&p.join("clipboard.db")).unwrap());
        init(&a);
        assert!(candidates_at(&a, &b).unwrap().is_empty());
        init(&b);
        let options = candidates_at(&a, &b).unwrap();
        assert_eq!(options.len(), 2);
        assert!(options
            .iter()
            .all(|o| o.summary.as_ref().unwrap().records == 0));
        fs::write(a.join("datapath.txt"), b.to_str().unwrap()).unwrap();
        assert!(candidates_at(&a, &b).unwrap().is_empty());
        assert!(a.join("clipboard.db").is_file() && b.join("clipboard.db").is_file());
        fs::remove_dir_all(&root).unwrap();
    }
}
