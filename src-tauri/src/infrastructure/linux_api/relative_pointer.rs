//! Orders compositor-relative motion and button release on one drag queue.
use gtk::glib::object::ObjectType;
use gtk::prelude::*;
use wayland_client::{
    backend::{Backend, ObjectId},
    globals::{registry_queue_init, GlobalListContents},
    protocol::{
        wl_pointer::{self, WlPointer},
        wl_registry::WlRegistry,
        wl_seat::WlSeat,
        wl_surface::WlSurface,
    },
    Connection, Dispatch, EventQueue, Proxy, QueueHandle, WEnum,
};
use wayland_protocols::wp::relative_pointer::zv1::client::{
    zwp_relative_pointer_manager_v1::ZwpRelativePointerManagerV1,
    zwp_relative_pointer_v1::{Event, ZwpRelativePointerV1},
};

#[derive(Default)]
pub(crate) struct DragMotion {
    pub(crate) dx: f64,
    pub(crate) dy: f64,
    pub(crate) released: bool,
}

#[derive(Default)]
struct DragInput {
    press: Option<(ObjectId, (f64, f64))>,
    motion: DragMotion,
}

impl Dispatch<WlRegistry, GlobalListContents> for DragInput {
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

wayland_client::delegate_noop!(DragInput: ignore ZwpRelativePointerManagerV1);

impl Dispatch<WlPointer, ()> for DragInput {
    fn event(
        input: &mut Self,
        _: &WlPointer,
        event: wl_pointer::Event,
        _: &(),
        _: &Connection,
        _: &QueueHandle<Self>,
    ) {
        const BTN_LEFT: u32 = 0x110;
        match event {
            wl_pointer::Event::Enter { surface, surface_x, surface_y, .. } => {
                if let Some((id, (x, y))) = input.press.take() {
                    if surface.id() == id {
                        // While the surface is still stationary, its entry
                        // coordinates include motion sent before the subscription.
                        input.motion.dx += surface_x - x;
                        input.motion.dy += surface_y - y;
                    }
                }
            }
            wl_pointer::Event::Button {
                button: BTN_LEFT,
                state: WEnum::Value(wl_pointer::ButtonState::Released),
                ..
            } => {
                input.press = None;
                input.motion.released = true;
            }
            _ => {}
        }
    }
}

impl Dispatch<ZwpRelativePointerV1, ()> for DragInput {
    fn event(
        input: &mut Self,
        _: &ZwpRelativePointerV1,
        event: Event,
        _: &(),
        _: &Connection,
        _: &QueueHandle<Self>,
    ) {
        if !input.motion.released {
            if let Event::RelativeMotion { dx, dy, .. } = event {
                // A later enter can no longer be compared to the press.
                input.press = None;
                input.motion.dx += dx;
                input.motion.dy += dy;
            }
        }
    }
}

/// Owned by the main GTK thread. GDK reads the socket and our frame callback
/// only drains the dedicated queue. Both pointer objects exist only during a drag.
pub(crate) struct RelativePointer {
    connection: Connection,
    queue: EventQueue<DragInput>,
    manager: ZwpRelativePointerManagerV1,
    pointer: Option<(WlPointer, ZwpRelativePointerV1)>,
    display: gtk::gdk::Display,
    input: DragInput,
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
        let (globals, queue) = registry_queue_init::<DragInput>(&connection).ok()?;
        let manager = globals.bind(&queue.handle(), 1..=1, ()).ok()?;
        Some(Self {
            connection,
            queue,
            manager,
            pointer: None,
            display,
            input: DragInput::default(),
        })
    }

    pub(crate) fn start(&mut self, window: &gtk::gdk::Window, press: (f64, f64)) -> Option<()> {
        self.stop();
        self.queue.dispatch_pending(&mut DragInput::default()).ok()?;
        let device = self.display.default_seat()?.pointer()?;
        // Borrow GDK's seat and observe this drag with our own pointer. That
        // lets the release and relative motion travel through the same queue.
        let raw =
            unsafe { gdk_wayland_sys::gdk_wayland_device_get_wl_seat(device.as_ptr().cast()) };
        if raw.is_null() {
            return None;
        }
        let id = unsafe { ObjectId::from_ptr(WlSeat::interface(), raw.cast()) }.ok()?;
        let seat = WlSeat::from_id(&self.connection, id).ok()?;
        if seat.version() < wl_pointer::REQ_RELEASE_SINCE {
            return None;
        }
        let surface = unsafe {
            gdk_wayland_sys::gdk_wayland_window_get_wl_surface(window.as_ptr().cast())
        };
        if !surface.is_null() {
            self.input.press = unsafe { ObjectId::from_ptr(WlSurface::interface(), surface.cast()) }
                .ok()
                .map(|id| (id, press));
        }
        let handle = self.queue.handle();
        let pointer = seat.get_pointer(&handle, ());
        let relative = self.manager.get_relative_pointer(&pointer, &handle, ());
        self.pointer = Some((pointer, relative));
        if self.connection.flush().is_err() {
            self.stop();
            return None;
        }
        Some(())
    }

    pub(crate) fn take_motion(&mut self) -> Option<DragMotion> {
        self.pointer.as_ref()?;
        self.queue.dispatch_pending(&mut self.input).ok()?;
        Some(std::mem::take(&mut self.input.motion))
    }

    pub(crate) fn stop(&mut self) {
        self.input = DragInput::default();
        if let Some((pointer, relative)) = self.pointer.take() {
            relative.destroy();
            pointer.release();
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
