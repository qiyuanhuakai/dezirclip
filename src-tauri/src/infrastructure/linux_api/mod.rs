pub mod apps;
pub mod file_drag;
pub mod clipboard;
pub(crate) mod clipboard_import;
pub mod clipboard_listener;
pub mod input_grab;
pub mod mouse_hotkey;
pub mod tray;
pub mod window_tracker;
pub(crate) mod surface_activation;

pub(crate) mod layer_panel;
pub(crate) mod relative_pointer;

pub(crate) fn primary_pointer_held(widget: &impl gtk::prelude::IsA<gtk::Widget>) -> bool {
    use gtk::prelude::*;

    widget.window().and_then(|surface| {
        surface.display().default_seat()?.pointer()
            .map(|pointer| surface.device_position(&pointer).3)
    }).is_some_and(|modifiers| modifiers.contains(gtk::gdk::ModifierType::BUTTON1_MASK))
}
