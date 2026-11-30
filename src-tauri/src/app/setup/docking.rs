use crate::app_state::SettingsState;
use crate::global_state::*;
#[cfg(target_os = "windows")]
use dzc_core::api::HistoryService;
use std::sync::atomic::Ordering;
use tauri::{AppHandle, Emitter, Manager};
#[cfg(target_os = "windows")]
use windows::Win32::{
    Foundation::{HWND, POINT, RECT},
    UI::{
        Input::KeyboardAndMouse::GetAsyncKeyState,
        WindowsAndMessaging::{GetCursorPos, GetWindowRect, GWL_EXSTYLE, WS_EX_NOACTIVATE},
    },
};

fn compact_preview_visible(app: &AppHandle) -> bool {
    app.get_webview_window("compact-preview").is_some_and(|preview| preview.is_visible().unwrap_or(false))
}

#[cfg(target_os = "windows")]
pub(super) fn start_edge_docking_monitor(app_handle: AppHandle) {
    std::thread::spawn(move || {
        loop {
            std::thread::sleep(std::time::Duration::from_millis(150));

            let settings = match app_handle.try_state::<SettingsState>() {
                Some(s) => s,
                None => continue,
            };

            if !settings.edge_docking.load(Ordering::Relaxed) {
                if IS_HIDDEN.load(Ordering::Relaxed) {
                    if app_handle.get_webview_window("main").is_some() {
                        crate::app::idle_destroyer::show_main_window_from_edge(
                            &app_handle, None, false, "edge-docking-disabled-show",
                        );
                    }
                }
                continue;
            }

            if let Some(window) = app_handle.get_webview_window("main") {
                // Skip if window is minimized
                if window.is_minimized().unwrap_or(false) {
                    continue;
                }

                let is_window_visible = window.is_visible().unwrap_or(true);
                let is_hidden_by_edge = IS_HIDDEN.load(Ordering::Relaxed);

                // Skip edge docking checks if window was hidden by other mechanisms (paste, blur, etc.)
                if !is_window_visible && !is_hidden_by_edge {
                    continue;
                }

                let last_show = LAST_SHOW_TIMESTAMP.load(Ordering::Relaxed);
                let now = std::time::SystemTime::now()
                    .duration_since(std::time::UNIX_EPOCH)
                    .unwrap()
                    .as_millis() as u64;

                // While the clipboard window is actively shown via hotkey navigation,
                // avoid immediate auto-docking right after showing.
                if !is_hidden_by_edge
                    && NAVIGATION_ENABLED.load(Ordering::SeqCst)
                    && now.saturating_sub(last_show) < 800
                {
                    continue;
                }

                // Grace period after showing to prevent immediate re-dock
                if now.saturating_sub(last_show) < 500 {
                    continue;
                }

                let mut rect = RECT::default();
                let hwnd = match window.hwnd() {
                    Ok(h) => h,
                    Err(_) => continue,
                };
                unsafe {
                    let _ = GetWindowRect(HWND(hwnd.0), &mut rect);
                }

                let mut point = POINT::default();
                unsafe {
                    let _ = GetCursorPos(&mut point);
                }

                // Get current monitor info and validate
                let monitor = match window.current_monitor() {
                    Ok(Some(m)) => m,
                    _ => continue,
                };
                let screen_size = monitor.size();
                let screen_pos = monitor.position();

                // Calculate monitor boundaries
                let screen_left = screen_pos.x;
                let screen_top = screen_pos.y;
                let screen_right = screen_pos.x + screen_size.width as i32;
                let screen_bottom = screen_pos.y + screen_size.height as i32;

                // When hidden, check if mouse is near the edge sliver
                let threshold = 5;
                let is_mouse_near_edge = if is_hidden_by_edge {
                    let current_dock = CURRENT_DOCK.load(Ordering::Relaxed);
                    match current_dock {
                        1 => {
                            point.y <= screen_top + threshold
                                && point.x >= rect.left
                                && point.x <= rect.right
                        } // Top
                        2 => {
                            point.x <= screen_left + threshold
                                && point.y >= rect.top
                                && point.y <= rect.bottom
                        } // Left
                        3 => {
                            point.x >= screen_right - threshold
                                && point.y >= rect.top
                                && point.y <= rect.bottom
                        } // Right
                        _ => false,
                    }
                } else {
                    false
                };

                let is_mouse_in = if is_hidden_by_edge {
                    is_mouse_near_edge
                } else {
                    point.x >= rect.left
                        && point.x <= rect.right
                        && point.y >= rect.top
                        && point.y <= rect.bottom
                };

                // Ensure window is actually on this monitor
                let window_center_x = (rect.left + rect.right) / 2;
                let window_center_y = (rect.top + rect.bottom) / 2;
                let is_on_current_monitor = window_center_x >= screen_left
                    && window_center_x < screen_right
                    && window_center_y >= screen_top
                    && window_center_y < screen_bottom;

                if !is_hidden_by_edge && !is_on_current_monitor {
                    if IS_HIDDEN.load(Ordering::Relaxed) {
                        IS_HIDDEN.store(false, Ordering::Relaxed);
                        CURRENT_DOCK.store(0, Ordering::Relaxed);
                    }
                    continue;
                }

                let hide_size = 3;

                let mut dock = DockPosition::None;
                if rect.top <= screen_top + threshold {
                    dock = DockPosition::Top;
                } else if rect.left <= screen_left + threshold {
                    dock = DockPosition::Left;
                } else if rect.right >= screen_right - threshold {
                    dock = DockPosition::Right;
                }

                if is_hidden_by_edge {
                    if is_mouse_in {
                        let current_dock = CURRENT_DOCK.load(Ordering::Relaxed);
                        let dock_actual = match current_dock {
                            1 => DockPosition::Top,
                            2 => DockPosition::Left,
                            3 => DockPosition::Right,
                            _ => DockPosition::None,
                        };

                        if dock_actual != DockPosition::None {
                            let target = match dock_actual {
                                DockPosition::Top => Some(tauri::PhysicalPosition::new(rect.left, screen_top)),
                                DockPosition::Left => Some(tauri::PhysicalPosition::new(screen_left, rect.top)),
                                DockPosition::Right => Some(tauri::PhysicalPosition::new(screen_right - (rect.right - rect.left), rect.top)),
                                _ => None,
                            };
                            crate::app::idle_destroyer::show_main_window_from_edge(
                                &app_handle, target, false, "edge-dock-show",
                            );
                        }
                    }
                } else if dock != DockPosition::None {
                    // Don't dock while dragging (Left Mouse Button down)
                    let is_lbutton_down = unsafe { (GetAsyncKeyState(0x01) as u16 & 0x8000) != 0 };
                    if is_mouse_in || is_lbutton_down || compact_preview_visible(&app_handle) {
                        continue;
                    }

                    if !IS_HIDDEN.load(Ordering::Relaxed) {
                        // Auto-enable pin only when docking occurs (runtime only, no DB write)
                        if !WINDOW_PINNED.load(Ordering::Relaxed) {
                            WINDOW_PINNED.store(true, Ordering::Relaxed);
                            let _ = window.set_always_on_top(true);
                            let _ = window.set_focusable(false);
                            #[cfg(windows)]
                            if let Ok(hwnd) = window.hwnd() {
                                unsafe {
                                    let ex_style =
                                        windows::Win32::UI::WindowsAndMessaging::GetWindowLongPtrW(
                                            HWND(hwnd.0),
                                            GWL_EXSTYLE,
                                        );
                                    let _ =
                                        windows::Win32::UI::WindowsAndMessaging::SetWindowLongPtrW(
                                            HWND(hwnd.0),
                                            GWL_EXSTYLE,
                                            ex_style | WS_EX_NOACTIVATE.0 as isize,
                                        );
                                }
                            }
                            let _ = app_handle.emit("window-pinned-changed", true);
                        }

                        let window_height = rect.bottom - rect.top;
                        let window_width = rect.right - rect.left;
                        match dock {
                            DockPosition::Top => {
                                let _ = window.set_position(tauri::PhysicalPosition::new(
                                    rect.left,
                                    screen_top - window_height + hide_size,
                                ));
                                CURRENT_DOCK.store(1, Ordering::Relaxed);
                            }
                            DockPosition::Left => {
                                let _ = window.set_position(tauri::PhysicalPosition::new(
                                    screen_left - window_width + hide_size,
                                    rect.top,
                                ));
                                CURRENT_DOCK.store(2, Ordering::Relaxed);
                            }
                            DockPosition::Right => {
                                let _ = window.set_position(tauri::PhysicalPosition::new(
                                    screen_right - hide_size,
                                    rect.top,
                                ));
                                CURRENT_DOCK.store(3, Ordering::Relaxed);
                            }
                            _ => {}
                        }
                        crate::app::webview_memory::lower_window_memory(&window, "edge-dock-hide");
                        IS_HIDDEN.store(true, Ordering::Relaxed);
                    }
                } else if IS_HIDDEN.load(Ordering::Relaxed) {
                    IS_HIDDEN.store(false, Ordering::Relaxed);
                    CURRENT_DOCK.store(0, Ordering::Relaxed);

                    // Restore pinned state based on user setting when undocked
                    let mut user_pinned = WINDOW_PINNED.load(Ordering::Relaxed);
                    if let Some(db_state) = app_handle.try_state::<HistoryService>() {
                        if let Ok(pinned) = db_state.window_pinned() {
                            user_pinned = pinned;
                        }
                    }

                    let prev = WINDOW_PINNED.swap(user_pinned, Ordering::Relaxed);
                    if prev != user_pinned {
                        let _ = window.set_always_on_top(user_pinned);
                        let _ = window.set_focusable(!user_pinned);
                        #[cfg(windows)]
                        if let Ok(hwnd) = window.hwnd() {
                            unsafe {
                                let ex_style =
                                    windows::Win32::UI::WindowsAndMessaging::GetWindowLongPtrW(
                                        HWND(hwnd.0),
                                        GWL_EXSTYLE,
                                    );
                                let next = if user_pinned {
                                    ex_style | WS_EX_NOACTIVATE.0 as isize
                                } else {
                                    ex_style & !(WS_EX_NOACTIVATE.0 as isize)
                                };
                                let _ = windows::Win32::UI::WindowsAndMessaging::SetWindowLongPtrW(
                                    HWND(hwnd.0),
                                    GWL_EXSTYLE,
                                    next,
                                );
                            }
                        }
                        let _ = app_handle.emit("window-pinned-changed", user_pinned);
                    }
                }
            }
        }
    });
}

#[cfg(target_os = "linux")]
#[derive(Clone, Copy)]
struct X11Dock {
    side: i32,
    position: tauri::PhysicalPosition<i32>,
    strip: (i32, i32, i32, i32),
    armed: bool,
}

#[cfg(target_os = "linux")]
impl X11Dock {
    fn contains(self, x: f64, y: f64) -> bool {
        let (left, top, right, bottom) = self.strip;
        (f64::from(left)..f64::from(right)).contains(&x)
            && (f64::from(top)..f64::from(bottom)).contains(&y)
    }
}

#[cfg(target_os = "linux")]
static X11_DOCK: std::sync::Mutex<Option<X11Dock>> = std::sync::Mutex::new(None);

#[cfg(target_os = "linux")]
pub(crate) fn x11_docked_position() -> Option<tauri::PhysicalPosition<i32>> {
    X11_DOCK.lock().ok()?.as_ref().map(|dock| dock.position)
}

#[cfg(target_os = "linux")]
pub(crate) fn park_x11_docked_window(app: &AppHandle, window: &tauri::WebviewWindow) -> bool {
    if dzc_platform::runtime::is_native_wayland()
        || !app.state::<SettingsState>().edge_docking.load(Ordering::Relaxed)
    {
        return false;
    }
    let Some(mut dock) = x11_dock(window) else { return false; };
    dock.armed = app.cursor_position().is_ok_and(|point| !dock.contains(point.x, point.y));

    // Store the visible geometry before unmapping. X11 window managers are
    // free to forget a hidden window's position, and the WebView can be freed.
    if let Ok(mut saved) = X11_DOCK.lock() {
        *saved = Some(dock);
    } else {
        return false;
    }
    CURRENT_DOCK.store(dock.side, Ordering::Relaxed);
    IS_HIDDEN.store(true, Ordering::Release);
    if window.hide().is_err() {
        IS_HIDDEN.store(false, Ordering::Release);
        return false;
    }
    if !WINDOW_PINNED.swap(true, Ordering::Relaxed) {
        let _ = window.set_always_on_top(true);
        let _ = app.emit("window-pinned-changed", true);
    }
    let _ = window.set_focusable(false);
    NAVIGATION_ENABLED.store(false, Ordering::SeqCst);
    NAVIGATION_MODE_ACTIVE.store(false, Ordering::SeqCst);
    crate::app::webview_memory::lower_window_memory(window, "linux-edge-dock-hide");
    crate::app::idle_destroyer::mark_hidden();
    true
}

#[cfg(target_os = "linux")]
fn x11_dock(window: &tauri::WebviewWindow) -> Option<X11Dock> {
    let position = window.outer_position().ok()?;
    let size = window.outer_size().ok()?;
    let monitor = window.current_monitor().ok()??;
    let origin = monitor.position();
    let screen = monitor.size();
    let (right, bottom) = (origin.x + screen.width as i32, origin.y + screen.height as i32);
    let (win_right, win_bottom) = (position.x + size.width as i32, position.y + size.height as i32);
    let (x0, y0) = (position.x.max(origin.x), position.y.max(origin.y));
    let (x1, y1) = (win_right.min(right), win_bottom.min(bottom));
    if x0 >= x1 || y0 >= y1 {
        return None;
    }
    let edge = 5;
    let (side, x, y, strip) = if position.y.abs_diff(origin.y) <= edge {
        (1, position.x, origin.y, (x0, origin.y, x1, origin.y + edge as i32))
    } else if position.x.abs_diff(origin.x) <= edge {
        (2, origin.x, position.y, (origin.x, y0, origin.x + edge as i32, y1))
    } else if win_right.abs_diff(right) <= edge {
        (3, right - size.width as i32, position.y, (right - edge as i32, y0, right, y1))
    } else {
        return None;
    };
    Some(X11Dock { side, position: tauri::PhysicalPosition::new(x, y), strip, armed: false })
}

#[cfg(target_os = "linux")]
pub(super) fn start_edge_docking_monitor(app: AppHandle) {
    use std::{thread, time::Duration};
    use x11rb::{
        connection::Connection,
        protocol::xproto::{ConnectionExt, KeyButMask},
    };

    thread::spawn(move || {
        let Ok((conn, screen)) = x11rb::connect(None) else { return; };
        let Some(screen) = conn.setup().roots.get(screen) else { return; };
        let root = screen.root;

        loop {
            thread::sleep(Duration::from_millis(150));
            let Some(settings) = app.try_state::<SettingsState>() else { continue; };
            let enabled = settings.edge_docking.load(Ordering::Relaxed);
            let hidden = IS_HIDDEN.load(Ordering::Acquire);
            if hidden && !enabled {
                crate::app::idle_destroyer::show_main_window_from_edge(
                    &app, x11_docked_position(), false, "linux-edge-docking-disabled-show",
                );
            }
            if !enabled {
                continue;
            }
            let Ok(cookie) = conn.query_pointer(root) else { continue; };
            let Ok(pointer) = cookie.reply() else { continue; };
            if pointer.mask.intersects(KeyButMask::BUTTON1 | KeyButMask::BUTTON2 | KeyButMask::BUTTON3) {
                continue;
            }
            let (x, y) = (f64::from(pointer.root_x), f64::from(pointer.root_y));
            if hidden {
                let position = X11_DOCK.lock().ok().and_then(|mut saved| {
                    let dock = saved.as_mut()?;
                    let inside = dock.contains(x, y);
                    if !inside {
                        dock.armed = true;
                    }
                    (inside && dock.armed).then_some(dock.position)
                });
                if let Some(position) = position {
                    crate::app::idle_destroyer::show_main_window_from_edge(
                        &app, Some(position), true, "linux-edge-dock-show",
                    );
                }
                continue;
            }
            let Some(window) = app.get_webview_window("main") else { continue; };
            if !window.is_visible().unwrap_or(false) || window.is_minimized().unwrap_or(false)
                || window.is_maximized().unwrap_or(false) || window.is_fullscreen().unwrap_or(false)
                || compact_preview_visible(&app)
            {
                continue;
            }
            let last_show = LAST_SHOW_TIMESTAMP.load(Ordering::Relaxed);
            let now = std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH)
                .unwrap_or_default().as_millis() as u64;
            if now.saturating_sub(last_show) < 800 {
                continue;
            }
            let (Ok(position), Ok(size)) = (window.outer_position(), window.outer_size()) else { continue; };
            let within_window = (f64::from(position.x)..f64::from(position.x) + f64::from(size.width)).contains(&x)
                && (f64::from(position.y)..f64::from(position.y) + f64::from(size.height)).contains(&y);
            if !within_window {
                park_x11_docked_window(&app, &window);
            }
        }
    });
}
