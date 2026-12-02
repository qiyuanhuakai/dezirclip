use crate::app::idle_destroyer;
use crate::app_state::SettingsState;
use crate::global_state::{IS_HIDDEN, NAVIGATION_ENABLED, NAVIGATION_MODE_ACTIVE};
use crate::infrastructure::linux_api::layer_panel::LayerPanel;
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
}

thread_local! {
    static DOCK: RefCell<Dock> = RefCell::new(Dock::default());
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

pub(crate) fn supports_edge_docking(window: &WebviewWindow) -> bool {
    uses_layer_shell(window) && !super::linux_service_disabled("edge_docking")
}

pub(crate) fn move_window(window: &WebviewWindow, dx: f64, dy: f64) -> bool {
    if window.label() != "main" || !dx.is_finite() || !dy.is_finite() {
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
    let free_x = (size.width as i32 - width).max(0);
    let free_y = (size.height as i32 - height).max(0);
    let mut x = ((origin.x + dx).round() as i32).clamp(0, free_x);
    let mut y = ((origin.y + dy).round() as i32).clamp(0, free_y);
    let edge = if y <= 12 {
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
    true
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
