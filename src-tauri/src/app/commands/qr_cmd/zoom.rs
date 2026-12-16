//! Temporary size for an explicitly enlarged code in the main window.
//! Coordinates are physical pixels, including on mixed-DPI desktops.
use std::sync::Mutex;
use tauri::{PhysicalPosition, PhysicalSize, Window};

type Size = PhysicalSize<u32>;
type Point = PhysicalPosition<i32>;

struct Zoom {
    original: Size,
    enlarged: Size,
    moved: Option<(Point, Point)>,
}

// Only the main window can open the QR dialog. Never hold this lock while
// calling the window system: a resize can synchronously emit another event.
static ACTIVE: Mutex<Option<Zoom>> = Mutex::new(None);

fn fit(original: Size, available: Size, modules: u32) -> Option<Size> {
    // Version 1..40, plus the quiet zone on both sides.
    if !(29..=185).contains(&modules) || !(modules - 29).is_multiple_of(4) {
        return None;
    }
    let side = (modules * 3).min(available.width).min(available.height);
    let enlarged = Size::new(original.width.max(side), original.height.max(side));
    (original != enlarged).then_some(enlarged)
}

fn align(origin: i32, old: u32, new: u32, start: i32, extent: u32) -> i32 {
    let center = origin.saturating_sub((new.saturating_sub(old) / 2) as i32);
    center.clamp(
        start,
        start.saturating_add(extent.saturating_sub(new) as i32),
    )
}

pub(crate) fn temporary_size(size: Size) -> bool {
    ACTIVE
        .lock()
        .unwrap()
        .as_ref()
        .is_some_and(|zoom| zoom.enlarged == size)
}

pub(crate) fn clear() {
    ACTIVE.lock().unwrap().take();
}

pub(crate) fn restore(window: &Window) {
    let Some(zoom) = ACTIVE.lock().unwrap().take() else {
        return;
    };
    // Keep any subsequent manual resize or move.
    if window.inner_size().ok() != Some(zoom.enlarged) || window.is_maximized().unwrap_or(true) {
        return;
    }
    if window.set_size(zoom.original).is_ok() {
        if let Some((original, moved)) = zoom.moved {
            if window.outer_position().ok() == Some(moved) {
                let _ = window.set_position(original);
            }
        }
    }
}

pub(super) fn apply(window: &Window, modules: u32) {
    if modules == 0 {
        restore(window);
        return;
    }
    if ACTIVE.lock().unwrap().is_some()
        || !window.is_visible().unwrap_or(false)
        || window.is_maximized().unwrap_or(true)
        || window.is_fullscreen().unwrap_or(true)
    {
        return;
    }
    let (Ok(original), Ok(Some(monitor))) = (window.inner_size(), window.current_monitor()) else {
        return;
    };
    let work = monitor.work_area();
    let Some(enlarged) = fit(original, work.size, modules) else {
        return;
    };
    let moved = if dzc_platform::runtime::is_native_wayland() {
        None // the compositor owns the position
    } else {
        window
            .outer_position()
            .ok()
            .map(|point| {
                (
                    point,
                    Point::new(
                        align(
                            point.x,
                            original.width,
                            enlarged.width,
                            work.position.x,
                            work.size.width,
                        ),
                        align(
                            point.y,
                            original.height,
                            enlarged.height,
                            work.position.y,
                            work.size.height,
                        ),
                    ),
                )
            })
            .filter(|(a, b)| a != b)
    };
    *ACTIVE.lock().unwrap() = Some(Zoom {
        original,
        enlarged,
        moved,
    });
    if window.set_size(enlarged).is_err() {
        clear();
    } else if let Some((_, point)) = moved {
        let _ = window.set_position(point);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_dense_codes_enlarge_a_compact_window() {
        let compact = Size::new(352, 380);
        let available = Size::new(1920, 1040);
        assert_eq!(fit(compact, available, 33), None);
        assert_eq!(fit(compact, available, 185), Some(Size::new(555, 555)));
        assert_eq!(fit(Size::new(704, 760), available, 185), None);
        assert_eq!(
            fit(Size::new(352, 700), available, 185),
            Some(Size::new(555, 700))
        );
        assert_eq!(
            fit(compact, Size::new(600, 480), 185),
            Some(Size::new(480, 480))
        );
        for invalid in [0, 28, 180, 186, u32::MAX] {
            assert_eq!(fit(compact, available, invalid), None);
        }
    }

    #[test]
    fn stay_inside_the_work_area_on_secondary_displays() {
        assert_eq!(align(-1900, 352, 555, -1920, 1920), -1920);
        assert_eq!(align(-352, 352, 555, -1920, 1920), -555);
        assert_eq!(align(400, 352, 555, 0, 1920), 299);
    }
}
