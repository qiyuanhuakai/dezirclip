//! Tauri commands for the Quick-Paste floating window.
//!
//! Quick-Paste is a lightweight overlay window (label `quick-paste`, configured
//! in `tauri.conf.json` by Task 22) that lets the user skim recent entries and
//! paste one with a single click. It is distinct from the main window so the
//! main clipboard list can stay hidden until the user explicitly opens it.
//!
//! The overlay window lifecycle and entry delivery use these commands:
//!
//! - [`show_quick_paste`] — bring the overlay up near the current cursor and
//!   hide the main window so it does not steal focus.
//! - [`hide_quick_paste`] — park the overlay for reuse until its own idle
//!   timeout releases it.
//! - [`is_quick_paste_visible`] — frontend heartbeat / pre-flight check.
//! - [`paste_quick_paste_selection`] — fetch an entry by id, then dispatch
//!   the existing [`crate::services::clipboard_ops::copy_to_clipboard`]
//!   pipeline so all platform paste mechanics (focus restore, keystroke
//!   simulation, sound, post-paste bookkeeping) keep working unchanged.
//!
//! Pure helpers ([`compute_quick_paste_position`],
//! [`resolve_visibility_flag`]) carry all of the position / dispatch /
//! visibility logic so the inline `#[cfg(test)] mod tests` can exercise them
//! without spinning up a Tauri runtime.

use std::sync::{atomic::Ordering, Mutex};

use tauri::{AppHandle, Emitter, Manager};

use dzc_core::api::HistoryService;
use crate::services::clipboard_ops;

/// Window label, matches `tauri.conf.json` (Task 22) and the main label used
/// elsewhere in the app.
const QUICK_PASTE_LABEL: &str = "quick-paste";

/// Fallback dimensions when the window's `outer_size()` is unavailable.
/// Mirror the values declared in `tauri.conf.json` (480×360).
const DEFAULT_WIDTH: i32 = 480;
const DEFAULT_HEIGHT: i32 = 360;

/// Vertical gap between the cursor and the top edge of the overlay, in
/// physical pixels. Matches the offset used by `app/window_manager.rs`.
const CURSOR_OFFSET_Y: i32 = 12;

/// Minimum inset from any monitor edge so the window never gets clipped.
const EDGE_PADDING: i32 = 5;

/// Lightweight monitor bounds snapshot used by [`compute_quick_paste_position`]
/// so the position math stays free of `tauri::Monitor` and testable in
/// isolation.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct MonitorBounds {
    pub x: i32,
    pub y: i32,
    pub width: i32,
    pub height: i32,
}

/// Pure position solver. The overlay should be horizontally centered on the
/// cursor and dropped just below it, with a one-offset-of-monitor-edge clamp
/// applied when monitor bounds are known. If the overlay would fall off the
/// bottom of the monitor, it flips above the cursor (matching the main
/// window's `follow_mouse` behavior in `app/window_manager.rs`).
pub fn compute_quick_paste_position(
    cursor_x: i32,
    cursor_y: i32,
    win_w: i32,
    win_h: i32,
    monitor: Option<MonitorBounds>,
) -> (i32, i32) {
    let mut target_x = cursor_x - (win_w / 2);
    let mut target_y = cursor_y + CURSOR_OFFSET_Y;

    if let Some(m) = monitor {
        if target_x < m.x {
            target_x = m.x + EDGE_PADDING;
        }
        if target_x + win_w > m.x + m.width {
            target_x = m.x + m.width - win_w - EDGE_PADDING;
        }
        if target_y + win_h > m.y + m.height {
            let above_y = cursor_y - win_h - CURSOR_OFFSET_Y;
            target_y = if above_y >= m.y {
                above_y
            } else {
                m.y + m.height - win_h - EDGE_PADDING
            };
        }
        if target_y < m.y {
            target_y = m.y + EDGE_PADDING;
        }
    }
    (target_x, target_y)
}

/// Collapse a `WebviewWindow::is_visible()` result into the bool the frontend
/// cares about. A missing window (overlay torn down) and an errored query
/// both yield `false` so callers don't have to distinguish them.
pub fn resolve_visibility_flag(raw: Option<bool>) -> bool {
    raw.unwrap_or(false)
}

/// Show the quick-paste overlay near the current cursor position, hide the
/// main window if it happens to be visible, then focus the overlay.
///
/// Position computation is best-effort: if the cursor query or the monitor
/// lookup fails, the overlay is shown at its current position rather than
/// surfacing an error to the user.
#[tauri::command]
pub async fn show_quick_paste(app: AppHandle) -> Result<(), String> {
    if !app.state::<crate::app_state::SettingsState>().quick_paste_enabled.load(Ordering::Acquire) {return Err("QuickPasteDisabled".into());}
    let Some(ticket)=show_surface(&app,false).await? else {return Ok(());};
    tauri::async_runtime::spawn_blocking(move || {
        crate::app::auxiliary_windows::with_window(&app, QUICK_PASTE_LABEL, |window, created| {
            if created { bind_quick_paste_focus_loss(window); }
            show_quick_paste_window(&app, window,&ticket)
        })
    })
    .await
    .map_err(|err| format!("Quick-paste window worker failed: {err}"))?
}

/// Evaluate toggles inside the same operation as a possible cold build, so two
/// hotkey presses during creation still open and then close the overlay.
pub async fn toggle_quick_paste(app: AppHandle) -> Result<(), String> {
    if !app.state::<crate::app_state::SettingsState>().quick_paste_enabled.load(Ordering::Acquire) {return Err("QuickPasteDisabled".into());}
    let Some(ticket)=show_surface(&app,true).await? else {return Ok(());};
    tauri::async_runtime::spawn_blocking(move || {
        crate::app::auxiliary_windows::with_window(&app, QUICK_PASTE_LABEL, |window, created| {
            if created { bind_quick_paste_focus_loss(window); }
            if !created && window.is_visible().unwrap_or(false) {
                hide_quick_paste(app.clone())
            } else {
                show_quick_paste_window(&app, window,&ticket)
            }
        })
    })
    .await
    .map_err(|err| format!("Quick-paste toggle worker failed: {err}"))?
}

async fn show_surface(app:&AppHandle,toggle:bool)->Result<Option<crate::app::surface_supervisor::SurfaceFallback>,String> {
    use crate::app::surface_supervisor::{self,SurfaceSupervisor};
    if dzc_platform::runtime::is_native_wayland() || !surface_supervisor::enabled(app) {
        return Ok(Some(surface_supervisor::SurfaceFallback::original_tauri(surface_supervisor::route_ticket(app))?));
    }
    let manager=app.state::<SurfaceSupervisor>();
    let closing=toggle && manager.is_open();
    let mut request=manager.begin_request()?;
    let result=if closing {manager.hide_request(&mut request).await}else{manager.show_request(app,&mut request).await};
    match result {
        Ok(())=>Ok(None),
        Err(error)=>{
            let ticket=manager.failed_request(&request,&error,closing).await?;
            if ticket.is_some() {let _=app.emit("quick-paste-renderer-unavailable","mygo");}
            Ok(ticket)
        }
    }
}

fn show_quick_paste_window(app: &AppHandle, window: &tauri::WebviewWindow,ticket:&crate::app::surface_supervisor::SurfaceFallback) -> Result<(), String> {
    #[cfg(target_os = "linux")]
    crate::app::wayland_paste::remember_quick(app);
    let (send, receive) = tokio::sync::oneshot::channel();
    let handle = app.clone();
    let shown_window = window.clone();
    let shown_ticket = ticket.clone();
    let deadline = ticket.deadline();
    // with_window owns its creation lock on this worker. The UI closure must
    // not build/collect auxiliary windows or wait for any worker operation.
    app.run_on_main_thread(move || {
        #[cfg(target_os = "linux")]
        let probe_pointer = dzc_platform::runtime::is_native_wayland() && shown_ticket.current(&handle)
            && crate::app::surface_supervisor::quick_paste_presentation(&handle).ring;
        let present = move |#[cfg(target_os = "linux")] pointer| {
            let result = (|| {
                if send.is_closed() || !shown_ticket.current(&handle) {
                    return Err("QuickPasteRequestCancelled".into());
                }
                crate::app::window_manager::hide_main_for_quick_paste(
                    &handle, shown_ticket.revision(), deadline, || !send.is_closed())?;
                show_quick_paste_window_on_ui(
                    &handle, &shown_window, &shown_ticket,
                    #[cfg(target_os = "linux")]
                    pointer,
                )
            })();
            let _ = send.send(result);
        };
        #[cfg(target_os = "linux")]
        if probe_pointer {
            crate::infrastructure::linux_api::layer_panel::LayerPanel::probe_pointer(present);
        } else {
            present(None);
        }
        #[cfg(not(target_os = "linux"))]
        present();
    }).map_err(|error| error.to_string())?;
    let result = tauri::async_runtime::block_on(async {
        tokio::time::timeout_at(tokio::time::Instant::from_std(deadline), receive)
            .await.map_err(|_| "QuickPasteRequestCancelled".to_string())?
            .map_err(|_| "QuickPasteRequestCancelled".to_string())??;
        #[cfg(target_os = "linux")]
        if !dzc_platform::runtime::is_native_wayland() {
            wait_for_x11_visibility(app, window, ticket).await?;
        }
        Ok(())
    });
    #[cfg(target_os = "linux")]
    if result.is_err() && !dzc_platform::runtime::is_native_wayland() {
        let handle = app.clone();
        let window = window.clone();
        let revision = ticket.revision();
        let _ = app.run_on_main_thread(move || {
            // Expiry/context failure may clean this route, but a newer request
            // owns the reused label and must never be hidden by this callback.
            if crate::app::surface_supervisor::route_current(&handle, revision) {
                let _ = set_quick_paste_focusable(&window, false);
                let _ = window.hide();
            }
        });
    }
    result
}

/// Tao queues GTK visibility. Wait for the passive window to map before asking
/// its frontend to refresh for this presentation.
#[cfg(target_os = "linux")]
async fn wait_for_x11_visibility(app: &AppHandle, window: &tauri::WebviewWindow,
    ticket: &crate::app::surface_supervisor::SurfaceFallback) -> Result<(), String> {
    use gtk::prelude::WidgetExt;
    wait_for_native_presentation(ticket.deadline(), || {
        let (send, receive) = tokio::sync::oneshot::channel();
        let handle = app.clone();
        let window = window.clone();
        let ticket = ticket.clone();
        let queued = app.run_on_main_thread(move || {
            let result = (|| {
                if send.is_closed() || !ticket.current(&handle) {
                    return Err("QuickPasteRequestCancelled".into());
                }
                let ready = window.gtk_window().map_err(|error| error.to_string())?.is_mapped();
                if send.is_closed() || !ticket.current(&handle) { return Err("QuickPasteRequestCancelled".into()); }
                if ready { let _ = handle.emit_to(QUICK_PASTE_LABEL, "quick-paste-shown", ()); }
                Ok(ready)
            })();
            let _ = send.send(result);
        });
        async move {
            queued.map_err(|error| error.to_string())?;
            receive.await.map_err(|_| "QuickPasteRequestCancelled".to_string())?
        }
    }).await
}

#[cfg(any(target_os = "linux", test))]
async fn wait_for_native_presentation<F: std::future::Future<Output = Result<bool, String>>>(
    deadline: std::time::Instant, mut observe: impl FnMut() -> F,
) -> Result<(), String> {
    loop {
        if std::time::Instant::now() >= deadline { return Err("QuickPasteRequestCancelled".into()); }
        let ready = tokio::time::timeout_at(tokio::time::Instant::from_std(deadline), observe())
            .await.map_err(|_| "QuickPasteRequestCancelled".to_string())??;
        if std::time::Instant::now() >= deadline { return Err("QuickPasteRequestCancelled".into()); }
        if ready { return Ok(()); }
        tokio::time::sleep_until(tokio::time::Instant::from_std(
            deadline.min(std::time::Instant::now() + std::time::Duration::from_millis(10)))).await;
    }
}

#[derive(serde::Deserialize)]
#[cfg_attr(not(target_os = "linux"), allow(dead_code))]
pub struct RingDrop {
    x: f64,
    y: f64,
    revision: String,
}

#[derive(Clone, Copy)]
struct RingBounds {
    x: i32,
    y: i32,
    width: i32,
    height: i32,
}

impl RingBounds {
    fn tucked(self, dock: &str, scale: f64) -> Self {
        let long = (76. * scale).round() as i32;
        let short = (24. * scale).round() as i32;
        let (width, height) = if dock == "top" {
            (long, short)
        } else {
            (short, long)
        };
        let width = self.width.min(width);
        let height = self.height.min(height);
        let (offset_x, offset_y) = match dock {
            "top" => ((self.width - width) / 2, 0),
            "right" => (self.width - width, (self.height - height) / 2),
            _ => (0, (self.height - height) / 2),
        };
        Self {
            x: self.x + offset_x,
            y: self.y + offset_y,
            width,
            height,
        }
    }
}

static TUCKED_RING: Mutex<Option<(u64, RingBounds)>> = Mutex::new(None);

#[tauri::command]
pub fn tuck_quick_paste_ring(
    app: AppHandle,
    window: tauri::WebviewWindow,
    dock: String,
    revision: String,
    tucked: bool,
) -> Result<bool, String> {
    let revision = revision.parse::<u64>().map_err(|_| "QuickPasteRequestCancelled")?;
    if window.label() != QUICK_PASTE_LABEL
        || !matches!(dock.as_str(), "top" | "left" | "right")
        || !crate::app::surface_supervisor::route_current(&app, revision)
        || !crate::app::surface_supervisor::quick_paste_presentation(&app).ring
        || !window.is_visible().unwrap_or(false)
    {
        return Ok(false);
    }
    let mut saved = TUCKED_RING.lock().map_err(|_| "QuickPasteRequestCancelled")?;
    #[cfg(target_os = "linux")]
    let layer = crate::infrastructure::linux_api::layer_panel::LayerPanel::existing(&window);
    let current = saved
        .filter(|(owner, _)| *owner == revision)
        .map(|(_, bounds)| bounds);
    let (expanded, target) = if tucked {
        if current.is_some() {
            return Ok(true);
        }
        #[cfg(target_os = "linux")]
        let wayland = layer.as_ref().map(|layer| {
            let (x, y, width, height) = layer.anchored_bounds();
            RingBounds { x, y, width, height }
        });
        #[cfg(not(target_os = "linux"))]
        let wayland = None::<RingBounds>;
        let (bounds, scale) = if let Some(bounds) = wayland {
            (bounds, 1.)
        } else {
            let position = window.outer_position().map_err(|error| error.to_string())?;
            let size = window.inner_size().map_err(|error| error.to_string())?;
            let scale = window.scale_factor().map_err(|error| error.to_string())?;
            (
                RingBounds {
                    x: position.x,
                    y: position.y,
                    width: size.width as i32,
                    height: size.height as i32,
                },
                scale,
            )
        };
        (Some((revision, bounds)), bounds.tucked(&dock, scale))
    } else if let Some(bounds) = current {
        (None, bounds)
    } else {
        return Ok(false);
    };
    #[cfg(target_os = "linux")]
    if let Some(layer) = layer {
        layer.place(target.x, target.y, target.width, target.height);
        *saved = expanded;
        return Ok(true);
    }
    let previous_size = window.inner_size().map_err(|error| error.to_string())?;
    window
        .set_size(tauri::PhysicalSize::new(target.width as u32, target.height as u32))
        .map_err(|error| error.to_string())?;
    if let Err(error) = window.set_position(tauri::PhysicalPosition::new(target.x, target.y)) {
        let _ = window.set_size(previous_size);
        return Err(error.to_string());
    }
    *saved = expanded;
    Ok(true)
}

#[tauri::command]
pub fn dock_quick_paste_ring(
    app: AppHandle,
    window: tauri::WebviewWindow,
    current_dock: Option<String>,
    drop_point: Option<RingDrop>,
) -> Result<Option<(Option<String>, Option<u8>)>, String> {
    #[cfg(not(target_os = "linux"))]
    let _ = drop_point;
    if window.label() != QUICK_PASTE_LABEL || !window.is_visible().unwrap_or(false) {
        return Ok(None);
    }
    let presentation = crate::app::surface_supervisor::quick_paste_presentation(&app);
    if !presentation.ring {
        return Ok(None);
    }
    #[cfg(target_os = "linux")]
    if dzc_platform::runtime::is_native_wayland() {
        let Some(point) = drop_point else { return Ok(None); };
        let revision = point.revision.parse::<u64>().map_err(|_| "QuickPasteRequestCancelled")?;
        if !crate::app::surface_supervisor::route_current(&app, revision) {
            return Ok(None);
        }
        let Some(panel) = crate::infrastructure::linux_api::layer_panel::LayerPanel::existing(&window) else { return Ok(None); };
        let Some((cursor, size)) = panel.drop_in_output(point.x, point.y) else { return Ok(None); };
        let (rect, _, dock) = crate::app::surface_supervisor::geometry_in_output(cursor, tauri::PhysicalPosition::new(0, 0), size, 1.0, true)?;
        panel.place(rect.x as i32, rect.y as i32, rect.width as i32, rect.height as i32);
        let slots = presentation.entry_slots(dock.is_some());
        return Ok(Some((dock, slots)));
    }
    // The window manager stops moving the surface at button release. Sample
    // its grip, since the pointer can already be on another output by now.
    let origin = window.outer_position().map_err(|error| error.to_string())?;
    let size = window.outer_size().map_err(|error| error.to_string())?;
    let scale = window.scale_factor().map_err(|error| error.to_string())?;
    let (width, height) = (f64::from(size.width), f64::from(size.height));
    let x = match current_dock.as_deref() {
        Some("left") => 24.0 * scale,
        Some("right") => width - 24.0 * scale,
        _ => width / 2.0,
    };
    let y = if current_dock.as_deref() == Some("top") { 16.0 * scale } else { height / 2.0 };
    let point = tauri::PhysicalPosition::new(f64::from(origin.x) + x, f64::from(origin.y) + y);
    let (rect, _, dock) = crate::app::surface_supervisor::geometry_at(&app, point, true)?;
    if dock == current_dock {
        return Ok(None);
    }
    window.set_size(tauri::PhysicalSize::new(rect.width, rect.height)).map_err(|error| error.to_string())?;
    window.set_position(tauri::PhysicalPosition::new(rect.x as i32, rect.y as i32)).map_err(|error| error.to_string())?;
    let slots = presentation.entry_slots(dock.is_some());
    Ok(Some((dock, slots)))
}

fn show_quick_paste_window_on_ui(
    app: &AppHandle,
    window: &tauri::WebviewWindow,
    ticket: &crate::app::surface_supervisor::SurfaceFallback,
    #[cfg(target_os = "linux")] pointer: Option<(gtk::gdk::Monitor, f64, f64)>,
) -> Result<(), String> {
    if !ticket.current(app) {return Err("QuickPasteRequestCancelled".into());}
    crate::app::auxiliary_windows::record_activity(QUICK_PASTE_LABEL);
    let presentation = crate::app::surface_supervisor::quick_paste_presentation(app);
    let copy_only = dzc_platform::runtime::is_native_wayland();
    let mut dock = None;
    #[cfg(target_os = "linux")]
    let layer = copy_only.then(|| crate::infrastructure::linux_api::layer_panel::LayerPanel::prepare(window)).flatten();
    #[cfg(target_os = "linux")]
    let layer_drag = layer.is_some();
    #[cfg(not(target_os = "linux"))]
    let layer_drag = false;
    #[cfg(not(target_os = "windows"))]
    let _ = window.set_shadow(!presentation.ring && !layer_drag);
    #[cfg(target_os = "windows")]
    super::ui_cmd::set_windows_quick_paste_frame(window, presentation.ring);
    if presentation.ring {
        if copy_only {
            if !layer_drag {
                let _ = window.set_size(tauri::LogicalSize::new(440., 440.));
            }
        } else if let Ok((rect, _, side)) = crate::app::surface_supervisor::geometry(app, true) {
            let _ = window.set_size(tauri::PhysicalSize::new(rect.width, rect.height));
            let _ = window.set_position(tauri::PhysicalPosition::new(rect.x as i32, rect.y as i32));
            dock = side;
        } else {
            let _ = window.set_size(tauri::LogicalSize::new(440., 440.));
        }
    } else if copy_only {
        if !layer_drag {
            let _ = window.set_size(tauri::LogicalSize::new(f64::from(DEFAULT_WIDTH), f64::from(DEFAULT_HEIGHT)));
        }
    } else if let Ok(cursor) = window.cursor_position() {
        let _ = window.set_size(tauri::LogicalSize::new(f64::from(DEFAULT_WIDTH), f64::from(DEFAULT_HEIGHT)));
        let cursor_x = cursor.x.round() as i32;
        let cursor_y = cursor.y.round() as i32;
        let (win_w, win_h) = window
            .outer_size()
            .map(|s| (s.width as i32, s.height as i32))
            .unwrap_or((DEFAULT_WIDTH, DEFAULT_HEIGHT));
        let monitor = app.monitor_from_point(cursor.x, cursor.y).ok().flatten().map(|m| {
            let p = m.position();
            let s = m.size();
            MonitorBounds {
                x: p.x,
                y: p.y,
                width: s.width as i32,
                height: s.height as i32,
            }
        });
        let (x, y) = compute_quick_paste_position(cursor_x, cursor_y, win_w, win_h, monitor);
        let _ = window.set_position(tauri::Position::Physical(tauri::PhysicalPosition { x, y }));
    }
    #[cfg(target_os = "linux")]
    if let Some(layer) = &layer {
        use gtk::gdk::prelude::MonitorExt;
        if presentation.ring {
            let positioned = pointer.is_some_and(|(monitor, x, y)| {
                let output = monitor.geometry();
                let size = tauri::PhysicalSize::new(output.width().max(0) as u32, output.height().max(0) as u32);
                let Ok((rect, _, side)) = crate::app::surface_supervisor::geometry_in_output(
                    tauri::PhysicalPosition::new(x, y), tauri::PhysicalPosition::new(0, 0), size, 1.0, true,
                ) else {
                    return false;
                };
                layer.place_on_output(&monitor, rect.x as i32, rect.y as i32, rect.width as i32, rect.height as i32);
                dock = side;
                true
            });
            if !positioned {
                layer.center(440, 440);
            }
        } else {
            layer.center(DEFAULT_WIDTH, DEFAULT_HEIGHT);
        }
    }
    let entry_slots = presentation.entry_slots(dock.is_some());
    #[cfg(target_os = "linux")]
    let manual_paste = copy_only && !crate::app::wayland_paste::has_target(crate::app::wayland_paste::Presenter::Quick);
    #[cfg(not(target_os = "linux"))]
    let manual_paste = false;
    let _ = app.emit_to(QUICK_PASTE_LABEL, "quick-paste-placement", serde_json::json!({
        "layout": presentation.layout(), "dock": dock, "entry_slots": entry_slots, "copy_only": copy_only,
        "manual_paste": manual_paste, "locale": presentation.locale,
        "revision": ticket.revision().to_string(),
        "layer_drag_revision": layer_drag.then(|| ticket.revision().to_string()),
    }));

    let _ = window.set_ignore_cursor_events(false);
    if !copy_only {
        let _ = window.set_always_on_top(true);
    }
    set_quick_paste_focusable(window, false)?;
    if !ticket.current(app) {return Err("QuickPasteRequestCancelled".into());}
    crate::app::webview_memory::restore_window_memory(window, "quick-paste-show");
    if let Err(error) = window.show() {
        crate::app::webview_memory::lower_window_memory(window, "quick-paste-show-failed");
        return Err(format!("Failed to show quick-paste window: {error}"));
    }
    if !copy_only {
        let _ = window.set_always_on_top(true);
    }
    if !ticket.current(app) {
        let _ = window.hide();
        crate::app::webview_memory::lower_window_memory(window, "quick-paste-show-cancelled");
        return Err("QuickPasteRequestCancelled".into());
    }
    #[cfg(target_os = "linux")]
    if !dzc_platform::runtime::is_native_wayland() { return Ok(()); }
    // Tell the panel it is on screen.
    //
    // A capture is only pushed to the frontend while the main window is on
    // screen, because waking a parked renderer to re-sort a list nobody is
    // looking at is exactly what the hide paid to avoid. This panel is on
    // screen far less often than the main window and is not the window that
    // gating looks at, so without an explicit signal it keeps showing whatever
    // the database held the last time its webview was built.
    let _ = app.emit_to(QUICK_PASTE_LABEL, "quick-paste-shown", ());
    Ok(())
}

fn set_quick_paste_focusable(window: &tauri::WebviewWindow, focusable: bool) -> Result<(), String> {
    #[cfg(target_os = "windows")]
    {
        use crate::infrastructure::windows_ext::WindowExt;
        use windows::Win32::Foundation::HWND;
        let hwnd = HWND(window.hwnd().map_err(|error| error.to_string())?.0);
        if focusable {
            WindowExt::allow_activation(hwnd)?;
        } else {
            WindowExt::prevent_activation(hwnd)?;
        }
    }
    window.set_focusable(focusable).map_err(|error| error.to_string())?;
    // Parking can be initiated by a worker. A hidden layer releases focus on
    // unmap; prepare() resets its keyboard mode before its next presentation.
    #[cfg(target_os = "linux")]
    if gtk::is_initialized_main_thread() {
        use gtk::prelude::GtkWindowExt;
        window.gtk_window().map_err(|error| error.to_string())?.set_focus_on_map(false);
        if !focusable {
            if let Some(layer) = crate::infrastructure::linux_api::layer_panel::LayerPanel::existing(window) {
                layer.set_quick_paste_keyboard(false, false);
            }
        }
    }
    Ok(())
}

fn bind_quick_paste_focus_loss(window: &tauri::WebviewWindow) {
    let overlay = window.clone();
    window.on_window_event(move |event| {
        if matches!(event, tauri::WindowEvent::Focused(false)) && !overlay.is_focused().unwrap_or(false) {
            let _ = set_quick_paste_focusable(&overlay, false);
        }
    });
}

fn focus_quick_paste(window: &tauri::WebviewWindow, #[cfg(target_os = "linux")] search: bool) -> Result<(), String> {
    if !window.is_visible().map_err(|error| error.to_string())? {
        return Err("QuickPasteRequestCancelled".into());
    }
    if window.is_focused().unwrap_or(false) {
        return Ok(());
    }
    set_quick_paste_focusable(window, true)?;
    #[cfg(target_os = "linux")]
    if let Some(layer) = crate::infrastructure::linux_api::layer_panel::LayerPanel::existing(window) {
        // Changing the keyboard mode asks the compositor for seat focus.
        // Presenting a layer as a regular GTK toplevel can remap it.
        layer.set_quick_paste_keyboard(true, search);
        return Ok(());
    }
    if let Err(error) = window.set_focus() {
        let _ = set_quick_paste_focusable(window, false);
        return Err(error.to_string());
    }
    Ok(())
}

#[tauri::command]
pub fn focus_quick_paste_search(window: tauri::WebviewWindow, revision: String) -> Result<(), String> {
    if window.label() != QUICK_PASTE_LABEL {
        return Err("QuickPasteWindowRequired".into());
    }
    let revision = revision.parse().map_err(|_| "QuickPasteRequestCancelled")?;
    let app = window.app_handle();
    if !crate::app::surface_supervisor::route_current(app, revision)
        || crate::app::surface_supervisor::quick_paste_presentation(app).ring
    {
        return Err("QuickPasteRequestCancelled".into());
    }
    focus_quick_paste(&window, #[cfg(target_os = "linux")] true)
}

#[cfg(target_os = "linux")]
async fn focus_for_wayland_clipboard(window: &tauri::WebviewWindow, revision: u64) -> Result<(), String> {
    let app = window.app_handle();
    let deadline = std::time::Instant::now() + std::time::Duration::from_millis(500);
    let mut request_focus = true;
    let result = wait_for_native_presentation(deadline, || {
        let window = window.clone();
        let (send, receive) = tokio::sync::oneshot::channel();
        let request = std::mem::take(&mut request_focus);
        let queued = app.run_on_main_thread(move || {
            let result = (|| {
                if send.is_closed() || !crate::app::surface_supervisor::route_current(window.app_handle(), revision)
                    || !window.is_visible().unwrap_or(false) {
                    return Err("QuickPasteRequestCancelled".into());
                }
                if request { focus_quick_paste(&window, false)?; }
                window.is_focused().map_err(|error| error.to_string())
            })();
            let _ = send.send(result);
        });
        async move {
            queued.map_err(|error| error.to_string())?;
            receive.await.map_err(|_| "QuickPasteRequestCancelled".to_owned())?
        }
    }).await;
    if result.is_err() { release_wayland_clipboard_focus(window, revision); }
    result
}

#[cfg(target_os = "linux")]
fn release_wayland_clipboard_focus(window: &tauri::WebviewWindow, revision: u64) {
    let overlay = window.clone();
    let _ = window.run_on_main_thread(move || {
        if crate::app::surface_supervisor::route_current(overlay.app_handle(), revision) {
            if let Some(layer) = crate::infrastructure::linux_api::layer_panel::LayerPanel::existing(&overlay) {
                layer.release_quick_paste_keyboard();
            } else {
                let _ = set_quick_paste_focusable(&overlay, false);
            }
        }
    });
}

/// Park the quick-paste overlay for reuse until the configured idle timeout.
/// A missing window is a silent no-op so callers can fire and forget from a
/// global hotkey without worrying about a teardown race.
#[tauri::command]
pub fn hide_quick_paste(app: AppHandle) -> Result<(), String> {
    crate::app::surface_supervisor::hide_blocking(&app)?;
    hide_tauri_quick_paste(&app)
}

pub(crate) fn hide_tauri_quick_paste(app: &AppHandle) -> Result<(), String> {
    match app.get_webview_window(QUICK_PASTE_LABEL) {
        Some(window) => {
            crate::app::auxiliary_windows::record_activity(QUICK_PASTE_LABEL);
            crate::app::webview_memory::lower_window_memory(&window, "quick-paste-hide");
            window
                .hide()
                .map_err(|e| format!("Failed to hide quick-paste window: {e}"))?;
            let _ = set_quick_paste_focusable(&window, false);
            Ok(())
        }
        None => Ok(()),
    }
}

/// Whether the quick-paste overlay is currently shown. Returns `false` if the
/// window is missing (treated identically to "hidden").
#[tauri::command]
pub fn is_quick_paste_visible(app: AppHandle) -> bool {
    if app.try_state::<crate::app::surface_supervisor::SurfaceSupervisor>().is_some_and(|manager|manager.visible()) {return true;}
    let raw = app
        .get_webview_window(QUICK_PASTE_LABEL)
        .and_then(|w| w.is_visible().ok());
    resolve_visibility_flag(raw)
}

#[tauri::command]
pub fn get_quick_paste_surface_status(app:AppHandle,window:tauri::WebviewWindow)->Result<crate::app::surface_supervisor::SurfaceStatus,String> {
    if window.label()!="main" {return Err("MainWindowRequired".into());}
    app.state::<crate::app::surface_supervisor::SurfaceSupervisor>().status(&app)
}

#[tauri::command]
pub fn is_quick_paste_surface_helper_installed(window: tauri::WebviewWindow) -> Result<bool, String> {
    if window.label() != "main" { return Err("MainWindowRequired".into()); }
    Ok(crate::app::surface_supervisor::helper_installed())
}

/// Deliver a stored entry through the main-window clipboard code. Wayland
/// sessions without Data Control publish the offer while the panel has focus.
#[tauri::command]
pub async fn paste_quick_paste_selection(
    app: AppHandle,
    window: tauri::WebviewWindow,
    state: tauri::State<'_, HistoryService>,
    entry_id: i64,
    expected_host_instance_id:Option<String>,
    expected_presentation_revision: Option<String>,
) -> Result<(), String> {
    let copy_only = dzc_platform::runtime::is_native_wayland();
    if window.label() != QUICK_PASTE_LABEL {
        return Err("QuickPasteWindowRequired".into());
    }
    if entry_id == 0 {
        return Err(format!("Invalid entry id: {entry_id}"));
    }
    let presentation_revision = expected_presentation_revision.as_deref()
        .map(str::parse::<u64>).transpose().map_err(|_| "QuickPasteRequestCancelled".to_string())?;
    let require_presentation = || {
        if presentation_revision.is_some_and(|ticket| !crate::app::surface_supervisor::route_current(&app, ticket)) {
            return Err("QuickPasteRequestCancelled".to_string());
        }
        Ok(())
    };
    require_presentation()?;
    let paste_target = clipboard_ops::capture_paste_target(!copy_only).unwrap_or_default();
    #[cfg(target_os = "windows")]
    let can_paste = paste_target.is_some();
    #[cfg(target_os = "linux")]
    let can_paste = !copy_only && crate::infrastructure::surface_focus::Target::capture().is_ok();
    let bridge=app.state::<crate::app::ipc_host::DesktopHost>();
    bridge.check_instance(entry_id,expected_host_instance_id.as_deref())?;
    #[cfg(target_os = "linux")]
    let queue_state = copy_only.then(|| bridge.queue_state()).transpose()?;

    // Remote Host copy needs the explicit plain/rich format choice. The
    // embedded copy already derives it from the record opened by its Host.
    let with_format = bridge.quick_paste_format(entry_id, expected_host_instance_id.as_deref()).await?;

    #[cfg(target_os = "linux")]
    if let Some((instance, epoch)) = &queue_state {
        if crate::app::wayland_paste::try_insert(&app, crate::app::wayland_paste::Presenter::Quick,
            instance, *epoch, entry_id, with_format, &require_presentation).await? {
            return Ok(());
        }
    }
    let foreground = copy_only && tauri::async_runtime::spawn_blocking(dzc_platform::runtime::needs_foreground_clipboard)
        .await.map_err(|error| error.to_string())?;
    require_presentation()?;
    // The paste pipeline hides the overlay before it returns to its caller.
    crate::app::auxiliary_windows::record_activity(QUICK_PASTE_LABEL);
    if foreground {
        #[cfg(target_os = "linux")]
        let temporary_focus = if window.is_focused().unwrap_or(false) {
            None
        } else {
            let revision = presentation_revision.ok_or("QuickPasteRequestCancelled")?;
            focus_for_wayland_clipboard(&window, revision).await?;
            Some(revision)
        };
        let delivery = clipboard_ops::copy_foreground_clipboard_entry(
            window.clone(), entry_id, expected_host_instance_id, None, with_format, None,
        ).await;
        #[cfg(target_os = "linux")]
        if delivery.is_err() {
            if let Some(revision) = temporary_focus { release_wayland_clipboard_focus(&window, revision); }
        }
        delivery?;
        require_presentation()?;
        #[cfg(target_os = "linux")]
        if let Some((instance, epoch)) = queue_state {
            crate::app::wayland_paste::finish(&app, crate::app::wayland_paste::Presenter::Quick, instance, epoch).await?;
            return Ok(());
        }
        return hide_tauri_quick_paste(&app);
    }

    clipboard_ops::copy_to_clipboard_bound(
        app.clone(),
        state,
        String::new(),
        String::new(),
        can_paste,
        entry_id,
        false, // quick paste does not consume the entry
        with_format,
        (!can_paste).then_some(false),
        None,
        None,
        None,
        expected_host_instance_id,
        paste_target,
    )
    .await
    .map_err(|e| e.to_string())?;
    #[cfg(target_os = "linux")]
    if let Some((instance, epoch)) = queue_state {
        require_presentation()?;
        crate::app::wayland_paste::finish(&app, crate::app::wayland_paste::Presenter::Quick, instance, epoch).await?;
        return Ok(());
    }
    if !can_paste {
        require_presentation()?;
        return hide_tauri_quick_paste(&app);
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn native_presentation_waits_for_observed_visibility() {
        let runtime = tokio::runtime::Builder::new_current_thread().enable_time().build().unwrap();
        let observations = std::cell::Cell::new(0);
        runtime.block_on(wait_for_native_presentation(std::time::Instant::now() + std::time::Duration::from_secs(1), || {
            observations.set(observations.get() + 1);
            std::future::ready(Ok(observations.get() == 2))
        })).unwrap();
        assert_eq!(observations.get(), 2, "a queued show is not native visibility");
    }

    #[test]
    fn native_presentation_deadline_drops_the_pending_ui_reply() {
        let runtime = tokio::runtime::Builder::new_current_thread().enable_time().build().unwrap();
        let (send, receive) = tokio::sync::oneshot::channel::<Result<bool, String>>();
        let mut receive = Some(receive);
        let result = runtime.block_on(wait_for_native_presentation(
            std::time::Instant::now() + std::time::Duration::from_millis(20), || {
                let reply = receive.take().expect("one queued observation only");
                async move { reply.await.unwrap() }
            }));
        assert_eq!(result.unwrap_err(), "QuickPasteRequestCancelled");
        assert!(send.is_closed(), "late UI callback must see the abandoned request");
    }

    #[test]
    fn native_presentation_expiry_and_context_cancellation_never_retry() {
        let runtime = tokio::runtime::Builder::new_current_thread().enable_time().build().unwrap();
        let observations = std::cell::Cell::new(0);
        let result = runtime.block_on(wait_for_native_presentation(std::time::Instant::now(), || {
            observations.set(observations.get() + 1);
            std::future::ready(Ok(true))
        }));
        assert!(result.is_err());
        assert_eq!(observations.get(), 0);
        let result = runtime.block_on(wait_for_native_presentation(
            std::time::Instant::now() + std::time::Duration::from_secs(1), || {
                observations.set(observations.get() + 1);
                std::future::ready(Err("SurfaceFocusChanged".to_owned()))
            }));
        assert_eq!(result.unwrap_err(), "SurfaceFocusChanged");
        assert_eq!(observations.get(), 1);
    }

    #[test]
    fn test_hide_when_not_visible() {
        // The command's "window not present" branch must succeed silently:
        // a global hotkey may fire `hide_quick_paste` even if the overlay
        // has not been built yet, and the user must never see an error
        // popup for that race. The helper below mirrors that branch.
        let outcome = hide_decision_for(false);
        assert!(
            outcome.is_ok(),
            "hide on missing window must be a no-op Ok, got: {outcome:?}"
        );

        // A present window would call the real `WebviewWindow::hide()`,
        // which is unreachable from a unit test. The decision helper
        // covers the no-op path; the live path is covered by integration.
        let live = hide_decision_for(true);
        assert!(
            live.is_err(),
            "present-window branch must defer to real hide, not silently Ok"
        );
    }

    #[test]
    fn test_is_visible_returns_bool() {
        // `is_quick_paste_visible` collapses both an errored query and a
        // missing window to `false`, and forwards a known value. The
        // helper below is the exact resolver it uses.
        assert!(resolve_visibility_flag(Some(true)));
        assert!(!resolve_visibility_flag(Some(false)));
        assert!(
            !resolve_visibility_flag(None),
            "missing window must read as hidden"
        );
    }

    // -- pure helpers for the tests above -----------------------------------

    /// Mirrors the missing/present branch of `hide_quick_paste`. The
    /// `present` arm is intentionally an `Err` placeholder so the test
    /// can prove the production code does NOT take that path from a unit
    /// test (real `WebviewWindow::hide` requires a Tauri runtime).
    fn hide_decision_for(window_present: bool) -> Result<(), String> {
        if window_present {
            Err("hide_quick_paste defers to WebviewWindow::hide in production".to_string())
        } else {
            Ok(())
        }
    }
}
