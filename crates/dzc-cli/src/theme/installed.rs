//! Only explicit install/export operations connect to an existing control
//! endpoint. Never retry a write after transport loss or infer a new epoch.
use super::{compile, ThemeCommand, ThemePackage};
use dzc_host::{
    controller,
    wire::{CapabilityReport, ClientRole, Method, OperationResult, Permission},
    Client,
};
use serde_json::{json, Value};
use std::{io, path::Path};

fn absolute(path: &Path) -> Result<String, String> {
    std::path::absolute(path)
        .map_err(|e| e.to_string())?
        .into_os_string()
        .into_string()
        .map_err(|_| "theme path must be UTF-8".into())
}
fn request_error(e: io::Error) -> String {
    format!("theme request failed: {e}")
}
fn write_error(e: io::Error) -> String {
    if e.kind() == io::ErrorKind::PermissionDenied {
        return request_error(e);
    }
    format!("Host response unavailable ({e}). Check the installed theme or output file before trying again.")
}

pub(super) fn run(command: ThemeCommand) -> Result<(), String> {
    tokio::runtime::Builder::new_current_thread()
        .enable_all()
        .build()
        .map_err(|e| e.to_string())?
        .block_on(connected(command))
}

async fn connected(command: ThemeCommand) -> Result<(), String> {
    let database = dzc_host::data::database_path()?;
    let endpoint = controller::endpoint(&database).map_err(request_error)?;
    let mut client=Client::control(&endpoint,ClientRole::Cli).await.map_err(|e|format!("Open this version of DezirClip or start the matching service with 'dzc service start --no-capture' before managing installed themes ({e})."))?;
    if client.hello.core_version != env!("CARGO_PKG_VERSION")
        || !client
            .hello
            .permissions
            .contains(&Permission::ServiceManage)
    {
        return Err("Use the CLI bundled with the running Host.".into());
    }
    let capabilities: CapabilityReport = client
        .call(Method::Capabilities, json!({}), "CapabilityReport")
        .await
        .map_err(request_error)?;
    if !["get", "inspect", "import", "export"].iter().all(|name| {
        capabilities
            .methods
            .contains(&format!("desktop.themes.{name}"))
    }) {
        return Err("This Host does not support CLI theme management.".into());
    }
    let state = &client.hello.state;
    let mut params = json!({"service_instance_id":state.service_instance_id,"expected_epoch":state.privacy_epoch});
    match command {
        ThemeCommand::ResetLayout => {
            if !capabilities
                .methods
                .iter()
                .any(|s| s == "desktop.themes.reset_layout")
            {
                return Err("Layout reset unavailable.".into());
            }
            client
                .call::<OperationResult>(
                    Method::DesktopThemesResetLayout,
                    params,
                    "OperationResult",
                )
                .await
                .map_err(write_error)?;
            println!("Standard layout restored. Your current theme remains selected.");
        }
        ThemeCommand::Import { path } => {
            params["path"] = json!(absolute(&path)?);
            let inspection: Value = client
                .call(Method::DesktopThemesInspect, &params, "ThemeInspection")
                .await
                .map_err(request_error)?;
            let source_id = inspection["theme"]["id"]
                .as_str()
                .ok_or("missing inspected theme ID")?;
            let index: Value = client
                .call(
                    Method::DesktopThemesList,
                    json!({
                        "service_instance_id": params["service_instance_id"],
                        "expected_epoch": params["expected_epoch"]
                    }),
                    "ThemeIndex",
                )
                .await
                .map_err(request_error)?;
            let ids = index["ids"].as_array().ok_or("invalid theme index")?;
            if ids.iter().any(|v| v.as_str() == Some(source_id)) {
                return Err(format!("A theme with ID '{source_id}' already exists. Change the ID in your project and repack."));
            }
            if ids.len() >= dzc_core::domain::theme::MAX_CUSTOM_THEMES {
                return Err("All 32 custom theme slots are in use. Export and remove an unused theme first.".into());
            }
            params["expected_sha256"] = json!(inspection["sha256"]
                .as_str()
                .ok_or("Host did not return an import digest")?);
            let saved: Value = client
                .call(Method::DesktopThemesImport, params, "DesktopThemePackage")
                .await
                .map_err(write_error)?;
            println!(
                "Installed {}. Choose it in Appearance when ready.",
                saved["id"].as_str().ok_or("missing installed theme ID")?
            );
        }
        ThemeCommand::Export {
            id,
            output,
            target,
            new_id,
        } => {
            params["id"] = json!(id);
            let mut saved: Value = client
                .call(Method::DesktopThemesGet, &params, "DesktopThemePackage")
                .await
                .map_err(request_error)?;
            let original = saved
                .as_object_mut()
                .ok_or("invalid theme response")?
                .remove("original_sha256");
            let mut theme: ThemePackage =
                serde_json::from_value(saved).map_err(|e| e.to_string())?;
            theme.validate()?;
            if let Some(target) = target {
                return compile(theme, target, new_id, &output);
            }
            super::announce_reader(&theme);
            if original.is_none() {
                eprintln!("The pre-upgrade library has no original for this theme. Exporting its normalized contents.")
            }
            if let Some(ext) = theme.bundle.as_ref().map(|bundle| bundle.format.as_str()) {
                if output.extension().and_then(|s| s.to_str()) != Some(ext) {
                    return Err(format!("Use .{ext} to preserve the installed package."));
                }
            }
            params["path"] = json!(absolute(&output)?);
            let result: OperationResult = client
                .call(Method::DesktopThemesExport, params, "OperationResult")
                .await
                .map_err(write_error)?;
            if !result.performed {
                return Err("The Host did not export this theme.".into());
            }
            println!("{}", output.display());
        }
        _ => return Err("Unexpected theme command".into()),
    }
    Ok(())
}
