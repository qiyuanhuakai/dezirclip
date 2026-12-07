use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use base64::{engine::general_purpose, Engine as _};
use serde::Serialize;
use tauri::{AppHandle, Emitter, Manager};

use crate::app::ipc_host::ScreenDelivery;
use crate::services::clipboard_ops;
use crate::services::clipboard::{process_new_entry, ClipboardData, GeneratedCaptureTicket};
use crate::services::screenshot::{self, FrozenScreenFrame, MonitorRect, ScreenshotResult};

/// The frontend already listens on this channel (`useToastListener`) but
/// nothing on the backend ever emitted it, so it was a listener waiting for an
/// event that could not arrive. The payload is an i18n key, not finished text —
/// the backend has no locale, and hard-coding one language here would defeat
/// the three-language build.
const EVENT_TOAST: &str = "toast";
const REGION_SELECT_LABEL: &str = "region-select";
const REGION_SESSION_EVENT: &str = "region-capture-session-changed";
const FEEDBACK_LABEL_PREFIX: &str = "screenshot-feedback-";
static FEEDBACK_GENERATION: AtomicU64 = AtomicU64::new(0);

pub(crate) fn clear_capture_feedback(app: &AppHandle) -> u64 {
    let generation = FEEDBACK_GENERATION.fetch_add(1, Ordering::AcqRel) + 1;
    for (label, window) in app.webview_windows() {
        if label.starts_with(FEEDBACK_LABEL_PREFIX) {
            let _ = window.destroy();
        }
    }
    generation
}

#[derive(Default)]
struct FeedbackOptions {
    compact: bool,
    animate: bool,
}

fn show_capture_feedback(
    app: &AppHandle,
    cursor: Option<(i32, i32)>,
    generation: u64,
    preview: Option<String>,
    options: FeedbackOptions,
) {
    if FEEDBACK_GENERATION.load(Ordering::Acquire) != generation {
        return;
    }
    let native_wayland = dzc_platform::runtime::is_native_wayland();
    let monitor = if native_wayland {
        None
    } else {
        let monitor = cursor.and_then(|(x, y)| app.monitor_from_point(f64::from(x), f64::from(y)).ok().flatten())
            .or_else(|| app.primary_monitor().ok().flatten());
        let Some(monitor) = monitor else { return; };
        Some(monitor)
    };
    let timeout = Duration::from_secs(5);
    let label = format!("{FEEDBACK_LABEL_PREFIX}{generation}");
    let preview_value = serde_json::to_string(&preview).unwrap_or_else(|_| "null".to_owned());
    let compact = options.compact;
    let start_script = format!(
        "globalThis.screenshotFeedback = {preview_value}; globalThis.screenshotFeedbackCompact = {compact};"
    );
    let builder = tauri::WebviewWindowBuilder::new(
        app, label, tauri::WebviewUrl::App("screenshot-feedback.html".into()),
    )
    .title("DezirClip")
    .visible(false)
    .focused(false)
    .focusable(false)
    .decorations(false)
    .transparent(!compact)
    .shadow(false)
    .skip_taskbar(true)
    .always_on_top(true)
    .initialization_script(start_script);
    let mut area = monitor.as_ref().map(|monitor| *monitor.work_area());
    let mut flight = None;
    let builder = match (area.as_mut(), monitor) {
        (Some(area), Some(monitor)) => {
            let scale = monitor.scale_factor();
            if compact {
                let width = ((158.0 * scale).round() as u32).clamp(1, area.size.width.max(1));
                let height = ((102.0 * scale).round() as u32).clamp(1, area.size.height.max(1));
                let free_x = area.size.width.saturating_sub(width) as i32;
                let free_y = area.size.height.saturating_sub(height) as i32;
                let inset = (20.0 * scale).round() as i32;
                let origin = area.position;
                let center = tauri::PhysicalPosition::new(origin.x + free_x / 2, origin.y + free_y / 2);
                let corner = tauri::PhysicalPosition::new(
                    origin.x + free_x - inset.min(free_x),
                    origin.y + free_y - inset.min(free_y),
                );
                area.size = tauri::PhysicalSize::new(width, height);
                area.position = if options.animate { center } else { corner };
                flight = options.animate.then_some((center, corner));
            }
            builder
                .position(f64::from(area.position.x) / scale, f64::from(area.position.y) / scale)
                .inner_size(f64::from(area.size.width) / scale, f64::from(area.size.height) / scale)
        }
        _ => builder.inner_size(1., 1.),
    };
    let result = builder.on_page_load(move |window, page| {
        if page.event() != tauri::webview::PageLoadEvent::Finished {
            return;
        }
        if FEEDBACK_GENERATION.load(Ordering::Acquire) != generation {
            let _ = window.destroy();
            return;
        }
        #[cfg(target_os = "linux")]
        let ignores_cursor = {
            use gtk::prelude::WidgetExt;
            let ready = !native_wayland
                || crate::infrastructure::linux_api::layer_panel::LayerPanel::cover_output_without_input(&window).is_some();
            ready && window.gtk_window().is_ok_and(|native| {
                // Tao expects a realized GDK window in its ignore-mouse event.
                // GTK can store the empty input region before the first map.
                native.input_shape_combine_region(Some(&gtk::cairo::Region::create()));
                true
            })
        };
        #[cfg(not(target_os = "linux"))]
        let ignores_cursor = window.set_ignore_cursor_events(true).is_ok();
        if !ignores_cursor
            || area.is_some_and(|area| window.set_position(area.position).is_err() || window.set_size(area.size).is_err())
            || window.show().is_err()
        {
            let _ = window.destroy();
            return;
        }
        let _ = window.eval("globalThis.showScreenshotFeedback()");
        tauri::async_runtime::spawn(async move {
            let started = tokio::time::Instant::now();
            if let Some((center, corner)) = flight {
                let travel = Duration::from_millis(350);
                loop {
                    if FEEDBACK_GENERATION.load(Ordering::Acquire) != generation {
                        return;
                    }
                    let t = (started.elapsed().as_secs_f64() / travel.as_secs_f64()).min(1.0);
                    let eased = 1.0 - (1.0 - t).powi(3);
                    let position = tauri::PhysicalPosition::new(
                        center.x + (f64::from(corner.x - center.x) * eased).round() as i32,
                        center.y + (f64::from(corner.y - center.y) * eased).round() as i32,
                    );
                    if window.set_position(position).is_err() || t >= 1.0 {
                        break;
                    }
                    tokio::time::sleep(Duration::from_millis(16)).await;
                }
            }
            let duration = Duration::from_millis(if native_wayland { 1280 } else { 1020 });
            tokio::time::sleep_until(started + duration).await;
            let _ = window.destroy();
        });
    })
    .build();
    if let Ok(window) = result {
        tauri::async_runtime::spawn(async move {
            tokio::time::sleep(timeout).await;
            let _ = window.destroy();
        });
    }
}

#[cfg(target_os = "linux")]
async fn capture_feedback_options(app: &AppHandle, native_wayland: bool) -> Option<FeedbackOptions> {
    let (send, receive) = tokio::sync::oneshot::channel();
    app.run_on_main_thread(move || {
        use gtk::prelude::GtkSettingsExt;
        let options = if native_wayland {
            crate::infrastructure::linux_api::layer_panel::LayerPanel::supported()
                .then(FeedbackOptions::default)
        } else {
            // A full-screen WebKit surface can cover the desktop before it renders on X11.
            let animate = gtk::Settings::default().is_none_or(|settings| settings.is_gtk_enable_animations());
            Some(FeedbackOptions { compact: true, animate })
        };
        let _ = send.send(options);
    }).ok()?;
    tokio::time::timeout(Duration::from_millis(250), receive)
        .await.ok().and_then(Result::ok).flatten()
}

enum FrozenCaptureTicket {
    Local { ticket: dzc_core::api::CaptureTicket, instance: String },
    Remote { instance: String, epoch: u64 },
}

impl FrozenCaptureTicket {
    fn suspend(ticket: GeneratedCaptureTicket) -> Result<Self, String> {
        match ticket {
            GeneratedCaptureTicket::Local { ticket, _work, instance } => {
                drop(_work);
                Ok(Self::Local { ticket, instance })
            }
            GeneratedCaptureTicket::Remote(_) => Err("ClipboardHostInstanceChanged".into()),
        }
    }

    async fn resume(self, app: &AppHandle) -> Result<Option<GeneratedCaptureTicket>, String> {
        match self {
            Self::Local { ticket, instance } => {
                let bridge = app.state::<crate::app::ipc_host::DesktopHost>();
                if bridge.instance()? != instance { return Err("ClipboardHostInstanceChanged".into()); }
                let host = bridge.embedded()?.ok_or("ClipboardHostInstanceChanged")?;
                let work = host.begin_work().map_err(|_| "CaptureWorkUnavailable")?;
                Ok(Some(GeneratedCaptureTicket::Local { ticket, _work: work, instance }))
            }
            Self::Remote { instance, epoch } => app.state::<crate::app::ipc_host::DesktopHost>()
                .begin_generated_for_snapshot(&instance, epoch).await.map(|upload| upload.map(GeneratedCaptureTicket::Remote)),
        }
    }
}

enum RegionSource {
    Local { frame: FrozenScreenFrame, ticket: Option<FrozenCaptureTicket> },
    Portal { client: dzc_host::Client, image: dzc_host::wire::ScreenImage, delivery: ScreenDelivery },
}

struct RegionCapture {
    token: String,
    generation: u64,
    rect: MonitorRect,
    source: RegionSource,
    preview: Arc<zeroize::Zeroizing<Vec<u8>>>,
    host_instance: String,
    privacy_epoch: u64,
    presented: bool,
}

#[derive(Serialize)]
pub struct RegionCaptureSession {
    token: String,
    x: i32,
    y: i32,
    scale: f64,
    width: u32,
    height: u32,
    generation: u64,
    presented: bool,
    fit_image: bool,
}

fn publish_region_session(token: Option<String>, generation: u64) {
    if let Some(app) = crate::global_state::GLOBAL_APP_HANDLE.get() {
        let _ = app.emit_to(REGION_SELECT_LABEL, REGION_SESSION_EVENT, serde_json::json!({ "token": token, "generation": generation }));
    }
}

struct RegionCaptureSlot {
    frame: Option<RegionCapture>,
    owner: Option<String>,
}

static REGION_CAPTURE: Mutex<RegionCaptureSlot> = Mutex::new(RegionCaptureSlot { frame: None, owner: None });
static REGION_CAPTURE_GENERATION: AtomicU64 = AtomicU64::new(0);
static REGION_WINDOW_OPERATION: tokio::sync::Mutex<()> = tokio::sync::Mutex::const_new(());

fn clear_region_slot(session: &mut RegionCaptureSlot, token: Option<&str>) -> bool {
    if let Some(token) = token {
        if session.owner.as_deref() != Some(token) { return false; }
    }
    session.frame = None;
    session.owner = None;
    true
}

/// Cancelling or destroying the selector releases and zeroes its RAM-only frame.
pub fn clear_region_capture() -> u64 {
    let mut session = REGION_CAPTURE.lock().unwrap_or_else(std::sync::PoisonError::into_inner);
    let generation = REGION_CAPTURE_GENERATION.fetch_add(1, Ordering::SeqCst).wrapping_add(1);
    clear_region_slot(&mut session, None);
    drop(session);
    publish_region_session(None, generation);
    generation
}

pub fn cancel_region_capture(app: &AppHandle) {
    let generation = clear_region_capture();
    // Cold startup can invalidate a capture before the lazy selector has a window to park.
    if app.get_webview_window(REGION_SELECT_LABEL).is_none() {
        return;
    }
    let app = app.clone();
    tauri::async_runtime::spawn(async move {
        let _operation = REGION_WINDOW_OPERATION.lock().await;
        if check_region_generation(generation).is_ok() {
            let _ = tauri::async_runtime::spawn_blocking(move || park_selector_window(&app)).await;
        }
    });
}

fn park_selector_window(app: &AppHandle) -> Result<(), String> {
    if let Some(window) = app.get_webview_window(REGION_SELECT_LABEL) {
        crate::app::auxiliary_windows::record_activity(REGION_SELECT_LABEL);
        window.hide().map_err(|error| error.to_string())?;
        crate::infrastructure::capture_visibility::confirm_hidden_selector(&window)?;
        let _ = window.set_focusable(false);
        crate::app::webview_memory::lower_window_memory(&window, "region-select-hide");
        shrink_parked_selector(&window)?;
    }
    Ok(())
}

fn shrink_parked_selector(window: &tauri::WebviewWindow) -> Result<(), String> {
    *LAST_OVERLAY_RECT.lock().map_err(|_| "RegionCaptureUnavailable")? = None;
    OVERLAY_SIZE_UNCONFIRMED.store(false, Ordering::SeqCst);
    #[cfg(target_os = "linux")]
    window.set_fullscreen(false).map_err(|error| error.to_string())?;
    window.set_size(tauri::PhysicalSize::new(1_u32, 1_u32)).map_err(|error| error.to_string())
}

fn take_region_capture(session: &mut Option<RegionCapture>, token: &str) -> Result<RegionCapture, String> {
    if session.as_ref().map(|value| value.token.as_str()) != Some(token) {
        return Err("RegionCaptureSessionExpired".into());
    }
    session.take().ok_or_else(|| "RegionCaptureSessionExpired".into())
}

fn check_region_generation(generation: u64) -> Result<(), String> {
    if generation != REGION_CAPTURE_GENERATION.load(Ordering::SeqCst) {
        return Err("RegionCaptureSessionExpired".into());
    }
    Ok(())
}

fn region_presentation_authority<'a>(slot: &'a RegionCaptureSlot, token: &str, generation: u64) -> Result<&'a RegionCapture, String> {
    let session = slot.frame.as_ref().ok_or("RegionCaptureSessionExpired")?;
    if slot.owner.as_deref() != Some(token) || session.token != token || session.generation != generation {
        return Err("RegionCaptureSessionExpired".into());
    }
    Ok(session)
}

#[tauri::command]
pub fn get_region_capture_session(window: tauri::WebviewWindow) -> Result<RegionCaptureSession, String> {
    if window.label() != REGION_SELECT_LABEL { return Err("RegionCaptureWindowRequired".into()); }
    let (token, rect, generation, presented, fit_image) = {
        let session = REGION_CAPTURE.lock().map_err(|_| "RegionCaptureUnavailable")?;
        let session = session.frame.as_ref().ok_or("RegionCaptureSessionExpired")?;
        (session.token.clone(), session.rect, session.generation, session.presented, matches!(session.source, RegionSource::Portal { .. }))
    };
    let scale = window.scale_factor().map_err(|_| "RegionCaptureUnavailable")?;
    if !scale.is_finite() || scale <= 0.0 { return Err("RegionCaptureUnavailable".into()); }
    Ok(RegionCaptureSession { token, x: rect.x, y: rect.y, scale, width: rect.width, height: rect.height, generation, presented, fit_image })
}

/// The mounted acknowledgement only permits preparing a session. Show it once
/// that session's PNG has decoded and committed to the hidden document.
#[tauri::command]
pub async fn present_region_capture(app: AppHandle, window: tauri::WebviewWindow, session_token: String, generation: u64) -> Result<(), String> {
    if window.label() != REGION_SELECT_LABEL { return Err("RegionCaptureWindowRequired".into()); }
    let _operation = REGION_WINDOW_OPERATION.lock().await;
    let (instance, epoch) = {
        let slot = REGION_CAPTURE.lock().map_err(|_| "RegionCaptureUnavailable")?;
        let session = region_presentation_authority(&slot, &session_token, generation)?;
        check_region_generation(generation)?;
        (session.host_instance.clone(), session.privacy_epoch)
    };
    if super::privacy_cmd::get_privacy_status(app.clone()).await?.privacy_epoch != epoch { return Err("PrivacyEpochChanged".into()); }
    if app.state::<crate::app::ipc_host::DesktopHost>().instance()? != instance { return Err("ClipboardHostInstanceChanged".into()); }
    tauri::async_runtime::spawn_blocking(move || {
        {
            let slot = REGION_CAPTURE.lock().map_err(|_| "RegionCaptureUnavailable")?;
            region_presentation_authority(&slot, &session_token, generation)?;
            check_region_generation(generation)?;
        }
        crate::app::webview_memory::restore_window_memory(&window, "region-select-show");
        let hide_failed_presentation = || {
            let hidden = window.hide().map_err(|error| error.to_string())
                .and_then(|_| crate::infrastructure::capture_visibility::confirm_hidden_selector(&window));
            if let Err(error) = hidden {
                crate::warn!("[screenshot] Failed to hide region selector after presentation failed: {error}");
                return;
            }
            crate::app::webview_memory::lower_window_memory(&window, "region-select-present-failed");
            let _ = shrink_parked_selector(&window);
            if check_region_generation(generation).is_ok() { clear_region_capture(); }
        };
        let show = || {
            // On X11 an always-on-top window can still sit under a dock. The
            // fullscreen state puts the frozen frame above the taskbar.
            #[cfg(target_os = "linux")]
            window.set_fullscreen(true)?;
            window.show().and_then(|_| window.set_focus())
        };
        let result = show()
            .map_err(|error| format!("Failed to show region selector: {error}"))
            .and_then(|_| window.is_visible().map_err(|error| error.to_string()))
            .and_then(|visible| if visible { Ok(()) } else { Err("RegionCaptureNotVisible".into()) });
        if result.is_err() || check_region_generation(generation).is_err() {
            hide_failed_presentation();
            result?;
            return Err("RegionCaptureSessionExpired".into());
        }
        let committed = REGION_CAPTURE.lock().map_err(|_| "RegionCaptureUnavailable".to_string()).and_then(|mut slot| {
            region_presentation_authority(&slot, &session_token, generation)?;
            check_region_generation(generation)?;
            slot.frame.as_mut().ok_or_else(|| "RegionCaptureSessionExpired".to_string())?.presented = true;
            Ok(())
        });
        if committed.is_err() {
            hide_failed_presentation();
            return committed;
        }
        publish_region_session(Some(session_token), generation);
        Ok(())
    }).await.map_err(|error| error.to_string())?
}

#[tauri::command]
pub async fn get_region_capture_frame(app: AppHandle, window: tauri::WebviewWindow, session_token: String) -> Result<tauri::ipc::Response, String> {
    if window.label() != REGION_SELECT_LABEL { return Err("RegionCaptureWindowRequired".into()); }
    let (generation, host_instance, epoch, preview) = {
        let slot = REGION_CAPTURE.lock().map_err(|_| "RegionCaptureUnavailable")?;
        let session = slot.frame.as_ref().ok_or("RegionCaptureSessionExpired")?;
        if slot.owner.as_deref() != Some(session_token.as_str()) || session.token != session_token {
            return Err("RegionCaptureSessionExpired".into());
        }
        check_region_generation(session.generation)?;
        (session.generation, session.host_instance.clone(), session.privacy_epoch, session.preview.clone())
    };
    let check_authority = || async {
        let current = super::privacy_cmd::get_privacy_status(app.clone()).await?;
        if current.privacy_epoch != epoch { return Err("PrivacyEpochChanged".to_string()); }
        if app.state::<crate::app::ipc_host::DesktopHost>().instance()? != host_instance {
            return Err("ClipboardHostInstanceChanged".to_string());
        }
        let slot = REGION_CAPTURE.lock().map_err(|_| "RegionCaptureUnavailable")?;
        if slot.owner.as_deref() != Some(session_token.as_str()) || slot.frame.as_ref().is_none_or(|frame| frame.generation != generation || frame.token != session_token) {
            return Err("RegionCaptureSessionExpired".to_string());
        }
        check_region_generation(generation)
    };
    check_authority().await?;
    let mut bytes = tauri::async_runtime::spawn_blocking(move || zeroize::Zeroizing::new(preview.to_vec()))
        .await.map_err(|_| "RegionCaptureUnavailable".to_string())?;
    check_authority().await?;
    Ok(tauri::ipc::Response::new(std::mem::take(&mut *bytes)))
}

/// Read the global cursor position in physical pixels, or `None` if the
/// platform cannot answer.
///
/// `AppHandle::cursor_position` is a desktop-global query in Tauri v2 -- it does
/// not resolve against a window's own frame -- and the `AppHandle` path
/// dispatches onto the main thread and waits, which is what makes it callable
/// from an async command. `show_quick_paste` makes the same call.
///
/// One helper rather than two call sites: the mask and the whole-screen capture
/// have to agree on where the user is looking, and a second copy of this query
/// is where they would start to drift.
fn global_cursor(app: &AppHandle) -> Option<(i32, i32)> {
    let cursor = app.cursor_position().ok()?;
    Some((cursor.x.round() as i32, cursor.y.round() as i32))
}

/// Cover the monitor the cursor is on.
///
/// The window used to rely on `"fullscreen": true` in `tauri.conf.json` alone.
/// That fills exactly one monitor and picks it from the window's own position,
/// which is wherever the overlay happened to be created -- so it landed on the
/// primary display no matter where the user was working. On a second monitor
/// that reads as "the mask does not cover the screen", because the screen you
/// are looking at has no mask at all and the other one is fully covered.
/// A 2560x1440 display on an unmodified build is the same failure with one
/// monitor: the config can only hold one static 1920x1080 rectangle.
///
/// Every other overlay here already resolves its monitor first
/// (`show_quick_paste`, the compact preview, the edge-docked window); this one
/// did not. So the size is set from the monitor instead, at show time, from a
/// config that can only ever hold one static rectangle.
///
/// `cursor_position()` is a desktop-global query in Tauri v2 -- it reaches
/// `AppHandle`, not the window's own frame, so it answers "where is the user
/// looking" rather than "where is this overlay" -- and the `AppHandle` path
/// dispatches onto the main thread and waits, which is what makes it callable
/// from an async command. This is the same call `show_quick_paste` makes.
///
/// If the cursor cannot pick a monitor, use the window's current monitor or the
/// primary display. Failed geometry stays hidden: the parked selector starts
/// at 1×1 and must never show until it covers a real monitor.
///
/// The chosen rectangle is remembered so `reassert_overlay_geometry` can put it
/// back after the OS has second thoughts about the size.
fn cover_cursor_monitor(window: &tauri::WebviewWindow) -> Result<MonitorRect, String> {
    let monitors = window.available_monitors().unwrap_or_default();

    // Half-open containment, matching the bounds test `capture_region` uses:
    // the pixel at a monitor's right edge belongs to the next monitor.
    let target = global_cursor(window.app_handle())
        .and_then(|(cursor_x, cursor_y)| monitors.into_iter().find(|monitor| {
            let position = monitor.position();
            let size = monitor.size();
            screenshot::rect_holds_cursor(
                MonitorRect {
                    x: position.x,
                    y: position.y,
                    width: size.width,
                    height: size.height,
                    is_primary: false,
                },
                cursor_x,
                cursor_y,
            )
        }))
        .or_else(|| window.current_monitor().ok().flatten())
        .or_else(|| window.primary_monitor().ok().flatten());

    let monitor = target.ok_or_else(|| "No monitor available for the region selector".to_string())?;
    let pos = monitor.position();
    let size = monitor.size();
    let rect = MonitorRect {
        x: pos.x,
        y: pos.y,
        width: size.width,
        height: size.height,
        is_primary: false,
    };
    if let Ok(mut remembered) = LAST_OVERLAY_RECT.lock() {
        *remembered = Some(rect);
    }
    // The rectangle was just derived from the cursor, so nothing is owed for
    // it. Clearing here rather than leaving a stale flag to spend on this
    // write avoids a redundant second resize; a DPI change later re-raises it.
    OVERLAY_SIZE_UNCONFIRMED.store(false, Ordering::SeqCst);
    apply_overlay_rect(window, rect)
        .map_err(|err| format!("Failed to size region selector to its monitor: {err}"))?;
    Ok(rect)
}

/// The rectangle the region selector was last asked to cover.
///
/// Kept so a later `ScaleFactorChanged` can restore it exactly; see
/// `reassert_overlay_geometry` for why "set it once" is not enough.
///
/// A `Mutex` rather than one of the process atomics in `global_state.rs`: this
/// is written by an async command (which runs off the main thread) and read by
/// the window-event handler (which runs on it), but only once per screenshot —
/// nothing here is hot-path state, so the lock costs nothing that matters.
static LAST_OVERLAY_RECT: Mutex<Option<MonitorRect>> = Mutex::new(None);

/// Whether the overlay's size still owes a correction after a DPI change.
///
/// Raised by `ScaleFactorChanged` and spent by the next `Resized`, which is the
/// first point at which the size is known to have settled. An atomic rather
/// than part of `LAST_OVERLAY_RECT` because it is a one-shot token, not data
/// anyone reads back.
static OVERLAY_SIZE_UNCONFIRMED: AtomicBool = AtomicBool::new(false);

/// Move the selector onto `rect` in physical pixels.
///
/// Size before position on purpose: on Windows, resizing a window that hangs
/// off the right edge gets clamped back into the work area, which would leave
/// it short by however far it stuck out.
fn apply_overlay_rect(window: &tauri::WebviewWindow, rect: MonitorRect) -> tauri::Result<()> {
    window.set_size(tauri::Size::Physical(tauri::PhysicalSize {
        width: rect.width,
        height: rect.height,
    }))?;
    window.set_position(tauri::Position::Physical(tauri::PhysicalPosition {
        x: rect.x,
        y: rect.y,
    }))
}

/// Put the region selector back on the rectangle it was last asked to cover.
///
/// Called when the selector's scale factor changes. Setting the size and then
/// the position is *not* enough on its own, and this is the reason:
///
/// Moving a window onto a display with a different scale factor makes Windows
/// post `WM_DPICHANGED`, and tao answers it -- it computes a new size itself
/// and calls `SetWindowPos`. Which size it picks depends on a system
/// accessibility setting: with "show window contents while dragging" on it
/// preserves the *logical* size (so the physical size changes), and with it off
/// it preserves the *physical* one. Below Windows build 22000 it also recomputes
/// the position. Either branch overwrites what `cover_cursor_monitor` just asked
/// for, so on a mixed-DPI desk the mask ends up resized the moment it arrives and
/// stops covering the display -- the exact failure this module exists to fix, one
/// step later.
///
/// **No visibility guard, deliberately.** Guarding on `is_visible()` looks
/// tidier and is wrong: the reopen path sizes the window, positions it, and only
/// then shows it, and tao drains a buffered `ScaleFactorChanged` as soon as the
/// positioning callback returns -- before the `Show` is processed. The correction
/// lands in that gap, reads the window as still hidden, skips, and nothing
/// re-checks afterwards, so the mask comes up at whatever DPI conversion tao
/// chose. The stale-rectangle risk the guard was meant to prevent does not
/// exist: every show goes through `cover_cursor_monitor` first, which recomputes
/// the rectangle from the cursor, so a rectangle applied to a hidden window is
/// always recomputed before anyone can see it.
///
/// Correction still is not timed by hand. Being "a message loop later than the
/// request" holds only for the re-entrant delivery path; a `WM_DPICHANGED` the
/// OS dispatches directly can reach this callback synchronously, with tao's own
/// `SetWindowPos` still to come. So the correction is *owed* rather than done
/// once here: this raises a one-shot flag, and `setup.rs` spends it from
/// `Resized`, which cannot arrive until the size has actually settled. Whichever
/// order the two writers run in, the last one to write is the correct one.
pub fn reassert_overlay_geometry(window: &tauri::Window) {
    if window.label() != REGION_SELECT_LABEL {
        return;
    }
    // Raise it before applying, so the `Resized` our own write produces is
    // still covered by a pending correction rather than being read as
    // "settled, nothing owed".
    OVERLAY_SIZE_UNCONFIRMED.store(true, Ordering::SeqCst);
    apply_remembered_overlay_rect(window);
}

/// Spend a pending correction once the size has actually changed.
///
/// One-shot by construction, which is what makes it safe: it never compares the
/// size against a target and re-arms on mismatch, so there is nothing here that
/// can oscillate. After it runs, the `Resized` caused by its own write finds the
/// flag clear and stops.
pub fn confirm_overlay_size(window: &tauri::Window) {
    if window.label() != REGION_SELECT_LABEL {
        return;
    }
    if !OVERLAY_SIZE_UNCONFIRMED.swap(false, Ordering::SeqCst) {
        return;
    }
    apply_remembered_overlay_rect(window);
}

fn apply_remembered_overlay_rect(window: &tauri::Window) {
    let Some(rect) = LAST_OVERLAY_RECT.lock().ok().and_then(|rect| *rect) else {
        return;
    };
    let Some(overlay) = window.app_handle().get_webview_window(REGION_SELECT_LABEL) else {
        return;
    };
    let _ = apply_overlay_rect(&overlay, rect);
}

struct CaptureAuthority {
    instance: String,
    epoch: u64,
}

impl CaptureAuthority {
    fn from_request(instance: Option<String>, epoch: Option<u64>) -> Result<Option<Self>, String> {
        match (instance, epoch) {
            (None, None) => Ok(None),
            (Some(instance), Some(epoch)) if !instance.is_empty() => Ok(Some(Self { instance, epoch })),
            _ => Err("PrivacyStateUnavailable".into()),
        }
    }

    fn check(expected: Option<&Self>, instance: &str, epoch: u64) -> Result<(), String> {
        if let Some(expected) = expected {
            if expected.instance != instance { return Err("ClipboardHostInstanceChanged".into()); }
            if expected.epoch != epoch { return Err("PrivacyEpochChanged".into()); }
        }
        Ok(())
    }
}

/// Bring the region selector back if the idle destroyer took it away.
///
/// The selector is a fullscreen overlay that holds a whole display's worth of
/// compositor surface, so it is torn down with the main window when the app goes
/// idle and rebuilt here the next time the screenshot hotkey fires. It is
/// rebuilt from `tauri.conf.json` for the same reason the main window is: config
/// drift becomes impossible.
///
/// Async because `build()` hands the window to the event loop and waits for it,
/// which deadlocks if this runs on the main thread.
#[tauri::command]
pub async fn show_region_selector(
    app: AppHandle, expected_host_instance_id: Option<String>, expected_epoch: Option<u64>,
) -> Result<(), String> {
    let expected = CaptureAuthority::from_request(expected_host_instance_id, expected_epoch)?;
    if dzc_platform::runtime::is_native_wayland() {
        return show_portal_region_selector(app, expected.as_ref()).await;
    }
    clear_capture_feedback(&app);
    let _operation = REGION_WINDOW_OPERATION.lock().await;
    let generation = REGION_CAPTURE_GENERATION.load(Ordering::SeqCst);
    let privacy = super::privacy_cmd::get_privacy_status(app.clone()).await?;
    let host_instance = app.state::<crate::app::ipc_host::DesktopHost>().instance()?;
    CaptureAuthority::check(expected.as_ref(), &host_instance, privacy.privacy_epoch)?;
    let embedded = app.state::<crate::app::ipc_host::DesktopHost>().embedded()?.is_some();
    let (ticket, remote_ticket) = if embedded {
        (crate::services::clipboard::generated_capture_ticket(&app).await?, None)
    } else {
        // The authenticated original Host/epoch authorizes the frozen frame.
        // The short-lived upload starts only once the user has selected a crop.
        (None, Some(FrozenCaptureTicket::Remote { instance: host_instance.clone(), epoch: privacy.privacy_epoch }))
    };
    let current = super::privacy_cmd::get_privacy_status(app.clone()).await?;
    if current.privacy_epoch != privacy.privacy_epoch { return Err("PrivacyEpochChanged".into()); }
    if app.state::<crate::app::ipc_host::DesktopHost>().instance()? != host_instance {
        return Err("ClipboardHostInstanceChanged".into());
    }
    tauri::async_runtime::spawn_blocking(move || {
        crate::app::auxiliary_windows::with_window(&app, REGION_SELECT_LABEL, |window, _created| {
            crate::app::auxiliary_windows::record_activity(REGION_SELECT_LABEL);
            if window.is_visible().map_err(|_| "RegionCaptureUnavailable")? {
                if REGION_CAPTURE.lock().map_err(|_| "RegionCaptureUnavailable")?.frame.is_none() {
                    return Err("RegionSelectorStillVisible".into());
                }
                return window.set_focus().map_err(|error| error.to_string());
            }
            let generation = {
                let mut session = REGION_CAPTURE.lock().map_err(|_| "RegionCaptureUnavailable")?;
                check_region_generation(generation)?;
                session.frame = None;
                session.owner = None;
                REGION_CAPTURE_GENERATION.fetch_add(1, Ordering::SeqCst).wrapping_add(1)
            };
            let _ = window.set_focusable(true);
            // Before `show`: sizing a hidden window is free, while doing it after the
            // overlay is on screen would flash the old rectangle first.
            let rect = cover_cursor_monitor(window)?;
            check_region_generation(generation)?;
            crate::infrastructure::capture_visibility::confirm_hidden_selector(window)?;
            let frame = screenshot::freeze_monitor(rect).map_err(|error| error.to_string())?;
            let preview = Arc::new(zeroize::Zeroizing::new(frame.png_bytes().map_err(|error| error.to_string())?));
            // The original local work lease covers screen IO, then only the
            // original ticket remains while the user chooses a rectangle.
            let ticket = match remote_ticket {
                Some(ticket) => Some(ticket),
                None => ticket.map(FrozenCaptureTicket::suspend).transpose()?,
            };
            {
                let mut session = REGION_CAPTURE.lock().map_err(|_| "RegionCaptureUnavailable")?;
                if generation != REGION_CAPTURE_GENERATION.load(Ordering::SeqCst) {
                    return Err("RegionCaptureSessionExpired".into());
                }
                let token = uuid::Uuid::new_v4().to_string();
                session.owner = Some(token.clone());
                session.frame = Some(RegionCapture { token, generation, rect, source: RegionSource::Local { frame, ticket }, preview,
                    host_instance,
                    privacy_epoch: privacy.privacy_epoch, presented: false });
            }
            check_region_generation(generation)?;
            let token = REGION_CAPTURE.lock().map_err(|_| "RegionCaptureUnavailable")?.owner.clone();
            // Decode the frozen frame offscreen. The native presentation command still checks its ticket.
            crate::app::webview_memory::restore_window_memory(window, "region-select-prepare");
            publish_region_session(token, generation);
            Ok(())
        })
    })
    .await
    .map_err(|err| format!("Region selector worker failed: {err}"))?
}

/// Park the region selector after a cancel.
///
/// Lower its memory target immediately, retaining the webview for another use
/// within the configured idle timeout. Safe to call when no selector exists.
#[tauri::command]
pub async fn hide_region_select(app: AppHandle, window: tauri::WebviewWindow, session_token: String) -> Result<(), String> {
    if window.label() != REGION_SELECT_LABEL { return Err("RegionCaptureWindowRequired".into()); }
    let _operation = REGION_WINDOW_OPERATION.lock().await;
    tauri::async_runtime::spawn_blocking(move || {
        {
            let session = REGION_CAPTURE.lock().map_err(|_| "RegionCaptureUnavailable")?;
            // Keep ownership metadata after consuming the RAM frame. State
            // validation and native hide share the same window operation.
            if session.owner.as_deref() != Some(session_token.as_str()) { return Ok(()); }
        }
        park_selector_window(&app)?;
        let generation = {
            let mut session = REGION_CAPTURE.lock().map_err(|_| "RegionCaptureUnavailable")?;
            if !clear_region_slot(&mut session, Some(&session_token)) { return Ok(()); }
            REGION_CAPTURE_GENERATION.fetch_add(1, Ordering::SeqCst);
            REGION_CAPTURE_GENERATION.load(Ordering::SeqCst)
        };
        publish_region_session(None, generation);
        Ok(())
    }).await.map_err(|error| error.to_string())?
}

async fn begin_host_screen(client: &mut dzc_host::Client, cursor: Option<(i32, i32)>) -> Result<dzc_host::wire::ScreenImage, String> {
    use dzc_host::wire::*;
    let state = &client.hello.state;
    client.call(Method::DesktopScreenBegin, ScreenBeginParams {
        service_instance_id: state.service_instance_id.clone(), expected_epoch: state.privacy_epoch,
        cursor: cursor.map(|(x, y)| ScreenPoint { x, y }),
        portal: dzc_platform::runtime::is_native_wayland().then_some(true),
    }, "ScreenImage").await.map_err(|error| error.to_string())
}

async fn read_host_screen(client: &mut dzc_host::Client, image: &dzc_host::wire::ScreenImage) -> Result<zeroize::Zeroizing<Vec<u8>>, String> {
    use dzc_host::wire::*;
    let state = client.hello.state.clone();
    if image.png_bytes == 0 || image.png_bytes > 160 * 1024 * 1024 { return Err("InvalidScreenshotSize".into()); }
    let mut png = zeroize::Zeroizing::new(Vec::with_capacity(image.png_bytes as usize));
    while png.len() < image.png_bytes as usize {
        let chunk: ScreenChunk = client.call(Method::DesktopScreenRead, ScreenReadParams {
            service_instance_id: state.service_instance_id.clone(), expected_epoch: state.privacy_epoch,
            token: image.token.clone(), offset: png.len() as u32,
        }, "ScreenChunk").await.map_err(|error| error.to_string())?;
        let bytes = zeroize::Zeroizing::new(general_purpose::STANDARD.decode(chunk.data_base64).map_err(|_| "InvalidScreenshotChunk")?);
        let next = png.len() + bytes.len();
        if bytes.is_empty() || next != chunk.next_offset as usize || next > image.png_bytes as usize
            || chunk.finished != (next == image.png_bytes as usize) { return Err("InvalidScreenshotChunk".into()); }
        png.extend_from_slice(&bytes);
    }
    Ok(png)
}

async fn finish_host_screen(
    client: &mut dzc_host::Client, image: dzc_host::wire::ScreenImage, delivery: ScreenDelivery,
) -> Result<Option<String>, String> {
    use dzc_host::wire::*;
    let state = &client.hello.state;
    let request = ScreenSessionParams {
        service_instance_id: state.service_instance_id.clone(), expected_epoch: state.privacy_epoch,
        token: image.token, preview: matches!(delivery, ScreenDelivery::Copy { preview: true }).then_some(true),
    };
    match delivery {
        ScreenDelivery::Copy { .. } => {
            let result: ScreenFinishResult = client.call(Method::DesktopScreenFinish, request, "ScreenFinishResult")
                .await.map_err(|error| error.to_string())?;
            if !result.copied { return Err("ScreenshotCopyFailed".into()); }
            Ok(result.preview_png_base64)
        }
        ScreenDelivery::SaveToHistory => {
            let result: OperationResult = client.call(Method::DesktopScreenSave, request, "OperationResult")
                .await.map_err(|error| error.to_string())?;
            if !result.performed { return Err("ScreenshotHistoryNotSaved".into()); }
            Ok(None)
        }
    }
}

async fn capture_host_display(
    client: &mut dzc_host::Client, cursor: Option<(i32, i32)>, delivery: ScreenDelivery,
) -> Result<Option<String>, String> {
    let image = begin_host_screen(client, cursor).await?;
    finish_host_screen(client, image, delivery).await
}

async fn show_portal_region_selector(app: AppHandle, expected: Option<&CaptureAuthority>) -> Result<(), String> {
    if !app.state::<crate::app_state::SettingsState>().screenshot_enabled.load(Ordering::Acquire) {
        return Err("ScreenshotUnavailable".into());
    }
    let _operation = REGION_WINDOW_OPERATION.try_lock().map_err(|_| "RegionCaptureBusy")?;
    if let Some(window) = app.get_webview_window(REGION_SELECT_LABEL) {
        if window.is_visible().map_err(|_| "RegionCaptureUnavailable")? {
            return window.set_focus().map_err(|error| error.to_string());
        }
    }
    let host = app.state::<crate::app::ipc_host::DesktopHost>();
    // Initial Host publication invalidates old capture generations.
    host.wait_for_startup().await?;
    let generation = clear_region_capture();
    let Some((mut client, delivery)) = host.screen_client(true).await? else {
        return Err("WaylandScreenshotPortalUnavailable".into());
    };
    let state = &client.hello.state;
    CaptureAuthority::check(expected, &state.service_instance_id, state.privacy_epoch)?;
    let image = begin_host_screen(&mut client, None).await?;
    let preview = Arc::new(read_host_screen(&mut client, &image).await?);
    let state = &client.hello.state;
    let host_instance = state.service_instance_id.clone();
    let privacy_epoch = state.privacy_epoch;
    if super::privacy_cmd::get_privacy_status(app.clone()).await?.privacy_epoch != privacy_epoch {
        return Err("PrivacyEpochChanged".into());
    }
    if host.instance()? != host_instance {
        return Err("ClipboardHostInstanceChanged".into());
    }
    let rect = MonitorRect { x: image.x, y: image.y, width: image.width, height: image.height, is_primary: true };
    tauri::async_runtime::spawn_blocking(move || {
        crate::app::auxiliary_windows::with_window(&app, REGION_SELECT_LABEL, |window, created| {
            check_region_generation(generation)?;
            #[cfg(target_os = "linux")]
            if created {
                let selector = window.clone();
                window.run_on_main_thread(move || {
                    crate::infrastructure::linux_api::layer_panel::LayerPanel::bind_region_selector_stack(&selector);
                }).map_err(|error| error.to_string())?;
            }
            #[cfg(not(target_os = "linux"))]
            let _ = created;
            crate::infrastructure::capture_visibility::confirm_hidden_selector(window)?;
            // Size the hidden WebView to an output before asking for
            // fullscreen. GTK otherwise maps its parked minimum first.
            let monitor = app.get_webview_window("main")
                .and_then(|main| main.current_monitor().ok().flatten())
                .or_else(|| window.primary_monitor().ok().flatten())
                .or_else(|| window.available_monitors().ok()?.into_iter().next())
                .ok_or("RegionCaptureUnavailable")?;
            window.set_size(*monitor.size()).map_err(|error| error.to_string())?;
            let _ = window.set_focusable(true);
            crate::app::auxiliary_windows::record_activity(REGION_SELECT_LABEL);
            let token = uuid::Uuid::new_v4().to_string();
            {
                let mut slot = REGION_CAPTURE.lock().map_err(|_| "RegionCaptureUnavailable")?;
                check_region_generation(generation)?;
                slot.owner = Some(token.clone());
                slot.frame = Some(RegionCapture {
                    token: token.clone(), generation, rect, preview, host_instance, privacy_epoch, presented: false,
                    source: RegionSource::Portal { client, image, delivery },
                });
            }
            crate::app::webview_memory::restore_window_memory(window, "region-select-prepare");
            publish_region_session(Some(token), generation);
            Ok(())
        })
    }).await.map_err(|error| error.to_string())?
}

async fn crop_portal_frame(
    mut client: dzc_host::Client, source: dzc_host::wire::ScreenImage, rect: MonitorRect, generation: u64, delivery: ScreenDelivery,
) -> Result<(), String> {
    use dzc_host::wire::*;
    let state = &client.hello.state;
    let image: ScreenImage = client.call(Method::DesktopScreenCrop, ScreenCropParams {
        service_instance_id: state.service_instance_id.clone(), expected_epoch: state.privacy_epoch,
        token: source.token, x: rect.x, y: rect.y, width: rect.width, height: rect.height,
    }, "ScreenImage").await.map_err(|error| error.to_string())?;
    check_region_generation(generation)?;
    let delivery = match delivery {
        ScreenDelivery::Copy { .. } => ScreenDelivery::Copy { preview: false },
        ScreenDelivery::SaveToHistory => ScreenDelivery::SaveToHistory,
    };
    finish_host_screen(&mut client, image, delivery).await.map(|_| ())
}

/// Capture the display the cursor is on as a PNG and broadcast a toast.
///
/// This is the second half of a feature whose first half already existed:
/// `ROADMAP.md` 5.1 planned both `capture_screen()` and `capture_region()` plus
/// a `screenshot.full_capture` label, and the backend half was built while the
/// UI entry was never surfaced. Without it, grabbing a whole display means
/// pressing the region hotkey and dragging a rectangle the size of the screen.
///
/// The cursor picks the display, matching `cover_cursor_monitor`. Capturing the
/// primary instead would put a screenshot of the wrong monitor in the clipboard
/// whenever the button was pressed from the settings page, which is the one
/// place the main window is guaranteed to be on screen.
#[tauri::command]
pub async fn capture_full_screen(
    app: AppHandle, expected_host_instance_id: Option<String>, expected_epoch: Option<u64>,
) -> Result<(), String> {
    let expected = CaptureAuthority::from_request(expected_host_instance_id, expected_epoch)?;
    let native_wayland = dzc_platform::runtime::is_native_wayland();
    let cursor = if native_wayland { None } else { global_cursor(&app) };
    let host = app.state::<crate::app::ipc_host::DesktopHost>();
    let feedback_generation = clear_capture_feedback(&app);
    #[cfg(target_os = "linux")]
    let feedback_options = capture_feedback_options(&app, native_wayland).await;
    #[cfg(not(target_os = "linux"))]
    let feedback_options = Some(FeedbackOptions::default());
    let mut saved_to_history = false;
    let preview = if let Some((mut client, delivery)) = host.screen_client(false).await? {
        let state = &client.hello.state;
        CaptureAuthority::check(expected.as_ref(), &state.service_instance_id, state.privacy_epoch)?;
        saved_to_history = matches!(delivery, ScreenDelivery::SaveToHistory);
        let delivery = match delivery {
            ScreenDelivery::Copy { preview } => ScreenDelivery::Copy { preview: preview && feedback_options.is_some() },
            ScreenDelivery::SaveToHistory => ScreenDelivery::SaveToHistory,
        };
        capture_host_display(&mut client, cursor, delivery).await?
    } else {
        if native_wayland {
            return Err("WaylandScreenshotPortalUnavailable".into());
        }
        // Earlier compatible services accept generated uploads but cannot acquire a display.
        if expected.is_some() {
            let current = super::privacy_cmd::get_privacy_status(app.clone()).await?;
            CaptureAuthority::check(expected.as_ref(), &host.instance()?, current.privacy_epoch)?;
        }
        let ticket = crate::services::clipboard::generated_capture_ticket(&app).await?;
        let result = screenshot::capture_full_screen(cursor).map_err(|error| error.to_string())?;
        save_screenshot_to_history(&app, &result, ticket).await?;
        if expected.is_some() {
            let current = super::privacy_cmd::get_privacy_status(app.clone()).await?;
            CaptureAuthority::check(expected.as_ref(), &host.instance()?, current.privacy_epoch)?;
        }
        copy_screenshot_to_clipboard(&result)?;
        None
    };
    if let Some(options) = feedback_options.filter(|_| !native_wayland || preview.is_some()) {
        let feedback_app = app.clone();
        tauri::async_runtime::spawn_blocking(move || {
            show_capture_feedback(&feedback_app, cursor, feedback_generation, preview, options);
        });
    }
    let key = if saved_to_history {
        host.refresh_embedded_history();
        "screenshot_saved"
    } else {
        "screenshot_captured"
    };
    let _ = app.emit(EVENT_TOAST, key);
    Ok(())
}

/// Capture a rectangular region at absolute screen coordinates `(x, y)` with
/// size `(width, height)`. Out-of-bounds or zero-sized regions surface as a
/// `ScreenshotError::RegionOutOfBounds` string so the frontend can react.
#[tauri::command]
pub async fn capture_region(
    session_token: String,
    x: i32,
    y: i32,
    width: u32,
    height: u32,
    app: AppHandle,
    window: tauri::WebviewWindow,
) -> Result<(), String> {
    if window.label() != REGION_SELECT_LABEL { return Err("RegionCaptureWindowRequired".into()); }
    let operation = REGION_WINDOW_OPERATION.lock().await;
    {
        let current = REGION_CAPTURE.lock().map_err(|_| "RegionCaptureUnavailable")?;
        if current.owner.as_deref() != Some(session_token.as_str()) || current.frame.as_ref().is_none_or(|frame| frame.token != session_token) {
            return Err("RegionCaptureSessionExpired".into());
        }
    }
    window.hide().map_err(|error| error.to_string())?;
    crate::infrastructure::capture_visibility::confirm_hidden_selector(&window)?;
    let _ = window.set_focusable(false);
    let session = {
        let mut current = REGION_CAPTURE.lock().map_err(|_| "RegionCaptureUnavailable")?;
        take_region_capture(&mut current.frame, &session_token)?
    };
    publish_region_session(None, session.generation);
    drop(operation);
    crate::app::auxiliary_windows::record_activity(REGION_SELECT_LABEL);
    let current = super::privacy_cmd::get_privacy_status(app.clone()).await?;
    check_region_generation(session.generation)?;
    if current.privacy_epoch != session.privacy_epoch { return Err("PrivacyEpochChanged".into()); }
    if app.state::<crate::app::ipc_host::DesktopHost>().instance()? != session.host_instance {
        return Err("ClipboardHostInstanceChanged".into());
    }
    drop(session.preview);
    match session.source {
        RegionSource::Portal { client, image, delivery } => {
            let rect = MonitorRect { x, y, width, height, is_primary: session.rect.is_primary };
            crop_portal_frame(client, image, rect, session.generation, delivery).await?;
            if matches!(delivery, ScreenDelivery::SaveToHistory) {
                app.state::<crate::app::ipc_host::DesktopHost>().refresh_embedded_history();
                let _ = app.emit(EVENT_TOAST, "screenshot_saved");
            }
            Ok(())
        }
        RegionSource::Local { frame, ticket } => {
            let result = frame.crop(x, y, width, height).map_err(|error| error.to_string())?;
            drop(frame);
            let ticket = match ticket { Some(ticket) => ticket.resume(&app).await?, None => None };
            check_region_generation(session.generation)?;
            save_screenshot_to_history(&app, &result, ticket).await?;
            check_region_generation(session.generation)?;
            copy_screenshot_to_clipboard(&result)?;
            Ok(())
        }
    }
}

fn copy_screenshot_to_clipboard(result: &ScreenshotResult) -> Result<(), String> {
    let width = result.width;
    let height = result.height;
    let byte_len = result.png_bytes.len();

    if let Err(e) = clipboard_ops::copy_image_bytes_to_system_clipboard(result.png_bytes.clone()) {
        crate::error!(
            "[screenshot] Failed to copy screenshot to clipboard ({}x{}, {} bytes): {}",
            width,
            height,
            byte_len,
            e
        );
        return Err(e.to_string());
    }
    Ok(())
}

fn screenshot_data_url(result: &ScreenshotResult) -> String {
    format!(
        "data:image/png;base64,{}",
        general_purpose::STANDARD.encode(&result.png_bytes)
    )
}

async fn save_screenshot_to_history(app: &AppHandle, result: &ScreenshotResult, ticket: Option<crate::services::clipboard::GeneratedCaptureTicket>) -> Result<bool, String> {
    process_new_entry(
        app,
        ClipboardData::Image {
            data_url: screenshot_data_url(result),
        },
        Some("DezirClip Screenshot".to_string()),
        None,
        ticket,
    ).await
}

#[cfg(test)]
mod tests {
    use super::*;
    fn screenshot_smoke_enabled() -> bool { std::env::var_os("DEZIRCLIP_RUN_SCREENSHOT_SMOKE_TESTS").is_some() }

    const PNG_MAGIC: [u8; 4] = [0x89, b'P', b'N', b'G'];

    fn frozen_session(token: &str) -> RegionCapture {
        let rect = MonitorRect { x: -1, y: 0, width: 1, height: 1, is_primary: false };
        RegionCapture { token: token.into(), generation: 0, rect,
            source: RegionSource::Local { frame: FrozenScreenFrame::from_pixels(rect, image::RgbaImage::new(1, 1)).unwrap(), ticket: None },
            preview: Arc::new(zeroize::Zeroizing::new(Vec::new())),
            host_instance: "synthetic-host".into(), privacy_epoch: 7, presented: false }
    }

    #[test]
    fn settings_capture_rejects_another_host_at_the_same_epoch() {
        let expected = CaptureAuthority::from_request(Some("original".into()), Some(7)).unwrap();
        assert_eq!(CaptureAuthority::check(expected.as_ref(), "replacement", 7).unwrap_err(), "ClipboardHostInstanceChanged");
        assert_eq!(CaptureAuthority::check(expected.as_ref(), "original", 8).unwrap_err(), "PrivacyEpochChanged");
        assert!(CaptureAuthority::check(expected.as_ref(), "original", 7).is_ok());
        assert!(CaptureAuthority::from_request(None, Some(7)).is_err());
    }

    #[test]
    fn frozen_presentation_requires_the_same_owner_generation_and_retained_frame() {
        let mut slot = RegionCaptureSlot { frame: Some(frozen_session("new-session")), owner: Some("new-session".into()) };
        let session = region_presentation_authority(&slot, "new-session", 0).unwrap();
        assert!(!session.presented);
        assert_eq!(session.privacy_epoch, 7);
        assert_eq!(session.host_instance, "synthetic-host");
        assert!(region_presentation_authority(&slot, "old-session", 0).is_err());
        assert!(region_presentation_authority(&slot, "new-session", 1).is_err());
        slot.owner = Some("different-owner".into());
        assert!(region_presentation_authority(&slot, "new-session", 0).is_err());
        slot.owner = Some("new-session".into());
        slot.frame = None;
        assert!(region_presentation_authority(&slot, "new-session", 0).is_err());
    }

    #[test]
    fn frozen_session_stale_token_cannot_consume_a_new_frame_and_replay_is_rejected() {
        let mut session = Some(frozen_session("new-session"));
        assert!(take_region_capture(&mut session, "old-session").is_err());
        assert_eq!(session.as_ref().unwrap().token, "new-session");
        assert_eq!(take_region_capture(&mut session, "new-session").unwrap().privacy_epoch, 7);
        assert!(session.is_none());
        assert!(take_region_capture(&mut session, "new-session").is_err());
    }

    #[test]
    fn frozen_session_cancel_discards_pixels_instead_of_creating_another_capture() {
        let mut session = Some(frozen_session("cancelled-session"));
        drop(session.take());
        assert!(take_region_capture(&mut session, "cancelled-session").is_err());
    }

    #[test]
    fn frozen_session_old_completion_cannot_park_a_new_frame_or_preparation() {
        let mut session = RegionCaptureSlot { frame: None, owner: None };
        assert!(!clear_region_slot(&mut session, Some("completed-A")));
        session.frame = Some(frozen_session("new-B"));
        session.owner = Some("new-B".into());
        assert!(!clear_region_slot(&mut session, Some("completed-A")));
        assert_eq!(session.frame.as_ref().unwrap().token, "new-B");
        drop(take_region_capture(&mut session.frame, "new-B").unwrap());
        assert!(clear_region_slot(&mut session, Some("new-B")));
        assert!(session.owner.is_none());
    }

    #[test]
    fn test_capture_full_screen_returns_png() {
        if !screenshot_smoke_enabled() {
            return;
        }

        match screenshot::capture_full_screen(None) {
            Ok(result) => {
                assert!(result.png_bytes.len() >= PNG_MAGIC.len());
                assert_eq!(
                    &result.png_bytes[..PNG_MAGIC.len()],
                    &PNG_MAGIC,
                    "capture_full_screen output must start with PNG magic bytes"
                );
            }
            Err(_) => {
                // Headless CI: the service tolerates a missing display.
            }
        }
    }

    #[test]
    fn test_capture_region_validates_bounds() {
        let err = screenshot::capture_region(i32::MIN, i32::MIN, 100, 100)
            .err()
            .expect("coordinates outside every monitor must surface RegionOutOfBounds");
        let msg = err.to_string();
        assert!(
            msg.contains("outside monitor bounds") || msg.contains("No monitor"),
            "out-of-bounds error string must be user-facing, got: {msg}"
        );
        assert!(
            !msg.contains("xcap"),
            "error message must not leak internal xcap wording, got: {msg}"
        );

        let zero = screenshot::capture_region(0, 0, 0, 0)
            .err()
            .expect("zero-sized region must surface RegionOutOfBounds");
        assert!(!zero.to_string().is_empty(), "error must be non-empty");
    }

    #[test]
    fn test_screenshot_data_url_wraps_png_bytes() {
        let result = ScreenshotResult {
            width: 1,
            height: 1,
            png_bytes: PNG_MAGIC.to_vec(),
        };

        assert_eq!(
            screenshot_data_url(&result),
            "data:image/png;base64,iVBORw=="
        );
    }

    #[test]
    fn test_screenshot_round_trip_persists_to_clipboard() {
        if !screenshot_smoke_enabled() {
            return;
        }

        let result = match screenshot::capture_full_screen(None) {
            Ok(r) => r,
            Err(_) => return,
        };

        let write = clipboard_ops::copy_image_bytes_to_system_clipboard(result.png_bytes.clone());
        if write.is_err() {
            return;
        }

        #[cfg(target_os = "linux")]
        {
            use std::time::Duration;
            let rt = match tokio::runtime::Runtime::new() {
                Ok(rt) => rt,
                Err(_) => return,
            };
            let verified = rt.block_on(async {
                for delay_ms in [50u64, 100, 200] {
                    tokio::time::sleep(Duration::from_millis(delay_ms)).await;
                    if let Some(image) =
                        crate::infrastructure::linux_api::clipboard::get_clipboard_image()
                    {
                        assert_eq!(image.width, result.width as usize);
                        assert_eq!(image.height, result.height as usize);
                        return true;
                    }
                }
                false
            });
            assert!(
                verified,
                "screenshot bytes must persist in clipboard within retry window"
            );
        }
    }

}
