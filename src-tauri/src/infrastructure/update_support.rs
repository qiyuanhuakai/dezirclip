use dzc_host::update::{UpdateInstallation, UpdateSupport};
use std::path::Path;
use tauri::utils::{config::BundleType, platform::bundle_type};

pub fn installation_support() -> UpdateSupport {
    if cfg!(feature = "portable") {
        return UpdateSupport::new(UpdateInstallation::Portable);
    }
    if std::env::var_os("FLATPAK_ID").is_some() || Path::new("/.flatpak-info").exists() {
        return UpdateSupport::new(UpdateInstallation::PackageManager);
    }
    let installation = match bundle_type() {
        Some(BundleType::Nsis) => UpdateInstallation::Nsis,
        Some(BundleType::AppImage) => {
            let writable = std::env::var_os("APPIMAGE")
                .map(std::path::PathBuf::from)
                .is_some_and(|path| appimage_is_writable(&path));
            if writable { UpdateInstallation::AppImage } else { UpdateInstallation::AppImageReadOnly }
        }
        #[cfg(target_os = "linux")]
        Some(BundleType::Deb) => return system_package_support(UpdateInstallation::Deb),
        #[cfg(target_os = "linux")]
        Some(BundleType::Rpm) => return system_package_support(UpdateInstallation::Rpm),
        _ => UpdateInstallation::Unpackaged,
    };
    UpdateSupport::new(installation)
}

#[cfg(target_os = "linux")]
fn system_package_support(installation: UpdateInstallation) -> UpdateSupport {
    let tools_available = system_package_manager(installation == UpdateInstallation::Deb).is_some();
    let mut support = UpdateSupport::new(installation);
    if !tools_available {
        support.can_install = false;
        support.reason = "system_package_tools_missing";
    }
    support
}

#[cfg(target_os = "linux")]
fn system_package_manager(deb: bool) -> Option<&'static str> {
    use std::os::unix::fs::PermissionsExt;
    let executable = |path: &str| std::fs::metadata(path).is_ok_and(|info| {
        info.is_file() && info.permissions().mode() & 0o111 != 0
    });
    if !executable("/usr/bin/pkexec") {
        return None;
    }
    let candidates: &[&str] = if deb { &["/usr/bin/apt-get"] }
        else { &["/usr/bin/dnf5", "/usr/bin/dnf", "/usr/bin/zypper"] };
    candidates.iter().copied().find(|path| executable(path))
}

#[cfg(target_os = "linux")]
pub fn install_system_package(deb: bool, filename: &str, bytes: &[u8]) -> Result<(), String> {
    use std::{io::Write, os::unix::fs::OpenOptionsExt, process::{Command, Stdio}};
    let unavailable = || "update_install_failed".to_owned();
    let manager = system_package_manager(deb).ok_or_else(unavailable)?;
    if Path::new(filename).file_name().and_then(|name| name.to_str()) != Some(filename) {
        return Err(unavailable());
    }
    let staging = std::env::temp_dir().canonicalize().map_err(|_| unavailable())?
        .join(format!(".dezirclip-update-{}", uuid::Uuid::new_v4()));
    let mut options = std::fs::DirBuilder::new();
    use std::os::unix::fs::DirBuilderExt;
    options.mode(0o700).create(&staging).map_err(|_| unavailable())?;
    let package = staging.join(filename);
    let result = (|| {
        let mut file = std::fs::OpenOptions::new().write(true).create_new(true).mode(0o600)
            .open(&package).map_err(|_| unavailable())?;
        file.write_all(bytes).and_then(|_| file.sync_all()).map_err(|_| unavailable())?;
        drop(file);
        let arguments: &[&str] = match manager {
            "/usr/bin/apt-get" => &["--yes", "--no-remove", "install"],
            "/usr/bin/zypper" => &["--non-interactive", "install"],
            _ => &["--assumeyes", "install"],
        };
        let status = Command::new("/usr/bin/pkexec").arg(manager).args(arguments).arg(&package)
            .stdin(Stdio::null()).status().map_err(|_| unavailable())?;
        status.success().then_some(()).ok_or_else(unavailable)
    })();
    let _ = std::fs::remove_file(package);
    let _ = std::fs::remove_dir(staging);
    result
}

fn appimage_is_writable(path: &Path) -> bool {
    let Some(parent) = path.parent() else { return false; };
    if !path.is_file() || !appimage_file_is_writable(path) {
        return false;
    }
    let probe = parent.join(format!(".dezirclip-update-{}", uuid::Uuid::new_v4()));
    match std::fs::OpenOptions::new().write(true).create_new(true).open(&probe) {
        Ok(file) => {
            drop(file);
            std::fs::remove_file(probe).is_ok()
        }
        Err(_) => false,
    }
}

#[cfg(target_os = "linux")]
fn appimage_file_is_writable(path: &Path) -> bool {
    use std::os::unix::ffi::OsStrExt;
    let Ok(path) = std::ffi::CString::new(path.as_os_str().as_bytes()) else { return false; };
    // An executing AppImage can reject writable opens with ETXTBSY. Installation replaces
    // its directory entry, so check effective-user access without opening the executable.
    unsafe { libc::faccessat(libc::AT_FDCWD, path.as_ptr(), libc::W_OK, libc::AT_EACCESS) == 0 }
}

#[cfg(not(target_os = "linux"))]
fn appimage_file_is_writable(path: &Path) -> bool {
    std::fs::OpenOptions::new().write(true).open(path).is_ok()
}

#[cfg(all(test, target_os = "linux"))]
mod tests {
    use super::*;
    use std::os::unix::fs::PermissionsExt;

    #[test]
    fn appimage_support_requires_writable_file_and_parent() {
        let directory = std::env::temp_dir().join(format!("dzc-appimage-support-{}", uuid::Uuid::new_v4()));
        std::fs::create_dir(&directory).unwrap();
        let image = directory.join("fixture.AppImage");
        std::fs::write(&image, b"fixture").unwrap();
        std::fs::set_permissions(&image, std::fs::Permissions::from_mode(0o755)).unwrap();
        assert!(appimage_is_writable(&image));
        std::fs::set_permissions(&image, std::fs::Permissions::from_mode(0o555)).unwrap();
        assert!(!appimage_is_writable(&image));
        std::fs::set_permissions(&image, std::fs::Permissions::from_mode(0o755)).unwrap();
        std::fs::set_permissions(&directory, std::fs::Permissions::from_mode(0o555)).unwrap();
        assert!(!appimage_is_writable(&image));
        std::fs::set_permissions(&directory, std::fs::Permissions::from_mode(0o755)).unwrap();
        assert!(appimage_is_writable(&image));
        assert_eq!(std::fs::read_dir(&directory).unwrap().count(), 1);
        std::fs::remove_file(&image).unwrap();
        assert!(!appimage_is_writable(&image));
        std::fs::remove_dir(directory).unwrap();
    }

    #[test]
    fn executing_writable_appimage_is_not_misclassified_as_read_only() {
        let directory = std::env::temp_dir().join(format!("dzc-running-appimage-{}", uuid::Uuid::new_v4()));
        std::fs::create_dir(&directory).unwrap();
        let image = directory.join("fixture.AppImage");
        std::fs::copy("/bin/sleep", &image).unwrap();
        std::fs::set_permissions(&image, std::fs::Permissions::from_mode(0o755)).unwrap();
        let mut process = std::process::Command::new(&image).arg("30").spawn().unwrap();
        let busy = std::fs::OpenOptions::new().write(true).open(&image).unwrap_err();
        assert_eq!(busy.raw_os_error(), Some(libc::ETXTBSY));
        let writable = appimage_is_writable(&image);
        process.kill().unwrap();
        process.wait().unwrap();
        std::fs::remove_file(&image).unwrap();
        std::fs::remove_dir(directory).unwrap();
        assert!(writable);
    }
}
