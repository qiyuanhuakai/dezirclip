#[cfg(target_os = "macos")]
fn main() -> std::io::Result<()> {
    use dzc_host::{
        Host, HostOptions,
        darwin_capture::DarwinCapture,
        darwin_clipboard::DarwinClipboardPump,
        darwin_desktop::{serve_darwin_desktop, wire_error},
        darwin_profile::DarwinProfile,
        wire::HostMode,
    };
    use dzc_platform::{
        darwin_keychain::DarwinKeyProvider, darwin_launcher::require_bundled_launcher,
        ipc::canonical_private_directory,
    };
    use security_framework::os::macos::keychain::SecKeychain;
    use std::{
        io::{self, Read, Write},
        path::PathBuf,
    };

    let mut args = std::env::args_os().skip(1);
    let first = args.next();
    if first.as_deref() == Some(std::ffi::OsStr::new("--own-exports")) && args.len() == 0 {
        dzc_platform::darwin_launcher::require_export_owner()?;
        return dzc_platform::darwin_export::watch();
    }
    if first.as_deref() == Some(std::ffi::OsStr::new("desktop-tools")) {
        require_bundled_launcher()?;
        let action = args.next();
        if args.next().is_some() {
            return Err(io::ErrorKind::InvalidInput.into());
        }
        match action.as_deref().and_then(std::ffi::OsStr::to_str) {
            Some("preview-theme") => {
                let theme = dzc_host::read_preview_theme(io::stdin().lock())
                    .map_err(|e| io::Error::new(io::ErrorKind::InvalidData, e))?;
                serde_json::to_writer(io::stdout(), &theme)?;
            }
            Some("evaluate-update") => {
                const LIMIT: u64 = 2 * 256 * 1024 + 1024;
                let mut bytes = Vec::new();
                io::stdin().take(LIMIT + 1).read_to_end(&mut bytes)?;
                let evaluate = || {
                    if bytes.len() as u64 > LIMIT {
                        return Err("update_invalid_manifest".to_owned());
                    }
                    let input = serde_json::from_slice(&bytes).map_err(|_| "update_invalid_manifest")?;
                    let version = semver::Version::parse(env!("CARGO_PKG_VERSION"))
                        .map_err(|_| "update_invalid_version")?;
                    dzc_host::update::check_manual_indexes(input, &version, "macos", std::env::consts::ARCH)
                };
                match evaluate() {
                    Ok(check) => serde_json::to_writer(io::stdout(), &check)?,
                    Err(message) => {
                        eprintln!("{message}");
                        std::process::exit(1);
                    }
                }
            }
            Some("installed-apps") => {
                serde_json::to_writer(io::stdout(), &dzc_platform::apps::scan_installed_apps()?)?
            }
            Some("running-paste-apps") => {
                serde_json::to_writer(io::stdout(), &dzc_platform::apps::running_paste_apps()?)?
            }
            Some("default-apps") => {
                serde_json::to_writer(io::stdout(), &dzc_platform::apps::system_default_apps()?)?
            }
            _ => return Err(io::ErrorKind::InvalidInput.into()),
        }
        return Ok(());
    }
    let authorize = first.as_deref() == Some(std::ffi::OsStr::new("--authorize-profile"));
    let first = if authorize { args.next() } else { first };
    let directory = first.map(PathBuf::from).filter(|path| path.is_absolute());
    let Some(directory) = directory.filter(|_| args.next().is_none()) else {
        return Err(io::Error::new(
            io::ErrorKind::InvalidInput,
            "one absolute helper data directory is required",
        ));
    };
    require_bundled_launcher()?;
    let directory = canonical_private_directory(&directory)?;
    let (clipboard, actions) = DarwinClipboardPump::open()?;
    let runtime = tokio::runtime::Builder::new_current_thread()
        .enable_all()
        .build()?;
    let _entered = runtime.enter();
    let keychain = SecKeychain::default().map_err(io::Error::other)?;
    let profile = match DarwinProfile::open(&directory.join("profile"), |id| {
        if authorize {
            DarwinKeyProvider::authorize_existing_profile(keychain, id)
        } else {
            DarwinKeyProvider::for_profile(keychain, id)
        }
    }) {
        Ok(profile) => profile,
        Err(error) => {
            use dzc_core::crypto::EncryptionError;
            if error.get_ref().and_then(|e| e.downcast_ref::<EncryptionError>())
                == Some(&EncryptionError::KeyUnavailable)
            {
                // No grant has been issued. Report only a fixed nonsecret
                // discriminator on the private bootstrap pipe.
                writeln!(io::stdout(), "profile_key_unavailable")?;
            }
            return Err(error);
        }
    };
    let host = Host::new(HostOptions {
        mode: HostMode::Service,
        history: profile.history.clone(),
        directory: profile.directory.clone(),
        actions,
    })
    .map_err(wire_error)?;
    let grant = host.grants().issue_bundled_desktop().map_err(wire_error)?;
    let capture = match DarwinCapture::start(&host, &clipboard) {
        Ok(capture) => Some(capture),
        Err(dzc_host::wire::WireErrorCode::Busy) => {
            host.set_capture_diagnostic("capture_ownership_unavailable")
                .map_err(wire_error)?;
            None
        }
        Err(error) => return Err(wire_error(error)),
    };

    {
        let mut output = io::stdout().lock();
        serde_json::to_writer(
            &mut output,
            &serde_json::json!({
                "instance": host.instance_id(), "grant": grant.token(), "socket": profile.endpoint.address(),
            }),
        )?;
        writeln!(output)?;
        output.flush()?;
    }
    let (closed, parent) = tokio::sync::oneshot::channel();
    std::thread::Builder::new()
        .name("dzc-darwin-parent".into())
        .spawn(move || {
            let result = match io::stdin().lock().read(&mut [0]) {
                Ok(0) => Ok(()),
                Ok(_) => Err(io::Error::new(
                    io::ErrorKind::InvalidData,
                    "unexpected launcher command",
                )),
                Err(error) => Err(error),
            };
            let _ = closed.send(result);
        })?;
    runtime.block_on(serve_darwin_desktop(
        host,
        profile.listener,
        clipboard,
        capture,
        grant,
        async { parent.await.map_err(io::Error::other)? },
    ))
}

#[cfg(not(target_os = "macos"))]
fn main() -> std::io::Result<()> {
    Err(std::io::Error::new(
        std::io::ErrorKind::Unsupported,
        "requires macOS",
    ))
}
