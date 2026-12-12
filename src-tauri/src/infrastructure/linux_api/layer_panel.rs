//! GTK layer surfaces are optional on native Wayland desktops.
use gtk::glib::object::ObjectType;
use gtk::prelude::*;
use libloading::Library;
use std::{cell::RefCell, ffi::c_int, rc::Rc, sync::OnceLock, time::Duration};

type GtkWindow = *mut gtk::ffi::GtkWindow;

struct LayerApi {
    _lib: Library,
    supported: unsafe extern "C" fn() -> c_int,
    protocol_version: unsafe extern "C" fn() -> u32,
    initialize: unsafe extern "C" fn(GtkWindow),
    is_layer: unsafe extern "C" fn(GtkWindow) -> c_int,
    layer: unsafe extern "C" fn(GtkWindow, c_int),
    zone: unsafe extern "C" fn(GtkWindow, c_int),
    keyboard: unsafe extern "C" fn(GtkWindow, c_int),
    monitor: unsafe extern "C" fn(GtkWindow, *mut gtk::gdk::ffi::GdkMonitor),
    anchor: unsafe extern "C" fn(GtkWindow, c_int, c_int),
    margin: unsafe extern "C" fn(GtkWindow, c_int, c_int),
    get_anchor: unsafe extern "C" fn(GtkWindow, c_int) -> c_int,
    get_margin: unsafe extern "C" fn(GtkWindow, c_int) -> c_int,
}

impl LayerApi {
    fn load() -> Option<Self> {
        // The process retains the loaded library for the lifetime of these
        // pointers. Signatures come from the GTK3 Layer Shell C header.
        unsafe {
            let library = Library::new("libgtk-layer-shell.so.0").ok()?;
            Some(Self {
                supported: *library.get(b"gtk_layer_is_supported\0").ok()?,
                protocol_version: *library.get(b"gtk_layer_get_protocol_version\0").ok()?,
                initialize: *library.get(b"gtk_layer_init_for_window\0").ok()?,
                is_layer: *library.get(b"gtk_layer_is_layer_window\0").ok()?,
                layer: *library.get(b"gtk_layer_set_layer\0").ok()?,
                zone: *library.get(b"gtk_layer_set_exclusive_zone\0").ok()?,
                keyboard: *library.get(b"gtk_layer_set_keyboard_mode\0").ok()?,
                monitor: *library.get(b"gtk_layer_set_monitor\0").ok()?,
                anchor: *library.get(b"gtk_layer_set_anchor\0").ok()?,
                margin: *library.get(b"gtk_layer_set_margin\0").ok()?,
                get_anchor: *library.get(b"gtk_layer_get_anchor\0").ok()?,
                get_margin: *library.get(b"gtk_layer_get_margin\0").ok()?,
                _lib: library,
            })
        }
    }

    fn get() -> Option<&'static Self> {
        static API: OnceLock<Option<LayerApi>> = OnceLock::new();
        API.get_or_init(Self::load).as_ref()
    }
}

const OVERLAY: c_int = 3;
const KEYBOARD_NONE: c_int = 0;
const KEYBOARD_EXCLUSIVE: c_int = 1;
const KEYBOARD_ON_DEMAND: c_int = 2;
const QUICK_SEARCH_FOCUS: &str = "dezirclip-quick-search-focus";
const LEFT: c_int = 0;
const TOP: c_int = 2;

pub(crate) struct LayerPanel {
    api: &'static LayerApi,
    window: gtk::Window,
}

#[derive(Default)]
struct LayerObstructions {
    selector_depth: usize,
    dialogs: std::collections::HashSet<u32>,
}

impl LayerObstructions {
    fn is_empty(&self) -> bool {
        self.selector_depth == 0 && self.dialogs.is_empty()
    }
}

impl LayerPanel {
    pub(crate) fn supported() -> bool {
        LayerApi::get().is_some_and(|api| unsafe { (api.supported)() != 0 })
    }

    /// The compositor chooses the output under the pointer for a new layer.
    /// Its pointer-enter event supplies output-local coordinates.
    pub(crate) fn probe_pointer(
        callback: impl FnOnce(Option<(gtk::gdk::Monitor, f64, f64)>) + 'static,
    ) {
        let Some(api) = LayerApi::get().filter(|api| unsafe { (api.supported)() != 0 }) else {
            callback(None);
            return;
        };
        let probe = gtk::Window::new(gtk::WindowType::Toplevel);
        let Some(visual) = WidgetExt::screen(&probe).and_then(|screen| screen.rgba_visual()) else {
            callback(None);
            return;
        };
        probe.set_visual(Some(&visual));
        probe.set_app_paintable(true);
        probe.set_decorated(false);
        probe.connect_draw(|_, context| {
            context.set_operator(gtk::cairo::Operator::Source);
            context.set_source_rgba(0.0, 0.0, 0.0, 0.0);
            let _ = context.paint();
            gtk::glib::Propagation::Stop
        });
        probe.add_events(gtk::gdk::EventMask::ENTER_NOTIFY_MASK);
        let handle = probe.as_ptr();
        unsafe {
            (api.initialize)(handle);
            (api.layer)(handle, OVERLAY);
            (api.zone)(handle, -1);
            for edge in 0..4 {
                (api.anchor)(handle, edge, 1);
            }
        }

        let completion = Rc::new(RefCell::new(Some(callback)));
        let on_enter = completion.clone();
        probe.connect_enter_notify_event(move |probe, event| {
            if let Some(window) = probe.window() {
                if let Some(monitor) = probe.display().monitor_at_window(&window) {
                    let result = on_enter.borrow_mut().take();
                    if let Some(complete) = result {
                        let (x, y) = event.position();
                        probe.hide();
                        complete(Some((monitor, x, y)));
                    }
                }
            }
            gtk::glib::Propagation::Proceed
        });
        probe.show();
        gtk::glib::timeout_add_local_once(Duration::from_millis(120), move || {
            probe.close();
            if let Some(complete) = completion.borrow_mut().take() {
                complete(None);
            }
        });
    }

    /// Must be called on the GTK main thread, before first presentation.
    pub(crate) fn prepare(webview: &tauri::WebviewWindow) -> Option<Self> {
        let quick_paste = webview.label() == "quick-paste";
        let bind_ring_pointer = quick_paste && Self::existing(webview).is_none();
        let keyboard = if quick_paste { KEYBOARD_NONE } else { KEYBOARD_EXCLUSIVE };
        let panel = Self::initialize(webview, keyboard)?;
        if quick_paste {
            // The GTK window owns the current search grant. Preparation always
            // starts a new, passive presentation.
            unsafe { panel.window.steal_data::<bool>(QUICK_SEARCH_FOCUS) };
        }
        if bind_ring_pointer {
            use tauri::{Emitter, Manager};
            let app = webview.app_handle().clone();
            panel.window.add_events(gtk::gdk::EventMask::ENTER_NOTIFY_MASK | gtk::gdk::EventMask::LEAVE_NOTIFY_MASK);
            let entered = app.clone();
            panel.window.connect_enter_notify_event(move |_, event| {
                if event.mode() == gtk::gdk::CrossingMode::Normal && event.detail() != gtk::gdk::NotifyType::Inferior {
                    let _ = entered.emit_to("quick-paste", "quick-paste-pointer-inside", true);
                }
                gtk::glib::Propagation::Proceed
            });
            let api = panel.api;
            panel.window.connect_leave_notify_event(move |window, event| {
                if event.mode() == gtk::gdk::CrossingMode::Normal && event.detail() != gtk::gdk::NotifyType::Inferior
                    && !event.state().contains(gtk::gdk::ModifierType::BUTTON1_MASK)
                {
                    if unsafe { window.steal_data::<bool>(QUICK_SEARCH_FOCUS) }.is_some() {
                        let panel = Self { api, window: window.clone() };
                        panel.release_quick_paste_keyboard();
                    }
                    let _ = app.emit_to("quick-paste", "quick-paste-pointer-inside", false);
                }
                gtk::glib::Propagation::Proceed
            });
        }
        Some(panel)
    }

    pub(crate) fn set_quick_paste_keyboard(&self, enabled: bool, search: bool) {
        unsafe { self.window.steal_data::<bool>(QUICK_SEARCH_FOCUS) };
        if enabled && search {
            unsafe { self.window.set_data(QUICK_SEARCH_FOCUS, true) };
        }
        let keyboard = if enabled { KEYBOARD_EXCLUSIVE } else { KEYBOARD_NONE };
        unsafe { (self.api.keyboard)(self.pointer(), keyboard) };
    }

    pub(crate) fn release_quick_paste_keyboard(&self) {
        let remap = self.window.is_active() && self.window.is_mapped();
        // Sway can clear focus on EXCLUSIVE -> ON_DEMAND immediately, and
        // KWin can retain focus on EXCLUSIVE -> NONE until unmap. Refresh a
        // focused layer in place to release its grant without losing the panel.
        if remap { self.window.hide(); }
        self.window.set_accept_focus(false);
        self.set_quick_paste_keyboard(false, false);
        if remap { self.window.show(); }
    }

    pub(crate) fn prepare_history(webview: &tauri::WebviewWindow) -> Option<Self> {
        let window = webview.gtk_window().ok()?;
        window.set_decorated(false);
        window.set_skip_taskbar_hint(true);
        let panel = Self::prepare(webview)?;
        let api = panel.api;
        window.connect_map(move |window| {
            // A new map can be initiated by a global shortcut without a
            // Wayland activation token from a regular toplevel.
            unsafe { (api.keyboard)(window.upcast_ref::<gtk::Window>().as_ptr(), KEYBOARD_EXCLUSIVE) };
        });
        if unsafe { (api.protocol_version)() } >= 4 {
            window.connect_focus_in_event(move |window, _| {
                // Once raised, let a click on another app take back focus.
                unsafe { (api.keyboard)(window.upcast_ref::<gtk::Window>().as_ptr(), KEYBOARD_ON_DEMAND) };
                gtk::glib::Propagation::Proceed
            });
        }
        Some(panel)
    }

    /// Keep the clipboard layer behind the fullscreen selector for exactly its map lifetime.
    pub(crate) fn bind_region_selector_stack(selector: &tauri::WebviewWindow) {
        use tauri::Manager;
        let Ok(window) = selector.gtk_window() else { return; };
        let app = selector.app_handle().clone();
        let visible = app.clone();
        window.connect_map(move |_| Self::set_history_behind_selector(&visible, true));
        window.connect_unmap(move |_| Self::set_history_behind_selector(&app, false));
    }

    fn set_history_behind_selector(app: &tauri::AppHandle, behind: bool) {
        use tauri::Manager;
        let Some(main) = app.get_webview_window("main").and_then(|window| Self::existing(&window)) else {
            return;
        };
        main.update_obstructions(|state| {
            if behind {
                state.selector_depth += 1;
            } else {
                state.selector_depth = state.selector_depth.saturating_sub(1);
            }
        });
    }

    pub(crate) fn begin_dialog(webview: &tauri::WebviewWindow) -> Option<u32> {
        use std::sync::atomic::{AtomicU32, Ordering};
        static NEXT: AtomicU32 = AtomicU32::new(1);
        let panel = Self::existing(webview)?;
        let id = NEXT.fetch_add(1, Ordering::Relaxed);
        panel.update_obstructions(|state| {
            state.dialogs.insert(id);
        });
        Some(id)
    }

    pub(crate) fn end_dialog(webview: &tauri::WebviewWindow, id: u32) {
        if let Some(panel) = Self::existing(webview) {
            panel.update_obstructions(|state| {
                state.dialogs.remove(&id);
            });
        }
    }

    pub(crate) fn reset_dialogs(webview: &tauri::WebviewWindow) {
        if let Some(panel) = Self::existing(webview) {
            panel.update_obstructions(|state| state.dialogs.clear());
        }
    }

    fn update_obstructions(&self, change: impl FnOnce(&mut LayerObstructions)) {
        const BOTTOM_LAYER: c_int = 1;
        const OBSTRUCTIONS: &str = "dezirclip-layer-obstructions";
        // GtkWindow owns this data. All of its access runs on the GTK main thread.
        let mut state = unsafe {
            self.window.steal_data::<LayerObstructions>(OBSTRUCTIONS).unwrap_or_default()
        };
        let was_clear = state.is_empty();
        change(&mut state);
        let clear = state.is_empty();
        if !clear {
            unsafe { self.window.set_data(OBSTRUCTIONS, state); }
        }
        if clear != was_clear {
            let layer = if clear { OVERLAY } else { BOTTOM_LAYER };
            unsafe { (self.api.layer)(self.pointer(), layer); }
            self.window.queue_draw();
        }
    }

    pub(crate) fn cover_output_without_input(webview: &tauri::WebviewWindow) -> Option<Self> {
        let panel = Self::initialize(webview, 0)?;
        let window = panel.pointer();
        // Let the compositor choose the output and fill it without using global coordinates.
        for edge in 0..4 {
            unsafe { (panel.api.anchor)(window, edge, 1) };
        }
        Some(panel)
    }

    fn initialize(webview: &tauri::WebviewWindow, keyboard: c_int) -> Option<Self> {
        Self::initialize_window(webview.gtk_window().ok()?.upcast(), keyboard)
    }

    fn initialize_window(window: gtk::Window, keyboard: c_int) -> Option<Self> {
        let panel = Self { api: LayerApi::get()?, window };
        let window = panel.pointer();
        // These calls use a live GtkWindow on its owning thread. Setting a
        // layer role is legal only before the Wayland toplevel is realized.
        unsafe {
            if (panel.api.is_layer)(window) == 0 {
                if panel.window.is_realized() || (panel.api.supported)() == 0 {
                    return None;
                }
                (panel.api.initialize)(window);
                (panel.api.layer)(window, OVERLAY);
                // Use the output edges, including the space reserved by a bar.
                (panel.api.zone)(window, -1);
            }
            (panel.api.keyboard)(window, keyboard);
        }
        Some(panel)
    }

    pub(crate) fn existing(webview: &tauri::WebviewWindow) -> Option<Self> {
        let panel = Self {
            api: LayerApi::get()?,
            window: webview.gtk_window().ok()?.upcast(),
        };
        // Same GTK main-thread ownership as prepare.
        (unsafe { (panel.api.is_layer)(panel.pointer()) } != 0).then_some(panel)
    }

    fn pointer(&self) -> GtkWindow {
        self.window.as_ptr()
    }

    pub(crate) fn widget(&self) -> &gtk::Window {
        &self.window
    }

    pub(crate) fn output(&self) -> Option<gtk::gdk::Monitor> {
        self.window.window().and_then(|surface| self.window.display().monitor_at_window(&surface))
    }

    pub(crate) fn edge_tab() -> Option<Self> {
        let window = gtk::Window::new(gtk::WindowType::Toplevel);
        window.set_decorated(false);
        window.set_accept_focus(false);
        let visual = WidgetExt::screen(&window)?.rgba_visual()?;
        window.set_visual(Some(&visual));
        window.set_app_paintable(true);
        Self::initialize_window(window, 0)
    }

    pub(crate) fn center(&self, width: i32, height: i32) {
        unsafe { (self.api.monitor)(self.pointer(), std::ptr::null_mut()) };
        self.set_origin(None);
        self.resize(width, height);
    }

    pub(crate) fn place(&self, x: i32, y: i32, width: i32, height: i32) {
        self.set_origin(Some((x, y)));
        self.resize(width, height);
    }

    pub(crate) fn place_on_output(&self, monitor: &gtk::gdk::Monitor, x: i32, y: i32, width: i32, height: i32) {
        self.move_on_output(monitor, x, y);
        self.resize(width, height);
    }

    pub(crate) fn move_on_output(&self, monitor: &gtk::gdk::Monitor, x: i32, y: i32) {
        unsafe { (self.api.monitor)(self.pointer(), monitor.as_ptr()) };
        self.set_origin(Some((x, y)));
    }

    pub(crate) fn move_anchored(&self, x: i32, y: i32) {
        let window = self.pointer();
        unsafe {
            (self.api.margin)(window, LEFT, x);
            (self.api.margin)(window, TOP, y);
        }
    }

    fn resize(&self, width: i32, height: i32) {
        // Layer Shell sizes the surface from GTK's size request, not its
        // unanchored default. Reset the request on each ring shape change.
        self.window.set_size_request(width, height);
        self.window.resize(width, height);
    }

    fn set_origin(&self, origin: Option<(i32, i32)>) {
        let anchored = i32::from(origin.is_some());
        let (x, y) = origin.unwrap_or_default();
        let window = self.pointer();
        unsafe {
            (self.api.margin)(window, LEFT, x);
            (self.api.margin)(window, TOP, y);
            (self.api.anchor)(window, LEFT, anchored);
            (self.api.anchor)(window, TOP, anchored);
        }
    }

    pub(crate) fn anchored_bounds(&self) -> (i32, i32, i32, i32) {
        let (width, height) = self.window.size();
        let window = self.pointer();
        // Collapsing is only available after place() has anchored the layer.
        let (x, y) = unsafe {
            ((self.api.get_margin)(window, LEFT), (self.api.get_margin)(window, TOP))
        };
        (x, y, width, height)
    }

    /// The pointer is in the unchanged surface's local coordinate system
    /// throughout the grab. Translate it to the output that owns the layer.
    pub(crate) fn drop_in_output(
        &self,
        x: f64,
        y: f64,
    ) -> Option<(tauri::PhysicalPosition<f64>, tauri::PhysicalSize<u32>)> {
        if !x.is_finite() || !y.is_finite() {
            return None;
        }
        let surface = self.window.window()?;
        let monitor = self.window.display().monitor_at_window(&surface)?;
        let out = monitor.geometry();
        let (width, height) = self.window.size();
        if out.width() < 1 || out.height() < 1 || width < 1 || height < 1 {
            return None;
        }
        let window = self.pointer();
        let position = |edge, centered| unsafe {
            if (self.api.get_anchor)(window, edge) == 0 {
                centered
            } else {
                (self.api.get_margin)(window, edge)
            }
        };
        let cursor_x = f64::from(position(LEFT, (out.width() - width) / 2)) + x;
        let cursor_y = f64::from(position(TOP, (out.height() - height) / 2)) + y;
        Some((
            tauri::PhysicalPosition::new(
                cursor_x.clamp(0.0, f64::from(out.width())),
                cursor_y.clamp(0.0, f64::from(out.height())),
            ),
            tauri::PhysicalSize::new(out.width() as u32, out.height() as u32),
        ))
    }
}
