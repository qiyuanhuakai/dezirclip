//! Explicit per-account setup for the optional GNOME clipboard bridge.
//! Only the embedded extension can be installed. Neither renderer supplies
//! executable paths, script text, extension IDs, or desktop setting names.
use super::{gnome, WaylandClipboardBackend, WaylandError};
use dbus::arg::PropMap;
use dbus::blocking::stdintf::org_freedesktop_dbus::Properties;
use serde::Serialize;
use serde_json::Value;
use sha2::{Digest, Sha256};
use std::{
    fs,
    io::{Read, Write},
    path::{Path, PathBuf},
    process::Command,
    time::Duration,
};

const UUID: &str = "dezirclip@qiyuanhuakai.github.io";
const API: &str = "org.gnome.Shell.Extensions";
const JS: &str = include_str!(
    "../../../../integrations/gnome-shell/dezirclip@qiyuanhuakai.github.io/extension.js"
);
const METADATA: &str = include_str!(
    "../../../../integrations/gnome-shell/dezirclip@qiyuanhuakai.github.io/metadata.json"
);
const PINS: &str = "dezirclip-clients";
const ENABLED: &str = "enabled-extensions";
const DISABLED: &str = "disabled-extensions";

#[derive(Clone, Copy, PartialEq, Eq, Debug)]
pub enum Action {
    Status,
    Enable,
    Disable,
}

#[derive(Clone, Copy, PartialEq, Eq, Debug, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum State {
    Unavailable,
    Install,
    Update,
    Disabled,
    Enabled,
    PendingLogin,
    GloballyDisabled,
    Unsupported,
    Conflict,
    Failed,
}

type Result<T> = std::result::Result<T, State>;

fn regular(path: &Path, max: u64) -> Result<fs::File> {
    use std::os::unix::fs::OpenOptionsExt;
    let file = fs::OpenOptions::new()
        .read(true)
        .custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK)
        .open(path)
        .map_err(|_| State::Conflict)?;
    let meta = file.metadata().map_err(|_| State::Conflict)?;
    if !meta.is_file() || meta.len() > max {
        return Err(State::Conflict);
    }
    Ok(file)
}

fn text(path: &Path) -> Result<String> {
    let mut s = String::new();
    regular(path, 256 * 1024)?
        .read_to_string(&mut s)
        .map_err(|_| State::Conflict)?;
    Ok(s.replace("\r\n", "\n"))
}

// Only these product paths have a matching receiver in the extension.
const LEGACY_DESKTOP: &str = "/usr/bin/dezirclip";
const SYSTEM_SERVICE: &str = "/usr/bin/dzc-service";
const MYGO_SERVICE: &str = "/usr/lib/DezirClip-MyGo/dzc-service";
const PIN_ID: &str = "dezirclip-build";
// The only script shipped before in-app management (LF-normalized).
const V1_SHA256: &str = "8def891bdf4d02d27c1a7e67256658d01d938874d74d0b64f4f29594e420d570";

// For AppImages authorize the running client or its bundled Service only.
fn client_pin(exe: &Path) -> Result<Option<(&'static str, String)>> {
    let (suffix, client) = if exe.ends_with("usr/lib/DezirClip-MyGo/dzc") {
        (MYGO_SERVICE, exe.with_file_name("dzc-service"))
    } else if exe.ends_with("usr/bin/dezirclip") {
        (LEGACY_DESKTOP, exe.to_owned())
    } else if exe.ends_with("usr/bin/dzc") {
        (SYSTEM_SERVICE, exe.with_file_name("dzc-service"))
    } else {
        return Err(State::Unavailable);
    };
    if client == Path::new(suffix) {
        return Ok(None);
    }
    let mut binary = regular(&client, 256 * 1024 * 1024)?;
    let mut hash = Sha256::new();
    std::io::copy(&mut binary, &mut hash).map_err(|_| State::Failed)?;
    Ok(Some((suffix, format!("{:x}", hash.finalize()))))
}

#[derive(PartialEq, Eq)]
struct Files {
    metadata: Value,
    script: String,
}

impl Files {
    fn read(directory: &Path) -> Result<Option<Self>> {
        match fs::symlink_metadata(directory) {
            Ok(info) if info.is_dir() => Ok(Some(Self {
                metadata: serde_json::from_str(&text(&directory.join("metadata.json"))?)
                    .map_err(|_| State::Conflict)?,
                script: text(&directory.join("extension.js"))?,
            })),
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => Ok(None),
            _ => Err(State::Conflict),
        }
    }

    fn copy_approved_clients(&mut self, installed: &Self) -> Result<()> {
        let mut previous = installed.metadata.clone();
        let previous_v1 = previous["version"] == 1;
        if previous_v1 {
            previous["version"] = self.metadata["version"].clone();
        }
        let fields = previous.as_object_mut().ok_or(State::Conflict)?;
        let pins = fields.remove(PINS);
        fields.remove(PIN_ID);
        if previous != self.metadata
            || (installed.script != self.script
                && !(previous_v1
                    && format!("{:x}", Sha256::digest(installed.script.as_bytes())) == V1_SHA256))
        {
            return Err(State::Conflict);
        }
        if let Some(pins) = pins {
            let valid = pins.as_object().is_some_and(|clients| {
                clients.iter().all(|(key, value)| {
                    matches!(key.as_str(), LEGACY_DESKTOP | SYSTEM_SERVICE | MYGO_SERVICE)
                        && value.as_str().is_some_and(|s| {
                            s.len() == 64 && s.bytes().all(|c| c.is_ascii_hexdigit())
                        })
                })
            });
            if !valid {
                return Err(State::Conflict);
            }
            self.metadata[PINS] = pins;
        }
        Ok(())
    }
}

struct Bundle {
    directory: PathBuf,
    previous: Option<Files>,
    files: Files,
}

impl Bundle {
    fn inspect(directory: PathBuf, exe: &Path, version: &str) -> Result<Self> {
        let mut files = Files {
            metadata: serde_json::from_str(METADATA).map_err(|_| State::Failed)?,
            script: JS.replace("\r\n", "\n"),
        };
        let major = version.split('.').next().unwrap_or_default();
        if files.metadata["uuid"] != UUID
            || !files.metadata["shell-version"]
                .as_array()
                .is_some_and(|versions| versions.iter().any(|v| v == major))
        {
            return Err(State::Unsupported);
        }
        let previous = Files::read(&directory)?;
        if let Some(installed) = &previous {
            files.copy_approved_clients(installed)?;
        }
        if let Some((key, digest)) = client_pin(exe)? {
            files.metadata[PINS][key] = Value::String(digest);
        }
        // Shell's GetExtensionInfo only reports scalar fields. This lets a
        // reopened panel tell a queued AppImage update from a live one.
        if let Some(pins) = files.metadata.get(PINS) {
            let id = Sha256::digest(pins.to_string().as_bytes());
            files.metadata[PIN_ID] = Value::String(format!("{id:x}"));
        }
        Ok(Self {
            directory,
            previous,
            files,
        })
    }

    fn change(&self) -> Option<State> {
        match &self.previous {
            None => Some(State::Install),
            Some(old) if *old != self.files => Some(State::Update),
            _ => None,
        }
    }

    fn loaded(&self, info: &PropMap) -> bool {
        info.get("version").and_then(|v| v.0.as_f64()) == self.files.metadata["version"].as_f64()
            && info.get(PIN_ID).and_then(|v| v.0.as_str()) == self.files.metadata[PIN_ID].as_str()
    }

    fn install(&self) -> Result<()> {
        if Files::read(&self.directory)? != self.previous {
            return Err(State::Conflict);
        }
        let json = serde_json::to_vec_pretty(&self.files.metadata).map_err(|_| State::Failed)?;
        if let Some(old) = &self.previous {
            // Replace only recognized files. Write the script first, so an
            // interrupted upgrade with the v1 manifest can be resumed.
            let replace = |name: &str, data: &[u8]| -> Result<()> {
                let mut file =
                    tempfile::NamedTempFile::new_in(&self.directory).map_err(|_| State::Failed)?;
                file.write_all(data).map_err(|_| State::Failed)?;
                file.persist(self.directory.join(name))
                    .map_err(|_| State::Failed)?;
                Ok(())
            };
            if old.script != self.files.script {
                replace("extension.js", self.files.script.as_bytes())?;
            }
            if old.metadata != self.files.metadata {
                replace("metadata.json", &json)?;
            }
        } else {
            let parent = self.directory.parent().ok_or(State::Failed)?;
            fs::create_dir_all(parent).map_err(|_| State::Failed)?;
            let staging = tempfile::tempdir_in(parent).map_err(|_| State::Failed)?;
            fs::write(staging.path().join("extension.js"), &self.files.script)
                .map_err(|_| State::Failed)?;
            fs::write(staging.path().join("metadata.json"), json).map_err(|_| State::Failed)?;
            fs::rename(staging.path(), &self.directory).map_err(|_| State::Failed)?;
            let _ = staging.keep();
        }
        Ok(())
    }
}

// GNOME does not index a newly installed local extension until the next
// session on some releases. In that case queue just our UUID, using GNOME's
// native settings tool. Never change the global user-extensions switch.
fn settings(verb: &str, key: &str, value: Option<&str>) -> Result<String> {
    let out = Command::new("/usr/bin/gsettings")
        .args([verb, "org.gnome.shell", key])
        .args(value)
        .output()
        .map_err(|_| State::Failed)?;
    if !out.status.success() {
        return Err(State::Failed);
    }
    String::from_utf8(out.stdout)
        .map(|s| s.trim().to_string())
        .map_err(|_| State::Failed)
}

fn extension_ids(value: &str) -> Result<Vec<&str>> {
    // Reject unexpected GVariant syntax instead of rewriting unrelated IDs.
    let list = value
        .strip_prefix("@as ")
        .unwrap_or(value)
        .strip_prefix('[')
        .and_then(|v| v.strip_suffix(']'))
        .ok_or(State::Failed)?;
    if list.trim().is_empty() {
        return Ok(Vec::new());
    }
    list.split(',')
        .map(|item| {
            item.trim()
                .strip_prefix('\'')
                .and_then(|v| v.strip_suffix('\''))
                .filter(|s| {
                    !s.is_empty()
                        && s.bytes()
                            .all(|c| c.is_ascii_alphanumeric() || b"@_.-+".contains(&c))
                })
                .ok_or(State::Failed)
        })
        .collect()
}

fn plan_change(raw: &str, add: bool) -> Result<Option<String>> {
    let mut ids = extension_ids(raw)?;
    if ids.contains(&UUID) == add {
        return Ok(None);
    }
    ids.retain(|id| *id != UUID);
    if add {
        ids.push(UUID);
    }
    let value = ids
        .iter()
        .map(|id| format!("'{id}'"))
        .collect::<Vec<_>>()
        .join(", ");
    Ok(Some(format!("[{value}]")))
}

fn registration(action: Action) -> Result<State> {
    let enabled = settings("get", ENABLED, None)?;
    let disabled = settings("get", DISABLED, None)?;
    let on = action == Action::Enable;
    if action == Action::Status {
        return Ok(
            if extension_ids(&enabled)?.contains(&UUID)
                && !extension_ids(&disabled)?.contains(&UUID)
            {
                State::PendingLogin
            } else {
                State::Disabled
            },
        );
    }
    let changes = [
        (ENABLED, &enabled, plan_change(&enabled, on)?),
        (
            DISABLED,
            &disabled,
            if on {
                plan_change(&disabled, false)?
            } else {
                None
            },
        ),
    ];
    // Preflight all keys before clearing a user's disabled override.
    for (key, _, next) in &changes {
        if next.is_some() && settings("writable", key, None)? != "true" {
            return Err(State::Failed);
        }
    }
    for (key, original, next) in changes {
        let Some(next) = next else { continue };
        if settings("get", key, None)? != *original {
            return Err(State::Failed);
        }
        settings("set", key, Some(&next))?;
        if extension_ids(&settings("get", key, None)?)? != extension_ids(&next)? {
            return Err(State::Failed);
        }
    }
    Ok(if on {
        State::PendingLogin
    } else {
        State::Disabled
    })
}

pub fn manage(action: Action) -> State {
    manage_inner(action).unwrap_or_else(|state| state)
}

fn manage_inner(action: Action) -> Result<State> {
    if !super::requested()
        || !matches!(
            WaylandClipboardBackend::probe(),
            Err(WaylandError::DataControlUnavailable)
        )
    {
        return Ok(State::Unavailable);
    }
    let display = super::connect().map_err(|_| State::Unavailable)?;
    let (bus, shell) = gnome::shell_session(&display).map_err(|_| State::Unavailable)?;
    let api = bus.with_proxy(shell.as_str(), "/org/gnome/Shell", Duration::from_secs(3));
    let version: String = api.get(API, "ShellVersion").map_err(|_| State::Failed)?;
    let enabled: bool = api
        .get(API, "UserExtensionsEnabled")
        .map_err(|_| State::Failed)?;
    if !enabled && action != Action::Disable {
        return Ok(State::GloballyDisabled);
    }
    let directory = dirs::data_dir()
        .filter(|dir| dir.is_absolute())
        .ok_or(State::Failed)?
        .join("gnome-shell/extensions")
        .join(UUID);
    let exe = std::env::current_exe().map_err(|_| State::Failed)?;
    let bundle = Bundle::inspect(directory, &exe, &version)?;
    let (info,): (PropMap,) = api
        .method_call(API, "GetExtensionInfo", (UUID,))
        .map_err(|_| State::Failed)?;
    let known = !info.is_empty();
    if known && info.get("path").and_then(|v| v.0.as_str()) != bundle.directory.to_str() {
        return Err(State::Conflict);
    }
    if action == Action::Status {
        if let Some(change) = bundle.change() {
            return Ok(change);
        }
        if !known || !bundle.loaded(&info) {
            return registration(action);
        }
        return Ok(if gnome::bridge_owned(&bus, &shell) {
            State::Enabled
        } else {
            State::Disabled
        });
    }
    if action == Action::Enable {
        bundle.install()?;
    }
    if !known {
        return registration(action);
    }
    let method = if action == Action::Enable {
        "EnableExtension"
    } else {
        "DisableExtension"
    };
    let (ok,): (bool,) = api
        .method_call(API, method, (UUID,))
        .map_err(|_| State::Failed)?;
    if !ok {
        return Err(State::Failed);
    }
    if action == Action::Disable {
        return Ok(State::Disabled);
    }
    if !bundle.loaded(&info) {
        return Ok(State::PendingLogin);
    }
    Ok(State::Enabled)
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::os::unix::fs::symlink;

    fn inspect(path: &Path) -> Result<Bundle> {
        Bundle::inspect(path.to_owned(), Path::new(LEGACY_DESKTOP), "51.0")
    }

    #[test]
    fn checks_support_without_writing_any_files() {
        let root = tempfile::tempdir().unwrap();
        let directory = root.path().join("extensions").join(UUID);
        for version in ["46", "47.2", "48.1", "49", "50.0", "51.1"] {
            let bundle =
                Bundle::inspect(directory.clone(), Path::new(LEGACY_DESKTOP), version).unwrap();
            assert_eq!(bundle.change(), Some(State::Install));
            assert!(bundle.files.metadata[PINS].is_null());
        }
        for version in ["", "GNOME 51", "45", "52.0"] {
            assert!(matches!(
                Bundle::inspect(directory.clone(), Path::new(LEGACY_DESKTOP), version),
                Err(State::Unsupported)
            ));
        }
        assert!(!directory.parent().unwrap().exists());
        assert_eq!(
            client_pin(Path::new("/usr/lib/DezirClip-MyGo/dzc")),
            Ok(None)
        );
        assert_eq!(client_pin(Path::new("/usr/bin/dzc")), Ok(None));
        assert_eq!(client_pin(Path::new("/tmp/dzc")), Err(State::Unavailable));
        for path in [SYSTEM_SERVICE, LEGACY_DESKTOP, MYGO_SERVICE] {
            assert!(JS.contains(&format!("'{path}'")));
        }
    }

    #[test]
    fn installs_embedded_files_only_and_preserves_unrelated_contents() {
        let root = tempfile::tempdir().unwrap();
        let directory = root.path().join("extensions").join(UUID);
        let bundle = inspect(&directory).unwrap();
        bundle.install().unwrap();
        assert_eq!(fs::read_dir(&directory).unwrap().count(), 2);
        assert_eq!(
            text(&directory.join("extension.js")).unwrap(),
            JS.replace("\r\n", "\n")
        );
        assert_eq!(inspect(&directory).unwrap().change(), None);
        let extra = directory.join("keep.txt");
        fs::write(&extra, "mine").unwrap();
        assert_eq!(bundle.install(), Err(State::Conflict));
        let plan = inspect(&directory).unwrap();
        let script = directory.join("extension.js");
        fs::write(&script, "unmanaged").unwrap();
        assert_eq!(plan.install(), Err(State::Conflict));
        assert!(matches!(inspect(&directory), Err(State::Conflict)));
        assert_eq!(text(&script).unwrap(), "unmanaged");
        assert_eq!(text(&extra).unwrap(), "mine");
    }

    #[test]
    fn rejects_symlinks_and_malformed_manifests() {
        let root = tempfile::tempdir().unwrap();
        let directory = root.path().join(UUID);
        inspect(&directory).unwrap().install().unwrap();
        let link = root.path().join("linked");
        symlink(&directory, &link).unwrap();
        assert!(matches!(inspect(&link), Err(State::Conflict)));
        let meta = directory.join("metadata.json");
        let mut metadata: Value = serde_json::from_str(METADATA).unwrap();
        metadata[PINS] = serde_json::json!({"/usr/bin/dezirclip": "invalid digest"});
        fs::write(&meta, metadata.to_string()).unwrap();
        assert!(matches!(inspect(&directory), Err(State::Conflict)));
        fs::write(&meta, METADATA).unwrap();
        let script = directory.join("extension.js");
        let outside = root.path().join("other.js");
        fs::rename(&script, &outside).unwrap();
        symlink(outside, script).unwrap();
        assert!(matches!(inspect(&directory), Err(State::Conflict)));
    }

    #[test]
    fn portable_pins_keep_legacy_desktop_and_mygo_service_distinct_and_reject_stale_writes() {
        let root = tempfile::tempdir().unwrap();
        let directory = root.path().join(UUID);
        let mygo = root.path().join("bundle/usr/lib/DezirClip-MyGo/dzc");
        let legacy = root.path().join("mount/usr/bin/dezirclip");
        let service = mygo.with_file_name("dzc-service");
        for exe in [&service, &legacy] {
            fs::create_dir_all(exe.parent().unwrap()).unwrap();
        }
        fs::write(&service, b"service").unwrap();
        fs::write(&legacy, b"legacy-desktop").unwrap();
        let plan = |exe: &Path| Bundle::inspect(directory.clone(), exe, "46.0").unwrap();
        plan(&mygo).install().unwrap();
        let first = plan(&mygo);
        assert_eq!(first.change(), None);
        let pins = &first.files.metadata[PINS];
        assert_eq!(
            pins[MYGO_SERVICE],
            format!("{:x}", Sha256::digest(b"service"))
        );
        assert!(pins[LEGACY_DESKTOP].is_null());
        let update = plan(&legacy);
        assert_eq!(update.change(), Some(State::Update));
        assert_eq!(plan(&mygo).files.metadata, first.files.metadata);
        update.install().unwrap();
        assert_eq!(first.install(), Err(State::Conflict));
        let both = plan(&mygo);
        assert_eq!(both.change(), None);
        assert_eq!(both.files.metadata[PINS][MYGO_SERVICE], pins[MYGO_SERVICE]);
        assert_ne!(both.files.metadata[PIN_ID], first.files.metadata[PIN_ID]);
        assert_eq!(
            both.files.metadata[PINS][LEGACY_DESKTOP],
            format!("{:x}", Sha256::digest(b"legacy-desktop"))
        );
        fs::write(service, b"updated").unwrap();
        assert_eq!(plan(&mygo).change(), Some(State::Update));
        assert_eq!(plan(&legacy).change(), None);
    }

    #[test]
    fn preserves_other_extensions_and_rejects_unrecognized_gvariant_input() {
        let before = "['mail@test', 'other.thing-1@local']";
        let with_id = format!("['mail@test', 'other.thing-1@local', '{UUID}']");
        assert_eq!(plan_change("@as []", false).unwrap(), None);
        assert_eq!(plan_change(before, true).unwrap(), Some(with_id.clone()));
        assert_eq!(plan_change(&with_id, true).unwrap(), None);
        assert_eq!(
            plan_change(&with_id, false).unwrap().as_deref(),
            Some(before)
        );
        for invalid in [
            "",
            "['missing]",
            "['bad,id']",
            "not an array",
            "[1]",
            "['']",
        ] {
            assert_eq!(plan_change(invalid, true), Err(State::Failed));
        }
    }
}
