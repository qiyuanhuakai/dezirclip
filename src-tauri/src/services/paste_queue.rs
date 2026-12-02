use crate::app::ipc_host::DesktopHost;
use dzc_host::wire::*;
use tauri::{AppHandle, Emitter, Manager, State};

async fn queue_state(host: &DesktopHost) -> Result<(RuntimeState, QueueState), String> {
    let state: RuntimeState = host
        .call(Method::Health, serde_json::json!({}), "RuntimeState")
        .await?;
    let queue = host
        .call(
            Method::DesktopQueueGet,
            LibraryStateParams {
                service_instance_id: state.service_instance_id.clone(),
                expected_epoch: state.privacy_epoch,
            },
            "QueueState",
        )
        .await?;
    Ok((state, queue))
}

async fn read_queue_status(host: &DesktopHost, access: LibraryStateParams) -> Result<QueueStatus, String> {
    match host.call(Method::DesktopQueueStatus, &access, "QueueStatus").await {
        Ok(status) => Ok(status),
        Err(error) if error == "ClipboardHostUnavailable" => {
            // Earlier Hosts expose the same revision only with the full queue.
            let queue: QueueState = host.call(Method::DesktopQueueGet, access, "QueueState").await?;
            Ok(QueueStatus {
                count: u32::try_from(queue.ids.len()).map_err(|_| "PasteQueueStatusInvalid")?,
                revision: queue.revision,
                preferences: queue.preferences,
            })
        }
        Err(error) => Err(error),
    }
}

#[tauri::command]
pub async fn get_paste_queue_status_owned(
    host: State<'_, DesktopHost>,
    expected_host_instance_id: String,
    expected_epoch: u64,
) -> Result<QueueStatus, String> {
    read_queue_status(&host, LibraryStateParams {
        service_instance_id: expected_host_instance_id,
        expected_epoch,
    }).await
}

#[tauri::command]
pub async fn clear_paste_queue_owned(
    host: State<'_, DesktopHost>,
    expected_host_instance_id: String,
    expected_epoch: u64,
    expected_revision: String,
) -> Result<(), String> {
    let result: OperationResult = host.call(
        Method::DesktopQueueSet,
        QueueReplaceParams {
            service_instance_id: expected_host_instance_id,
            expected_epoch,
            expected_revision: Some(expected_revision),
            ids: Vec::new(),
        },
        "OperationResult",
    ).await?;
    if result.performed { Ok(()) } else { Err("PasteQueueClearUnconfirmed".into()) }
}

#[tauri::command]
pub async fn get_paste_queue(host: State<'_, DesktopHost>) -> Result<Vec<i64>, String> {
    Ok(queue_state(&host).await?.1.ids)
}

#[tauri::command]
pub async fn set_paste_queue(app_handle: AppHandle, item_ids: Vec<i64>) -> Result<(), String> {
    let host = app_handle.state::<DesktopHost>();
    let state: RuntimeState = host
        .call(Method::Health, serde_json::json!({}), "RuntimeState")
        .await?;
    // This legacy command has no originating Host ID for RAM-only selections.
    if item_ids.iter().any(|id| *id <= 0) {
        return Err("SessionQueueUnavailable".into());
    }
    let empty = item_ids.is_empty();
    let _: OperationResult = host
        .call(
            Method::DesktopQueueSet,
            QueueReplaceParams {
                service_instance_id: state.service_instance_id,
                expected_epoch: state.privacy_epoch,
                expected_revision: None,
                ids: item_ids,
            },
            "OperationResult",
        )
        .await?;
    if empty {
        let _ = app_handle.emit("queue-finished", ());
    }
    Ok(())
}

#[tauri::command]
pub async fn clear_paste_queue(app_handle: AppHandle) -> Result<(), String> {
    set_paste_queue(app_handle, vec![]).await
}

async fn next(
    app: &AppHandle,
    target: Result<QueueTarget, String>,
    explicit: bool,
) -> Result<(), String> {
    let host = app.state::<DesktopHost>();
    let state: RuntimeState = host.call(Method::Health, serde_json::json!({}), "RuntimeState").await?;
    let queue = read_queue_status(&host, LibraryStateParams {
        service_instance_id: state.service_instance_id.clone(),
        expected_epoch: state.privacy_epoch,
    }).await?;
    if queue.count == 0 {
        if explicit || queue.preferences.sequential {
            let _ = app.emit("paste-queue-empty", ());
            let _ = app.emit("queue-finished", ());
        }
        return Ok(());
    }
    let result: QueueStepResult = host
        .blocking_call(
            Method::DesktopQueueNext,
            QueueNextParams {
                service_instance_id: state.service_instance_id,
                expected_epoch: state.privacy_epoch,
                expected_revision: queue.revision,
                target: target?,
            },
            "QueueStepResult",
        )
        .await?;
    emit_step(app, result, queue.preferences.delete_after_paste);
    Ok(())
}

fn emit_step(app: &AppHandle, result: QueueStepResult, delete: bool) {
    if result.status == "delivery_unconfirmed" {
        let _ = app.emit("paste-queue-unavailable", "PasteDeliveryUnconfirmed");
    } else if result.status == "metadata_failed" {
        let _ = app.emit(
            "paste-queue-unavailable",
            "PasteCompletedMetadataUpdateFailed",
        );
    }
    if result.status == "pasted" || result.status == "metadata_failed" {
        let _ = app.emit("queue-item-pasted", result.id);
        if delete && result.status == "pasted" {
            let _ = app.emit("clipboard-removed", result.id);
        }
    }
    if result.remaining == 0 {
        let _ = app.emit("queue-finished", ());
    }
}

pub(crate) fn start_step(app: AppHandle, explicit: bool) {
    #[cfg(target_os = "linux")]
    if dzc_platform::runtime::is_native_wayland() {
        use std::sync::atomic::{AtomicBool, Ordering};
        static ACTIVE: AtomicBool = AtomicBool::new(false);
        if app.try_state::<crate::app_state::SettingsState>()
            .is_none_or(|settings| !settings.sequential_mode.load(Ordering::Relaxed))
            || ACTIVE.swap(true, Ordering::AcqRel) {
            return;
        }
        tauri::async_runtime::spawn(async move {
            let host = app.state::<DesktopHost>();
            let result = match host.wait_for_startup().await {
                Ok(()) => host.step_wayland_queue().await,
                Err(error) => Err(error),
            };
            ACTIVE.store(false, Ordering::Release);
            match result {
                Ok(result) if result.status == "empty" => {
                    let _ = app.emit("paste-queue-empty", ());
                }
                Ok(result) => emit_step(&app, result, false),
                Err(error) => { let _ = app.emit("paste-queue-unavailable", error); }
            }
        });
        return;
    }
    // Freeze the destination at hotkey dispatch, before scheduling any IPC.
    let target = dzc_platform::runtime::QueueInputTarget::foreground()
        .map_err(|_| "PasteTargetUnavailable".to_owned());
    tauri::async_runtime::spawn(async move {
        if let Err(error) = next(&app, target, explicit).await {
            let _ = app.emit("paste-queue-unavailable", error);
        }
    });
}

#[tauri::command]
pub fn paste_next_step(app_handle: AppHandle) {
    start_step(app_handle, true);
}
