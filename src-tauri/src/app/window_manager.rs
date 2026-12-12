use crate::app::idle_destroyer;
use crate::app::webview_memory;
use crate::app_state::SettingsState;
use crate::global_state::*;
#[cfg(target_os = "windows")]
use crate::infrastructure::windows_ext::WindowExt;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::time::{SystemTime, UNIX_EPOCH};
use tauri::{AppHandle, Emitter, Manager};

#[cfg(target_os = "windows")]
static NAVIGATION_REQUEST: AtomicU64 = AtomicU64::new(0);

#[cfg(target_os = "linux")]
use std::sync::{Mutex, OnceLock};
#[cfg(target_os = "linux")]
use x11rb::connection::Connection;
#[cfg(target_os = "linux")]
use x11rb::protocol::xproto::ConnectionExt;

#[cfg(target_os = "linux")]
static X11_CONNECTION_CACHE: OnceLock<Mutex<Option<(x11rb::rust_connection::RustConnection, usize)>>> =
    OnceLock::new();

#[cfg(target_os = "linux")]
fn with_x11_connection<F, R>(f: F) -> Option<R>
where
    F: FnOnce(&x11rb::rust_connection::RustConnection, usize) -> Option<R>,
{
    let mutex = X11_CONNECTION_CACHE.get_or_init(|| Mutex::new(None));
    let mut guard = mutex.lock().ok()?;

    if guard.is_none() {
        let conn_screen = x11rb::connect(None).ok()?;
        *guard = Some(conn_screen);
    }

    let (conn, screen_num) = guard.as_ref()?;
    f(conn, *screen_num)
}

#[cfg(target_os = "linux")]
fn position_window_at_cursor_linux(window: &tauri::WebviewWindow, w: i32, h: i32) -> bool {
    let cursor_xy = with_x11_connection(|conn, screen_num| {
        let root_window = conn.setup().roots[screen_num].root;
        conn.query_pointer(root_window)
            .ok()?
            .reply()
            .ok()
            .map(|reply| (reply.root_x, reply.root_y))
    });

    let Some((cursor_x_raw, cursor_y_raw)) = cursor_xy else {
        return false;
    };
    let cursor_x = cursor_x_raw as i32;
    let cursor_y = cursor_y_raw as i32;

    let mut target_x = cursor_x - (w / 2);
    let mut target_y = cursor_y + 12;

    let mut target_monitor: Option<tauri::Monitor> = None;
    if let Ok(monitors) = window.available_monitors() {
        for m in &monitors {
            let m_pos = m.position();
            let m_size = m.size();
            let mx = m_pos.x;
            let my = m_pos.y;
            let mw = m_size.width as i32;
            let mh = m_size.height as i32;
            if cursor_x >= mx
                && cursor_x < mx + mw
                && cursor_y >= my
                && cursor_y < my + mh
            {
                target_monitor = Some(m.clone());
                break;
            }
        }
        if target_monitor.is_none() && !monitors.is_empty() {
            target_monitor = Some(monitors[0].clone());
        }
    }

    if let Some(m) = target_monitor.as_ref() {
        let m_pos = m.position();
        let m_size = m.size();
        let mx = m_pos.x;
        let my = m_pos.y;
        let mw = m_size.width as i32;
        let mh = m_size.height as i32;
        if target_x < mx {
            target_x = mx + 5;
        }
        if target_x + w > mx + mw {
            target_x = mx + mw - w - 5;
        }
        if target_y + h > my + mh {
            let above_y = cursor_y - h - 12;
            if above_y >= my {
                target_y = above_y;
            } else {
                target_y = my + mh - h - 5;
            }
        }
        if target_y < my {
            target_y = my + 5;
        }
    }

    window.set_position(tauri::PhysicalPosition::new(target_x, target_y)).is_ok()
}

#[cfg(windows)]
use windows::Win32::Foundation::{HWND, POINT};
#[cfg(windows)]
use windows::Win32::UI::WindowsAndMessaging::GetCursorPos;

fn hide_compact_preview_window(app: &AppHandle) {
    if let Some(preview) = app.get_webview_window("compact-preview") {
        let _ = preview.hide();
    }
}

/// Last value handed to the frontend as `window-pinned-changed`.
///
/// The main window learns its starting value from settings, so this event only
/// ever has to carry *changes*. Broadcasting it on every show meant each hotkey
/// press shipped an IPC message that the frontend turned into a state update
/// for a value that rarely moves.
static LAST_EMITTED_PINNED: AtomicBool = AtomicBool::new(false);

fn emit_pinned_if_changed(app: &AppHandle, pinned: bool) {
    if LAST_EMITTED_PINNED.swap(pinned, Ordering::Relaxed) != pinned {
        let _ = app.emit("window-pinned-changed", pinned);
    }
}

const WINDOW_TOGGLE_COOLDOWN_MS: u64 = 500;

fn current_time_millis() -> u64 {
    match SystemTime::now().duration_since(UNIX_EPOCH) {
        Ok(duration) => u64::try_from(duration.as_millis()).unwrap_or(u64::MAX),
        Err(_) => 0,
    }
}

fn should_accept_window_toggle(last_toggle: &AtomicU64, now: u64) -> bool {
    loop {
        let previous = last_toggle.load(Ordering::SeqCst);
        if previous != 0 && now.saturating_sub(previous) < WINDOW_TOGGLE_COOLDOWN_MS {
            return false;
        }

        match last_toggle.compare_exchange(previous, now, Ordering::SeqCst, Ordering::SeqCst) {
            Ok(_) => return true,
            Err(_) => continue,
        }
    }
}

pub fn toggle_window(app: &AppHandle) {
    // The idle destroyer may have torn down the webview while the window was
    // hidden. Recreate it from tauri.conf.json before deciding what to do.
    if !idle_destroyer::ensure_main_window(app) {
        return;
    }
    if let Some(window) = app.get_webview_window("main") {
        if !should_accept_window_toggle(&LAST_TOGGLE_TIMESTAMP, current_time_millis()) {
            return;
        }

        #[cfg(windows)]
        let mut active_center: Option<(i32, i32)> = None;
        let is_visible = window.is_visible().unwrap_or(false);
        let is_hidden_by_edge = IS_HIDDEN.load(Ordering::Relaxed);

        // A rebuilt window waiting for its first paint is not visible yet, so
        // the branch below would read a second press as "show it again" and open
        // a third watcher — and the request the user meant to close would still
        // land a moment later. Once a show is in flight, a toggle closes it.
        // This is also what keeps the keyboard out of the foreground app's
        // hands: the global hook accepts navigation only while the current main
        // window is visible. A pending show must not publish that claim early.
        if idle_destroyer::show_is_pending() && !is_visible {
            idle_destroyer::cancel_pending_show();
            let _ = window.set_focusable(false);
            let _ = window.hide();
            webview_memory::lower_window_memory(&window, "toggle-cancel-show");
            idle_destroyer::mark_hidden();
            hide_compact_preview_window(app);
            IS_HIDDEN.store(false, Ordering::Relaxed);
            NAVIGATION_ENABLED.store(false, Ordering::SeqCst);
            NAVIGATION_MODE_ACTIVE.store(false, Ordering::SeqCst);
            let _ = restore_last_focus(app.clone());
            return;
        }

        #[cfg(target_os = "linux")]
        if is_hidden_by_edge {
            if dzc_platform::runtime::is_native_wayland() {
                idle_destroyer::show_main_window_from_edge(app, None, false, "wayland-edge-dock-toggle");
                return;
            }
            if let Some(position) = crate::app::setup::x11_docked_position() {
                idle_destroyer::show_main_window_from_edge(app, Some(position), true, "linux-edge-dock-toggle");
                return;
            }
        }

        if is_visible && !is_hidden_by_edge {
            #[cfg(target_os = "linux")]
            if crate::app::setup::park_x11_docked_window(app, &window) {
                hide_compact_preview_window(app);
                let _ = restore_last_focus(app.clone());
                return;
            }
            #[cfg(not(target_os = "linux"))]
            let current_dock_val = CURRENT_DOCK.load(Ordering::Relaxed);
            #[cfg(not(target_os = "linux"))]
            if current_dock_val != 0 {
                if let Ok(size) = window.outer_size() {
                    if let Some(monitor) = window.current_monitor().ok().flatten() {
                        let m_pos = monitor.position();
                        let m_size = monitor.size();
                        let mx = m_pos.x;
                        let my = m_pos.y;
                        let mw = m_size.width as i32;
                        let w = size.width as i32;
                        let h = size.height as i32;
                        let hide_size = 3;
                        match current_dock_val {
                            1 => {
                                let _ = window.set_position(tauri::Position::Physical(
                                    tauri::PhysicalPosition {
                                        x: mx + (mw / 2 - w / 2),
                                        y: my - h + hide_size,
                                    },
                                ));
                            }
                            2 => {
                                let _ = window.set_position(tauri::Position::Physical(
                                    tauri::PhysicalPosition {
                                        x: mx - w + hide_size,
                                        y: my,
                                    },
                                ));
                            }
                            3 => {
                                let _ = window.set_position(tauri::Position::Physical(
                                    tauri::PhysicalPosition {
                                        x: mx + mw - hide_size,
                                        y: my,
                                    },
                                ));
                            }
                            _ => {}
                        }
                    }
                }
                let _ = window.set_focusable(false);
                let _ = window.hide();
                webview_memory::lower_window_memory(&window, "edge-dock-hide");
                idle_destroyer::mark_hidden();
                hide_compact_preview_window(app);
                IS_HIDDEN.store(true, Ordering::Relaxed);
                NAVIGATION_ENABLED.store(false, Ordering::SeqCst);
                NAVIGATION_MODE_ACTIVE.store(false, Ordering::SeqCst);
                let _ = restore_last_focus(app.clone());
                return;
            }

            #[cfg(target_os = "windows")]
            WindowExt::release_win_keys();
            let _ = window.set_focusable(false);
            let _ = window.hide();
            webview_memory::lower_window_memory(&window, "toggle-hide");
            idle_destroyer::mark_hidden();
            hide_compact_preview_window(app);

            let _ = restore_last_focus(app.clone());

            IS_HIDDEN.store(false, Ordering::Relaxed);
            NAVIGATION_ENABLED.store(false, Ordering::SeqCst);
            NAVIGATION_MODE_ACTIVE.store(false, Ordering::SeqCst);
            return;
        }

        let was_docked = is_hidden_by_edge;
        let current_dock_val = CURRENT_DOCK.load(Ordering::Relaxed);
        if !was_docked {
            CURRENT_DOCK.store(0, Ordering::Relaxed);
        }

        #[cfg(windows)]
        {
            let hwnd = WindowExt::get_foreground_window();
            let current_hwnd_val = hwnd.0 as isize;
            if current_hwnd_val != 0 {
                let mut main_hwnd_val = 0isize;
                if let Ok(h) = window.hwnd() {
                    main_hwnd_val = h.0 as isize;
                }
                if current_hwnd_val != main_hwnd_val {
                    LAST_ACTIVE_HWND.store(current_hwnd_val as usize, Ordering::Relaxed);
                    if let Some(rect) = WindowExt::get_window_rect(hwnd) {
                        let cx = (rect.left + rect.right) / 2;
                        let cy = (rect.top + rect.bottom) / 2;
                        active_center = Some((cx, cy));
                    }
                }
            }
        }

        #[cfg(target_os = "linux")]
        let mut positioned_at_cursor = false;
        #[cfg(not(target_os = "linux"))]
        let positioned_at_cursor = false;

        if let Ok(size) = window.outer_size() {
            let settings = app.state::<SettingsState>();
            if settings.follow_mouse.load(Ordering::Relaxed) && !dzc_platform::runtime::is_native_wayland() {
                #[cfg(windows)]
                {
                    let w = size.width as i32;
                    let h = size.height as i32;
                    let mut point = POINT::default();
                    unsafe {
                        let _ = GetCursorPos(&mut point);
                    }
                    let mut target_x = point.x - (w / 2);
                    let mut target_y = point.y + 12;

                    let mut target_monitor: Option<tauri::Monitor> = None;
                    if let Ok(monitors) = window.available_monitors() {
                        for m in &monitors {
                            let m_pos = m.position();
                            let m_size = m.size();
                            let mx = m_pos.x;
                            let my = m_pos.y;
                            let mw = m_size.width as i32;
                            let mh = m_size.height as i32;
                            if point.x >= mx
                                && point.x < mx + mw
                                && point.y >= my
                                && point.y < my + mh
                            {
                                target_monitor = Some(m.clone());
                                break;
                            }
                        }
                        if target_monitor.is_none() && !monitors.is_empty() {
                            target_monitor = Some(monitors[0].clone());
                        }
                    }

                    if let Some(m) = target_monitor.as_ref() {
                        let m_pos = m.position();
                        let m_size = m.size();
                        let mx = m_pos.x;
                        let my = m_pos.y;
                        let mw = m_size.width as i32;
                        let mh = m_size.height as i32;
                        if target_x < mx {
                            target_x = mx + 5;
                        }
                        if target_x + w > mx + mw {
                            target_x = mx + mw - w - 5;
                        }
                        if target_y + h > my + mh {
                            let above_y = point.y - h - 12;
                            if above_y >= my {
                                target_y = above_y;
                            } else {
                                target_y = my + mh - h - 5;
                            }
                        }
                        if target_y < my {
                            target_y = my + 5;
                        }
                    }

                    let _ =
                        window.set_position(tauri::Position::Physical(tauri::PhysicalPosition {
                            x: target_x,
                            y: target_y,
                        }));
                }

                #[cfg(target_os = "linux")]
                {
                    let w = size.width as i32;
                    let h = size.height as i32;
                    positioned_at_cursor = position_window_at_cursor_linux(&window, w, h);
                }
            } else if was_docked {
                #[cfg(windows)]
                let mut target_monitor = window.current_monitor().ok().flatten();
                #[cfg(not(windows))]
                let target_monitor = window.current_monitor().ok().flatten();

                #[cfg(windows)]
                {
                    let mut point = POINT::default();
                    unsafe {
                        let _ = GetCursorPos(&mut point);
                    }
                    let (ref_x, ref_y) = active_center.unwrap_or((point.x, point.y));

                    if let Ok(monitors) = window.available_monitors() {
                        for m in &monitors {
                            let m_pos = m.position();
                            let m_size = m.size();
                            let mx = m_pos.x;
                            let my = m_pos.y;
                            let mw = m_size.width as i32;
                            let mh = m_size.height as i32;
                            if ref_x >= mx && ref_x < mx + mw && ref_y >= my && ref_y < my + mh {
                                target_monitor = Some(m.clone());
                                break;
                            }
                        }
                        if target_monitor.is_none() && !monitors.is_empty() {
                            target_monitor = Some(monitors[0].clone());
                        }
                    }
                }

                if let Some(monitor) = target_monitor {
                    let m_size = monitor.size();
                    let m_pos = monitor.position();
                    let w = size.width as i32;
                    let h = size.height as i32;
                    let mx = m_pos.x;
                    let my = m_pos.y;
                    let mw = m_size.width as i32;

                    match current_dock_val {
                        1 => {
                            let _ = window.set_position(tauri::Position::Physical(
                                tauri::PhysicalPosition {
                                    x: mx + (mw / 2 - w / 2),
                                    y: my + 10,
                                },
                            ));
                        }
                        2 => {
                            let _ = window.set_position(tauri::Position::Physical(
                                tauri::PhysicalPosition {
                                    x: mx + 10,
                                    y: my + 10,
                                },
                            ));
                        }
                        3 => {
                            let _ = window.set_position(tauri::Position::Physical(
                                tauri::PhysicalPosition {
                                    x: mx + mw - w - 10,
                                    y: my + 10,
                                },
                            ));
                        }
                        _ => {
                            let center_x = mx + (mw / 2) - (w / 2);
                            let center_y = my + (m_size.height as i32 / 2) - (h / 2);
                            let _ = window.set_position(tauri::Position::Physical(
                                tauri::PhysicalPosition {
                                    x: center_x,
                                    y: center_y,
                                },
                            ));
                        }
                    }
                }
            } else {
                #[cfg(windows)]
                {
                    let w = size.width as i32;
                    let h = size.height as i32;
                    let mut point = POINT::default();
                    unsafe {
                        let _ = GetCursorPos(&mut point);
                    }
                    let (ref_x, ref_y) = active_center.unwrap_or((point.x, point.y));

                    let mut target_monitor: Option<tauri::Monitor> = None;
                    if let Ok(monitors) = window.available_monitors() {
                        for m in &monitors {
                            let m_pos = m.position();
                            let m_size = m.size();
                            let mx = m_pos.x;
                            let my = m_pos.y;
                            let mw = m_size.width as i32;
                            let mh = m_size.height as i32;
                            if ref_x >= mx && ref_x < mx + mw && ref_y >= my && ref_y < my + mh {
                                target_monitor = Some(m.clone());
                                break;
                            }
                        }
                        if target_monitor.is_none() && !monitors.is_empty() {
                            target_monitor = Some(monitors[0].clone());
                        }
                    }

                    if let Some(target) = target_monitor {
                        let current = window.current_monitor().ok().flatten();
                        let is_same = current
                            .as_ref()
                            .map(|c| {
                                let c_pos = c.position();
                                let c_size = c.size();
                                let t_pos = target.position();
                                let t_size = target.size();
                                c_pos.x == t_pos.x
                                    && c_pos.y == t_pos.y
                                    && c_size.width == t_size.width
                                    && c_size.height == t_size.height
                            })
                            .unwrap_or(false);

                        if !is_same {
                            let t_pos = target.position();
                            let t_size = target.size();
                            let center_x = t_pos.x + (t_size.width as i32 - w) / 2;
                            let center_y = t_pos.y + (t_size.height as i32 - h) / 2;
                            let _ = window.set_position(tauri::Position::Physical(
                                tauri::PhysicalPosition {
                                    x: center_x,
                                    y: center_y,
                                },
                            ));
                        }
                    }
                }
            }
        }

        // Explicit activation starts inside the monitor, beyond the docking strip.
        // On X11 position writes are queued. Reading the old bounds and writing
        // them again would overwrite the move to the cursor.
        if !positioned_at_cursor {
            if let (Ok(position), Ok(size), Ok(Some(monitor))) =
                (window.outer_position(), window.outer_size(), window.current_monitor())
            {
                let origin = monitor.position();
                let available = monitor.size();
                let axis = |value: i32, origin: i32, available: u32, size: u32| {
                    let spare = available.saturating_sub(size).min(i32::MAX as u32) as i32;
                    let margin = 16.min(spare / 2);
                    value.clamp(origin + margin, origin + spare - margin)
                };
                let _ = window.set_position(tauri::PhysicalPosition::new(
                    axis(position.x, origin.x, available.width, size.width),
                    axis(position.y, origin.y, available.height, size.height),
                ));
            }
        }
        let pinned = WINDOW_PINNED.load(Ordering::Relaxed);

        // The window may have been rebuilt by `ensure_main_window` a moment ago,
        // in which case its webview has drawn nothing yet. Everything that says
        // "this window is on screen" travels into the gate rather than just
        // `show()`: the Z order below is what makes it come up the way the user
        // asked for, `NAVIGATION_ENABLED` is what the global keyboard hook gates
        // on, and `notify_main_window_shown` settles the idle countdown and
        // flushes the captures the window owes. Committing any of them early
        // means a window that is still hidden has already claimed the keyboard
        // and burned the blur / edge-dock protection window.
        let show_window = window.clone();
        let show_app = app.clone();
        let emit_app = app.clone();
        idle_destroyer::show_main_window_when_ready(app, move || {
            IS_HIDDEN.store(false, Ordering::Relaxed);

            #[cfg(target_os = "windows")]
            WindowExt::release_win_keys();
            let now = std::time::SystemTime::now()
                .duration_since(std::time::UNIX_EPOCH)
                .unwrap()
                .as_millis() as u64;
            LAST_SHOW_TIMESTAMP.store(now, Ordering::Relaxed);
            webview_memory::restore_window_memory(&show_window, "toggle-show");

            let _ = show_window.set_always_on_top(pinned);
            let _ = show_window.set_focusable(false);
            emit_pinned_if_changed(&emit_app, pinned);

            #[cfg(target_os = "windows")]
            {
                if let Ok(hwnd_raw) = show_window.hwnd() {
                    let _ = WindowExt::prevent_activation(HWND(hwnd_raw.0));
                    // Tauri owns the show itself: routing visibility through a raw
                    // `ShowWindow` left tao's own state behind, and the next hotkey
                    // press then read the window as still visible and only ever
                    // hid it. The helpers here adjust the Z order for a window that
                    // is already on screen.
                    let _ = show_window.show();
                    if pinned {
                        WindowExt::raise_topmost_no_activate(HWND(hwnd_raw.0));
                    } else {
                        WindowExt::raise_front_no_activate(HWND(hwnd_raw.0));
                    }
                } else {
                    let _ = show_window.show();
                }
            }

            #[cfg(not(windows))]
            {
                #[cfg(target_os = "linux")]
                if !dzc_platform::runtime::is_native_wayland() {
                    let _ = show_window.set_always_on_top(true);
                }
                let _ = show_window.set_focusable(true);
                let _ = show_window.show();
            }
            idle_destroyer::notify_main_window_shown(&show_app);
            let _ = set_navigation_enabled(show_app, true);
        });
    }
}

fn clear_main_navigation() {
    NAVIGATION_ENABLED.store(false, Ordering::SeqCst);
    NAVIGATION_MODE_ACTIVE.store(false, Ordering::SeqCst);
    #[cfg(target_os = "windows")]
    WindowExt::clear_main_navigation_window(None);
}

#[cfg(target_os = "windows")]
pub fn invalidate_main_navigation_snapshot() -> u64 {
    WindowExt::clear_main_navigation_window(None);
    NAVIGATION_REQUEST.fetch_add(1, Ordering::AcqRel) + 1
}

pub fn disable_main_navigation() {
    #[cfg(target_os = "windows")]
    invalidate_main_navigation_snapshot();
    clear_main_navigation();
}

#[cfg(target_os = "windows")]
fn publish_main_navigation(app: &AppHandle, request: u64) {
    if NAVIGATION_REQUEST.load(Ordering::Acquire) != request { return; }
    if !NAVIGATION_ENABLED.load(Ordering::Acquire) || IS_HIDDEN.load(Ordering::Acquire)
        || WINDOW_LIFECYCLE.load(Ordering::Acquire) != idle_destroyer::LIFECYCLE_OPEN
    {
        WindowExt::clear_main_navigation_window(None);
        return;
    }
    let hwnd = app.get_webview_window("main").and_then(|window| window.hwnd().ok());
    let Some(hwnd) = hwnd else { WindowExt::clear_main_navigation_window(None); return; };
    if !WindowExt::publish_main_navigation_window(HWND(hwnd.0)) {
        WindowExt::clear_main_navigation_window(None);
        return;
    }
    // Destroy enters Closing before revoking the snapshot. If it raced this
    // publication, revoke again; a UI callback cannot outlive a UI rebuild.
    if NAVIGATION_REQUEST.load(Ordering::Acquire) != request
        || !NAVIGATION_ENABLED.load(Ordering::Acquire)
        || WINDOW_LIFECYCLE.load(Ordering::Acquire) != idle_destroyer::LIFECYCLE_OPEN
    {
        WindowExt::clear_main_navigation_window(Some(HWND(hwnd.0)));
    }
}

#[cfg(target_os = "windows")]
pub fn refresh_main_navigation_snapshot(app: &AppHandle) {
    // Refresh a newly shown HWND without overriding a pending frontend request
    // or re-enabling navigation in an already open settings/tag panel.
    let request = NAVIGATION_REQUEST.load(Ordering::Acquire);
    let handle = app.clone();
    let _ = app.run_on_main_thread(move || {
        publish_main_navigation(&handle, request);
    });
}

#[tauri::command]
pub fn set_navigation_enabled(app_handle: AppHandle, enabled: bool) -> Result<(), String> {
    NAVIGATION_ENABLED.store(enabled, Ordering::SeqCst);
    if !enabled { NAVIGATION_MODE_ACTIVE.store(false, Ordering::SeqCst); }
    #[cfg(target_os = "windows")]
    {
        // UI-thread calls can run inline while worker calls queue. A newer
        // request invalidates both forms of older callback before publication.
        let request = invalidate_main_navigation_snapshot();
        let handle = app_handle.clone();
        app_handle.run_on_main_thread(move || publish_main_navigation(&handle, request))
            .map_err(|error| error.to_string())
    }
    #[cfg(not(target_os = "windows"))]
    {
        let _ = app_handle;
        Ok(())
    }
}

#[cfg(target_os = "windows")]
pub fn hide_main_navigation_window(app: AppHandle) {
    let handle = app.clone();
    let _ = app.run_on_main_thread(move || {
        if NAVIGATION_ENABLED.load(Ordering::Acquire)
            && !IS_HIDDEN.load(Ordering::Acquire)
            && WINDOW_LIFECYCLE.load(Ordering::Acquire) == idle_destroyer::LIFECYCLE_OPEN
            && WindowExt::main_navigation_window_is_visible()
        {
            let _ = handle.emit("navigation-action", "escape");
            let _ = hide_window_cmd(handle);
        }
    });
}

#[tauri::command]
pub fn set_navigation_mode(active: bool) -> Result<(), String> {
    NAVIGATION_MODE_ACTIVE.store(active, Ordering::SeqCst);
    Ok(())
}

/// The main webview reports that it has drawn a frame worth showing, so a window
/// rebuilt by the idle destroyer or the GPU switch can stop waiting and appear.
///
/// Only the main window calls this. Auxiliary windows acknowledge their own
/// instance readiness separately.
#[tauri::command]
pub fn notify_main_window_painted(app: AppHandle) -> Result<(), String> {
    idle_destroyer::mark_main_window_painted();
    crate::app::surface_supervisor::notify_main_shown(&app);
    Ok(())
}

#[tauri::command]
pub fn activate_window_focus(app_handle: AppHandle) -> Result<(), String> {
    let window = app_handle.get_webview_window("main").ok_or("MainWindowUnavailable")?;
    if !window.is_visible().map_err(|error| error.to_string())? { return Ok(()); }
    #[cfg(windows)]
    if WindowExt::get_foreground_window() == HWND(window.hwnd().map_err(|error| error.to_string())?.0) {
        return Ok(());
    }
    #[cfg(not(windows))]
    if window.is_focused().unwrap_or(false) { return Ok(()); }
    crate::app::surface_supervisor::invalidate(&app_handle, "disabled");
    window.set_focusable(true).map_err(|error| error.to_string())?;
    #[cfg(windows)]
    {
        let hwnd = window.hwnd().map_err(|error| error.to_string())?;
        WindowExt::allow_activation(HWND(hwnd.0))?;
        window.set_focus().map_err(|error| error.to_string())?;
        WindowExt::force_focus_window(HWND(hwnd.0));
    }
    #[cfg(not(windows))]
    window.set_focus().map_err(|error| error.to_string())?;
    Ok(())
}

#[tauri::command]
pub fn hide_window_cmd(app_handle: AppHandle) -> Result<(), String> {
    let was_focused = app_handle.get_webview_window("main")
        .is_some_and(|window| window.is_focused().unwrap_or(false));
    hide_main_window(&app_handle, was_focused)
}

pub(crate) fn hide_main_window(app_handle: &AppHandle, restore_focus: bool) -> Result<(), String> {
    // Outside the `if let` on purpose: a hide is the user closing the window, so
    // it has to reach a show that is still waiting even when there is no window
    // to hide yet.
    idle_destroyer::cancel_pending_show();
    if let Some(window) = app_handle.get_webview_window("main") {
        #[cfg(target_os = "windows")]
        if restore_focus { WindowExt::release_win_keys(); }
        let _ = window.set_focusable(false);
        let _ = window.hide();
        webview_memory::lower_window_memory(&window, "command-hide");
        idle_destroyer::mark_hidden();
        hide_compact_preview_window(app_handle);
        NAVIGATION_ENABLED.store(false, Ordering::SeqCst);
        NAVIGATION_MODE_ACTIVE.store(false, Ordering::SeqCst);
        if restore_focus { let _ = restore_last_focus(app_handle.clone()); }
    }
    Ok(())
}

/// Commit a Quick-Paste handoff on the UI thread without restoring external focus.
/// The route lock covers only pending-show cancellation, never native window calls.
pub(crate) fn hide_main_for_quick_paste(
    app: &AppHandle, revision: u64, deadline: std::time::Instant,
    queue_open: impl FnOnce() -> bool,
) -> Result<(), String> {
    if !idle_destroyer::runs_on_main_thread() { return Err("QuickPasteUiThreadRequired".into()); }
    crate::app::surface_supervisor::commit_main_handoff(app, revision, deadline, queue_open)?;
    if !crate::app::surface_supervisor::route_current(app, revision) {
        return Err("SurfaceDisplayCancelled".into());
    }
    if let Some(main) = app.get_webview_window("main") {
        release_win_keys();
        let _ = main.set_focusable(false);
        main.hide().map_err(|error| error.to_string())?;
        webview_memory::lower_window_memory(&main, "quick-paste-hide-main");
    }
    idle_destroyer::mark_hidden();
    hide_compact_preview_window(app);
    disable_main_navigation();
    Ok(())
}

#[tauri::command]
pub fn toggle_window_cmd(app_handle: AppHandle) -> Result<(), String> {
    toggle_window(&app_handle);
    Ok(())
}

#[tauri::command]
pub fn focus_clipboard_window(app_handle: AppHandle) -> Result<(), String> {
    if !idle_destroyer::ensure_main_window(&app_handle) {
        return Err("Main window is still being recreated".to_string());
    }
    if let Some(window) = app_handle.get_webview_window("main") {
        webview_memory::restore_window_memory(&window, "focus-show");
        let _ = window.set_focusable(true);
        #[cfg(target_os = "linux")]
        if IS_HIDDEN.load(Ordering::Acquire) && dzc_platform::runtime::is_native_wayland() {
            idle_destroyer::show_main_window_from_edge(&app_handle, None, false, "wayland-edge-dock-focus");
            return Ok(());
        }
        // Same gate as the hotkey path: this command can be the one that ran
        // straight after a rebuild, and focusing a window that has not drawn
        // flashes it just the same.
        let show_window = window.clone();
        let notify_app = app_handle.clone();
        idle_destroyer::show_main_window_when_ready(&app_handle, move || {
            let _ = show_window.show();
            idle_destroyer::notify_main_window_shown(&notify_app);

            #[cfg(windows)]
            {
                if let Ok(hwnd_raw) = show_window.hwnd() {
                    let _ = WindowExt::allow_activation(HWND(hwnd_raw.0));
                    let _ = show_window.set_focus();
                    WindowExt::force_focus_window(HWND(hwnd_raw.0));
                    return;
                }
            }
            let _ = show_window.set_focus();
        });
        Ok(())
    } else {
        Err("Main window not found".to_string())
    }
}

/// Hand focus back to whatever window was in front before dezirclip took it.
///
/// Runs on its own thread. Global hotkey callbacks are dispatched inline from
/// the hotkey window procedure, and that window is created during the Tauri
/// setup hook on the main thread, so `WM_HOTKEY` messages arrive on the event
/// loop itself. Measured cost of doing it inline: every window hide froze the
/// main thread for 62 ms, and a hotkey pressed inside that window was served
/// 66 ms late. The settle wait has to stay — it lets the foreground transition
/// land — but it never needed the caller to stand still for it. No call site
/// reads the result: the two Rust callers discard it and the frontend one only
/// flips a local ref.
#[tauri::command]
pub fn restore_last_focus(_app_handle: AppHandle) -> Result<(), String> {
    std::thread::spawn(|| {
        #[cfg(windows)]
        {
            if !WindowExt::can_restore_last_focus() { return; }
            let last_hwnd_val = LAST_ACTIVE_HWND.load(Ordering::Relaxed);
            if last_hwnd_val == 0 {
                return;
            }
            WindowExt::force_focus_window(HWND(last_hwnd_val as _));
            std::thread::sleep(std::time::Duration::from_millis(60));
        }

        #[cfg(target_os = "linux")]
        {
            let _ = crate::infrastructure::linux_api::window_tracker::restore_last_focus();
        }
    });
    Ok(())
}

pub fn release_win_keys() {
    #[cfg(target_os = "windows")]
    WindowExt::release_win_keys();
}

pub fn is_main_window_focused() -> bool {
    IS_MAIN_WINDOW_FOCUSED.load(Ordering::Relaxed)
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::atomic::AtomicU64;

    #[test]
    fn window_toggle_cooldown_accepts_first_toggle() {
        let last_toggle = AtomicU64::new(0);

        let accepted = should_accept_window_toggle(&last_toggle, 1_000);

        assert!(accepted);
        assert_eq!(last_toggle.load(Ordering::Relaxed), 1_000);
    }

    #[test]
    fn window_toggle_cooldown_rejects_reentrant_toggle() {
        let last_toggle = AtomicU64::new(1_000);

        let accepted = should_accept_window_toggle(&last_toggle, 1_250);

        assert!(!accepted);
        assert_eq!(last_toggle.load(Ordering::Relaxed), 1_000);
    }

    #[test]
    fn window_toggle_cooldown_accepts_after_window_expires() {
        let last_toggle = AtomicU64::new(1_000);

        let accepted = should_accept_window_toggle(&last_toggle, 1_500);

        assert!(accepted);
        assert_eq!(last_toggle.load(Ordering::Relaxed), 1_500);
    }

    #[test]
    fn test_set_position_throttled() {
        let last_toggle = AtomicU64::new(0);

        let first = should_accept_window_toggle(&last_toggle, 1_000);
        assert!(first);
        assert_eq!(last_toggle.load(Ordering::Relaxed), 1_000);

        let second = should_accept_window_toggle(&last_toggle, 1_004);
        assert!(!second);
        assert_eq!(last_toggle.load(Ordering::Relaxed), 1_000);

        let third = should_accept_window_toggle(&last_toggle, 1_008);
        assert!(!third);
        assert_eq!(last_toggle.load(Ordering::Relaxed), 1_000);

        let fourth = should_accept_window_toggle(&last_toggle, 1_016);
        assert!(!fourth);
        assert_eq!(last_toggle.load(Ordering::Relaxed), 1_000);

        let fifth = should_accept_window_toggle(&last_toggle, 1_600);
        assert!(fifth);
        assert_eq!(last_toggle.load(Ordering::Relaxed), 1_600);
    }
}
