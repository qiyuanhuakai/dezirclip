use crate::app::idle_destroyer;
use crate::app_state::SettingsState;
use crate::global_state::{IS_HIDDEN, NAVIGATION_ENABLED, NAVIGATION_MODE_ACTIVE};
use crate::infrastructure::linux_api::layer_panel::LayerPanel;
use crate::infrastructure::linux_api::primary_pointer_held;
use crate::infrastructure::linux_api::relative_pointer::RelativePointer;
use gtk::prelude::*;
use std::cell::RefCell;
use std::sync::atomic::Ordering;
use std::time::Duration;
use tauri::{AppHandle, Manager, WebviewWindow};

#[derive(Clone, Copy)]
enum Edge {
    Top,
    Left,
    Right,
}

#[derive(Clone)]
struct Placement {
    monitor: gtk::gdk::Monitor,
    x: i32,
    y: i32,
    edge: Option<Edge>,
}

#[derive(Default)]
struct Dock {
    placement: Option<Placement>,
    tab: Option<gtk::Window>,
    motion: u64,
    next_drag: u32,
    drag: Option<Drag>,
}

thread_local! {
    static DOCK: RefCell<Dock> = RefCell::new(Dock::default());
    static RELATIVE_POINTER: RefCell<Option<RelativePointer>> = const { RefCell::new(None) };
}

fn stop_relative_pointer() {
    RELATIVE_POINTER.with_borrow_mut(|pointer| {
        if let Some(pointer) = pointer { pointer.stop(); }
    });
}

struct Drag {
    ticket: u32,
    monitor: gtk::gdk::Monitor,
    geometry: DragGeometry,
}

struct DragGeometry {
    pointer: (f64, f64),
    grab: (f64, f64),
    output: (i32, i32),
    window: (i32, i32),
    position: (i32, i32),
    moved: bool,
}

impl DragGeometry {
    fn new(grab: (f64, f64), output: (i32, i32), bounds: (i32, i32, i32, i32)) -> Self {
        let (x, y, width, height) = bounds;
        Self {
            pointer: (f64::from(x) + grab.0, f64::from(y) + grab.1),
            grab, output, window: (width, height), position: (x, y), moved: false,
        }
    }

    fn motion(&mut self, dx: f64, dy: f64) -> Option<(i32, i32)> {
        self.pointer.0 = (self.pointer.0 + dx).clamp(0.0, f64::from(self.output.0));
        self.pointer.1 = (self.pointer.1 + dy).clamp(0.0, f64::from(self.output.1));
        let x = self.pointer.0 - self.grab.0;
        let y = self.pointer.1 - self.grab.1;
        if !self.moved {
            self.moved = (x - f64::from(self.position.0)).hypot(y - f64::from(self.position.1)) >= 4.0;
        }
        let free = free_space(self.output, self.window);
        let next = ((x.round() as i32).clamp(0, free.0), (y.round() as i32).clamp(0, free.1));
        if !self.moved || next == self.position { return None; }
        self.position = next;
        Some(next)
    }
}

fn free_space(output: (i32, i32), window: (i32, i32)) -> (i32, i32) {
    ((output.0 - window.0).max(0), (output.1 - window.1).max(0))
}

fn monitor_connected(monitor: &gtk::gdk::Monitor) -> bool {
    gtk::gdk::Display::default().is_some_and(|display| {
        (0..display.n_monitors()).any(|index| display.monitor(index).as_ref() == Some(monitor))
    })
}

pub(super) fn prepare(main: &WebviewWindow) {
    let Some(panel) = LayerPanel::prepare_history(main) else {
        return;
    };
    let gtk = panel.widget();
    let (width, height) = gtk.default_size();
    gtk.set_resizable(false);
    gtk.set_size_request(width, height);
    gtk.resize(width, height);
    if let Some(placement) = DOCK.with_borrow(|dock| dock.placement.clone()) {
        if monitor_connected(&placement.monitor) {
            panel.move_on_output(&placement.monitor, placement.x, placement.y);
        }
    } else if let Some(monitor) = gtk
        .display()
        .primary_monitor()
        .or_else(|| gtk.display().monitor(0))
    {
        let output = monitor.geometry();
        panel.move_on_output(
            &monitor,
            (output.width() - width).max(0) / 2,
            (output.height() - height).max(0) / 2,
        );
    }
    let app = main.app_handle().clone();
    let display = gtk.display();
    gtk::glib::idle_add_local_once(move || {
        RELATIVE_POINTER.with_borrow_mut(|pointer| {
            if pointer.is_none() { *pointer = RelativePointer::open(display); }
        });
    });
    gtk.connect_unmap(|_| {
        if DOCK.with_borrow_mut(|dock| dock.drag.take().is_some()) {
            stop_relative_pointer();
        }
    });
    gtk.add_events(gtk::gdk::EventMask::ENTER_NOTIFY_MASK | gtk::gdk::EventMask::LEAVE_NOTIFY_MASK);
    gtk.connect_map(|_| {
        if let Some(tab) = DOCK.with_borrow_mut(|dock| dock.tab.take()) {
            tab.close();
        }
    });
    gtk.connect_enter_notify_event(|_, _| {
        DOCK.with_borrow_mut(|dock| dock.motion = dock.motion.wrapping_add(1));
        gtk::glib::Propagation::Proceed
    });
    gtk.connect_leave_notify_event(move |_, event| {
        if event.mode() == gtk::gdk::CrossingMode::Normal
            && event.detail() != gtk::gdk::NotifyType::Inferior
            && !event
                .state()
                .intersects(gtk::gdk::ModifierType::BUTTON1_MASK)
        {
            schedule_park(&app);
        }
        gtk::glib::Propagation::Proceed
    });
}

pub(crate) fn uses_layer_shell(window: &WebviewWindow) -> bool {
    window.label() == "main" && LayerPanel::existing(window).is_some()
}

pub(crate) fn place_near_pointer(window: &WebviewWindow, monitor: gtk::gdk::Monitor, x: f64, y: f64) {
    let Some(panel) = LayerPanel::existing(window) else { return; };
    if !monitor_connected(&monitor) || panel.widget().is_mapped() {
        return;
    }
    let output = monitor.geometry();
    let (width, height) = panel.widget().size();
    let (free_x, free_y) = free_space((output.width(), output.height()), (width, height));
    let (inset_x, inset_y) = (16.min(free_x / 2), 16.min(free_y / 2));
    let x = (x.round() as i32 - width / 2).clamp(inset_x, free_x - inset_x);
    let pointer_y = y.round() as i32;
    let below = pointer_y + 12;
    let above = pointer_y - height - 12;
    let y = if below <= free_y { below } else if above >= 0 { above } else { free_y };
    let y = y.clamp(inset_y, free_y - inset_y);
    panel.move_on_output(&monitor, x, y);
    DOCK.with_borrow_mut(|dock| {
        dock.placement = Some(Placement { monitor, x, y, edge: None });
    });
}

pub(crate) fn supports_edge_docking(window: &WebviewWindow) -> bool {
    uses_layer_shell(window) && !super::linux_service_disabled("edge_docking")
}

pub(crate) fn start_drag(window: &WebviewWindow, x: f64, y: f64) -> Option<u32> {
    if window.label() != "main" || !x.is_finite() || !y.is_finite() ||
        DOCK.with_borrow(|dock| dock.drag.is_some()) {
        return None;
    }
    let panel = LayerPanel::existing(window)?;
    let monitor = panel.output()?;
    let bounds = panel.anchored_bounds();
    let output = monitor.geometry();
    if output.width() < 1 || output.height() < 1 || x < 0.0 || y < 0.0 ||
        x >= f64::from(bounds.2) || y >= f64::from(bounds.3) ||
        !panel.widget().is_mapped() || !primary_pointer_held(panel.widget()) {
        return None;
    }
    let surface = panel.widget().window()?;
    RELATIVE_POINTER.with_borrow_mut(|pointer| pointer.as_mut()?.start(&surface, (x, y)))?;
    let geometry = DragGeometry::new((x, y), (output.width(), output.height()), bounds);
    let ticket = DOCK.with_borrow_mut(|dock| {
        dock.motion = dock.motion.wrapping_add(1);
        dock.next_drag = dock.next_drag.wrapping_add(1);
        dock.drag = Some(Drag { ticket: dock.next_drag, monitor, geometry });
        dock.next_drag
    });
    let app = window.app_handle().clone();
    panel.widget().add_tick_callback(move |_, _| {
        let Some(window) = app.get_webview_window("main") else { return gtk::glib::ControlFlow::Break; };
        if advance_drag(&window, ticket) { gtk::glib::ControlFlow::Continue }
        else { gtk::glib::ControlFlow::Break }
    });
    Some(ticket)
}

fn advance_drag(window: &WebviewWindow, ticket: u32) -> bool {
    let Some(panel) = LayerPanel::existing(window) else { return false; };
    if !DOCK.with_borrow(|dock| dock.drag.as_ref().is_some_and(|drag| drag.ticket == ticket)) {
        return false;
    }
    let Some(motion) = RELATIVE_POINTER.with_borrow_mut(|pointer| pointer.as_mut()?.take_motion()) else {
        return false;
    };
    // If the observation pointer lost its release, GTK's button state still
    // prevents an unbounded drag. Only a witnessed release validates its batch.
    if !motion.released && !primary_pointer_held(panel.widget()) {
        stop_relative_pointer();
        return false;
    }
    let next = DOCK.with_borrow_mut(|dock| {
        let drag = dock.drag.as_mut()?;
        let (x, y) = drag.geometry.motion(motion.dx, motion.dy)?;
        dock.placement = Some(Placement { monitor: drag.monitor.clone(), x, y, edge: None });
        Some((x, y))
    });
    if let Some((x, y)) = next { panel.move_anchored(x, y); }
    if motion.released {
        stop_relative_pointer();
    }
    !motion.released
}

pub(crate) fn finish_drag(window: &WebviewWindow, ticket: u32, cancelled: bool) -> bool {
    if window.label() != "main" { return false; }
    if !cancelled { advance_drag(window, ticket); }
    let Some(drag) = DOCK.with_borrow_mut(|dock| {
        if dock.drag.as_ref().is_some_and(|drag| drag.ticket == ticket) { dock.drag.take() }
        else { None }
    }) else { return false; };
    stop_relative_pointer();
    if !drag.geometry.moved { return false; }
    if !cancelled && monitor_connected(&drag.monitor) {
        if let Some(panel) = LayerPanel::existing(window) {
            finish_placement(window, &panel, drag.monitor, drag.geometry.position,
                free_space(drag.geometry.output, drag.geometry.window).0);
        }
    }
    true
}

pub(crate) fn move_window(window: &WebviewWindow, dx: f64, dy: f64) -> bool {
    if window.label() != "main" || !dx.is_finite() || !dy.is_finite() ||
        DOCK.with_borrow(|dock| dock.drag.is_some()) {
        return false;
    }
    let Some(panel) = LayerPanel::existing(window) else {
        return false;
    };
    let Some(monitor) = panel.output() else {
        return false;
    };
    let Some((origin, size)) = panel.drop_in_output(0.0, 0.0) else {
        return false;
    };
    let (width, height) = panel.widget().size();
    let (free_x, free_y) = free_space((size.width as i32, size.height as i32), (width, height));
    let x = ((origin.x + dx).round() as i32).clamp(0, free_x);
    let y = ((origin.y + dy).round() as i32).clamp(0, free_y);
    finish_placement(window, &panel, monitor, (x, y), free_x);
    true
}

fn finish_placement(window: &WebviewWindow, panel: &LayerPanel, monitor: gtk::gdk::Monitor,
    (mut x, mut y): (i32, i32), free_x: i32) {
    let enabled = supports_edge_docking(window)
        && window.state::<SettingsState>().edge_docking.load(Ordering::Relaxed);
    let edge = if !enabled {
        None
    } else if y <= 12 {
        y = 0;
        Some(Edge::Top)
    } else if x <= 12 {
        x = 0;
        Some(Edge::Left)
    } else if free_x - x <= 12 {
        x = free_x;
        Some(Edge::Right)
    } else {
        None
    };
    panel.move_on_output(&monitor, x, y);
    DOCK.with_borrow_mut(|dock| {
        dock.placement = Some(Placement {
            monitor,
            x,
            y,
            edge,
        })
    });
    if edge.is_some() {
        schedule_park(window.app_handle());
    }
}

fn schedule_park(app: &AppHandle) {
    let motion = DOCK.with_borrow_mut(|dock| {
        dock.motion = dock.motion.wrapping_add(1);
        dock.motion
    });
    let app = app.clone();
    gtk::glib::timeout_add_local_once(Duration::from_millis(220), move || {
        if DOCK.with_borrow(|dock| dock.motion == motion) {
            park(&app);
        }
    });
}

fn park(app: &AppHandle) {
    let enabled = app
        .state::<SettingsState>()
        .edge_docking
        .load(Ordering::Relaxed);
    if !enabled
        || DOCK.with_borrow(|dock| dock.drag.is_some())
        || super::linux_service_disabled("edge_docking")
        || IS_HIDDEN.load(Ordering::Acquire)
        || app
            .get_webview_window("compact-preview")
            .is_some_and(|w| w.is_visible().unwrap_or(false))
    {
        return;
    }
    let Some(placement) = DOCK.with_borrow(|dock| dock.placement.clone()) else {
        return;
    };
    let Some(edge) = placement.edge else {
        return;
    };
    if !monitor_connected(&placement.monitor) {
        return;
    }
    let Some(main) = app
        .get_webview_window("main")
        .filter(|w| w.is_visible().unwrap_or(false))
    else {
        return;
    };
    let Some(panel) = LayerPanel::existing(&main) else {
        return;
    };
    let widget = panel.widget();
    if let Some(surface) = widget.window() {
        let pointer_over = widget
            .display()
            .default_seat()
            .and_then(|seat| seat.pointer())
            .and_then(|pointer| pointer.window_at_position().0)
            .is_some_and(|target| target.effective_toplevel() == surface);
        if pointer_over {
            return;
        }
    }
    let Some(tab) = LayerPanel::edge_tab() else {
        return;
    };

    let (width, height) = panel.widget().size();
    let screen = placement.monitor.geometry();
    let (x, y, w, h) = match edge {
        Edge::Top => (placement.x + (width - 76).max(0) / 2, 0, 76, 16),
        Edge::Left => (0, placement.y + (height - 76).max(0) / 2, 16, 76),
        Edge::Right => (
            (screen.width() - 16).max(0),
            placement.y + (height - 76).max(0) / 2,
            16,
            76,
        ),
    };
    tab.place_on_output(&placement.monitor, x, y, w, h);
    let drawing = gtk::DrawingArea::new();
    drawing.set_tooltip_text(Some("DezirClip"));
    drawing.connect_draw(move |widget, ctx| {
        let allocation = widget.allocation();
        let (width, height) = (
            f64::from(allocation.width()),
            f64::from(allocation.height()),
        );
        ctx.set_source_rgba(0.14, 0.37, 0.71, 0.78);
        ctx.set_line_cap(gtk::cairo::LineCap::Round);
        ctx.set_line_width(5.0);
        if matches!(edge, Edge::Top) {
            ctx.move_to(13.0, height / 2.0);
            ctx.line_to(width - 13.0, height / 2.0);
        } else {
            ctx.move_to(width / 2.0, 13.0);
            ctx.line_to(width / 2.0, height - 13.0);
        }
        let _ = ctx.stroke();
        gtk::glib::Propagation::Stop
    });
    let app_from_tab = app.clone();
    tab.widget()
        .add_events(gtk::gdk::EventMask::ENTER_NOTIFY_MASK);
    tab.widget().connect_enter_notify_event(move |_, _| {
        if IS_HIDDEN.load(Ordering::Acquire) {
            let handle = app_from_tab.clone();
            std::thread::spawn(move || {
                crate::app::wayland_paste::remember(
                    &handle,
                    crate::app::wayland_paste::Presenter::Main,
                );
                idle_destroyer::show_main_window_from_edge(
                    &handle,
                    None,
                    false,
                    "wayland-edge-dock-show",
                );
            });
        }
        gtk::glib::Propagation::Proceed
    });
    tab.widget().add(&drawing);
    DOCK.with_borrow_mut(|dock| dock.tab = Some(tab.widget().clone()));
    IS_HIDDEN.store(true, Ordering::Release);
    if main.hide().is_err() {
        IS_HIDDEN.store(false, Ordering::Release);
        if let Some(tab) = DOCK.with_borrow_mut(|dock| dock.tab.take()) {
            tab.close();
        }
        return;
    }
    NAVIGATION_ENABLED.store(false, Ordering::SeqCst);
    NAVIGATION_MODE_ACTIVE.store(false, Ordering::SeqCst);
    idle_destroyer::mark_hidden();
    tab.widget().show_all();
}
