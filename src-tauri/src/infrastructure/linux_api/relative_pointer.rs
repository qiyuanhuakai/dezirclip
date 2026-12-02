//! Receives compositor-relative motion on GDK's existing Wayland pointer.
use gtk::glib::object::ObjectType;
use gtk::prelude::*;
use wayland_client::{
    backend::{Backend, ObjectId},
    globals::{registry_queue_init, GlobalListContents},
    protocol::{wl_pointer::WlPointer, wl_registry::WlRegistry},
    Connection, Dispatch, EventQueue, Proxy, QueueHandle,
};
use wayland_protocols::wp::relative_pointer::zv1::client::{
    zwp_relative_pointer_manager_v1::ZwpRelativePointerManagerV1,
    zwp_relative_pointer_v1::{Event, ZwpRelativePointerV1},
};

#[derive(Default)]
struct Motion {
    dx: f64,
    dy: f64,
}

impl Dispatch<WlRegistry, GlobalListContents> for Motion {
    fn event(
        _: &mut Self,
        _: &WlRegistry,
        _: <WlRegistry as Proxy>::Event,
        _: &GlobalListContents,
        _: &Connection,
        _: &QueueHandle<Self>,
    ) {
    }
}

wayland_client::delegate_noop!(Motion: ignore ZwpRelativePointerManagerV1);

impl Dispatch<ZwpRelativePointerV1, ()> for Motion {
    fn event(
        motion: &mut Self,
        _: &ZwpRelativePointerV1,
        event: Event,
        _: &(),
        _: &Connection,
        _: &QueueHandle<Self>,
    ) {
        if let Event::RelativeMotion { dx, dy, .. } = event {
            motion.dx += dx;
            motion.dy += dy;
        }
    }
}

/// Owned by the main GTK thread. GDK reads the socket and our frame callback
/// only drains the dedicated queue. The relative object exists only during a drag.
pub(crate) struct RelativePointer {
    connection: Connection,
    queue: EventQueue<Motion>,
    manager: ZwpRelativePointerManagerV1,
    pointer: Option<ZwpRelativePointerV1>,
    display: gtk::gdk::Display,
}

impl RelativePointer {
    /// Call before a gesture starts, on a display already verified by Layer Shell.
    pub(crate) fn open(display: gtk::gdk::Display) -> Option<Self> {
        // GDK owns this display and keeps it alive through the stored reference.
        let raw =
            unsafe { gdk_wayland_sys::gdk_wayland_display_get_wl_display(display.as_ptr().cast()) };
        if raw.is_null() {
            return None;
        }
        let connection =
            Connection::from_backend(unsafe { Backend::from_foreign_display(raw.cast()) });
        let (globals, queue) = registry_queue_init::<Motion>(&connection).ok()?;
        let manager = globals.bind(&queue.handle(), 1..=1, ()).ok()?;
        Some(Self {
            connection,
            queue,
            manager,
            pointer: None,
            display,
        })
    }

    pub(crate) fn start(&mut self) -> Option<()> {
        self.stop();
        self.queue.dispatch_pending(&mut Motion::default()).ok()?;
        let device = self.display.default_seat()?.pointer()?;
        // Borrow GDK's pointer only for the constructor. We neither manage
        // its event callbacks nor destroy it.
        let raw =
            unsafe { gdk_wayland_sys::gdk_wayland_device_get_wl_pointer(device.as_ptr().cast()) };
        if raw.is_null() {
            return None;
        }
        let id = unsafe { ObjectId::from_ptr(WlPointer::interface(), raw.cast()) }.ok()?;
        let pointer = WlPointer::from_id(&self.connection, id).ok()?;
        self.pointer = Some(
            self.manager
                .get_relative_pointer(&pointer, &self.queue.handle(), ()),
        );
        if self.connection.flush().is_err() {
            self.stop();
            return None;
        }
        Some(())
    }

    pub(crate) fn take_motion(&mut self) -> Option<(f64, f64)> {
        self.pointer.as_ref()?;
        let mut motion = Motion::default();
        self.queue.dispatch_pending(&mut motion).ok()?;
        Some((motion.dx, motion.dy))
    }

    pub(crate) fn stop(&mut self) {
        if let Some(pointer) = self.pointer.take() {
            pointer.destroy();
            let _ = self.connection.flush();
        }
    }
}

impl Drop for RelativePointer {
    fn drop(&mut self) {
        self.stop();
        self.manager.destroy();
        let _ = self.connection.flush();
    }
}
