//! GTK layer surfaces are optional on native Wayland desktops.
use gtk::glib::object::ObjectType;
use gtk::prelude::*;
use libloading::Library;
use std::{ffi::c_int, sync::OnceLock};

type GtkWindow = *mut gtk::ffi::GtkWindow;

struct LayerApi {
    _lib: Library,
    supported: unsafe extern "C" fn() -> c_int,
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
const KEYBOARD_EXCLUSIVE: c_int = 1;
const LEFT: c_int = 0;
const TOP: c_int = 2;

pub(crate) struct LayerPanel {
    api: &'static LayerApi,
    window: gtk::ApplicationWindow,
}

impl LayerPanel {
    pub(crate) fn supported() -> bool {
        LayerApi::get().is_some_and(|api| unsafe { (api.supported)() != 0 })
    }

    /// Must be called on the GTK main thread, before first presentation.
    pub(crate) fn prepare(webview: &tauri::WebviewWindow) -> Option<Self> {
        Self::initialize(webview, KEYBOARD_EXCLUSIVE)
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
        let panel = Self {
            api: LayerApi::get()?,
            window: webview.gtk_window().ok()?,
        };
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
            window: webview.gtk_window().ok()?,
        };
        // Same GTK main-thread ownership as prepare.
        (unsafe { (panel.api.is_layer)(panel.pointer()) } != 0).then_some(panel)
    }

    fn pointer(&self) -> GtkWindow {
        self.window.upcast_ref::<gtk::Window>().as_ptr()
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

    pub(crate) fn place_ring_tab(&self, x: i32, y: i32, width: i32, height: i32, tucked: bool) {
        if tucked {
            // KWin may retain the seat focus on a mapped layer when its
            // interactivity changes. Unmap and restore on the same output.
            let monitor = self.window.window().and_then(|surface| self.window.display().monitor_at_window(&surface));
            self.window.hide();
            if let Some(monitor) = monitor {
                unsafe { (self.api.monitor)(self.pointer(), monitor.as_ptr()) };
            }
            unsafe { (self.api.keyboard)(self.pointer(), 0) };
            self.place(x, y, width, height);
            self.window.show();
        } else {
            unsafe { (self.api.keyboard)(self.pointer(), KEYBOARD_EXCLUSIVE) };
            self.place(x, y, width, height);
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
