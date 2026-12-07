use std::{
    env,
    io::{self, BufRead, Write},
    os::unix::net::UnixStream,
    time::Instant,
};
use wayland_client::{
    globals::registry_queue_init,
    protocol::{wl_pointer, wl_registry},
    Connection, Dispatch, QueueHandle,
};
use wayland_protocols_wlr::virtual_pointer::v1::client::{
    zwlr_virtual_pointer_manager_v1::ZwlrVirtualPointerManagerV1,
    zwlr_virtual_pointer_v1::ZwlrVirtualPointerV1,
};

struct PointerFixture;

impl Dispatch<wl_registry::WlRegistry, wayland_client::globals::GlobalListContents>
    for PointerFixture
{
    fn event(
        _: &mut Self,
        _: &wl_registry::WlRegistry,
        _: wl_registry::Event,
        _: &wayland_client::globals::GlobalListContents,
        _: &Connection,
        _: &QueueHandle<Self>,
    ) {
    }
}

wayland_client::delegate_noop!(PointerFixture: ignore ZwlrVirtualPointerManagerV1);
wayland_client::delegate_noop!(PointerFixture: ignore ZwlrVirtualPointerV1);

#[test]
#[ignore = "requires the private Wayland desktop acceptance session"]
fn move_private_wayland_pointer() {
    let root = crate::native_test::private_runtime("DEZIRCLIP_RUN_WAYLAND_SMOKE_TESTS");
    assert_eq!(root, std::path::Path::new("/fixture/runtime"));
    assert!(env::var_os("DISPLAY").is_none());
    let display = env::var("WAYLAND_DISPLAY").unwrap();
    assert!(display.strip_prefix("wayland-").is_some_and(|number| {
        !number.is_empty() && number.bytes().all(|byte| byte.is_ascii_digit())
    }));
    let connection =
        Connection::from_socket(UnixStream::connect(root.join(display)).unwrap()).unwrap();
    let (globals, mut queue) = registry_queue_init::<PointerFixture>(&connection).unwrap();
    let handle = queue.handle();
    let manager: ZwlrVirtualPointerManagerV1 = globals.bind(&handle, 1..=1, ()).unwrap();
    let pointer = manager.create_virtual_pointer(None, &handle, ());
    queue.roundtrip(&mut PointerFixture).unwrap();
    let start = Instant::now();
    println!("fixture-pointer-ready");
    for line in io::stdin().lock().lines() {
        let line = line.unwrap();
        let time = start.elapsed().as_millis() as u32;
        if line == "right-click" {
            for state in [
                wl_pointer::ButtonState::Pressed,
                wl_pointer::ButtonState::Released,
            ] {
                pointer.button(time, 0x111, state);
                pointer.frame();
            }
            queue.roundtrip(&mut PointerFixture).unwrap();
            println!("fixture-pointer-clicked");
            io::stdout().flush().unwrap();
            continue;
        }
        if matches!(line.as_str(), "left-down" | "left-up") {
            let state = if line == "left-down" {
                wl_pointer::ButtonState::Pressed
            } else {
                wl_pointer::ButtonState::Released
            };
            pointer.button(time, 0x110, state);
            pointer.frame();
            queue.roundtrip(&mut PointerFixture).unwrap();
            println!("fixture-pointer-button");
            io::stdout().flush().unwrap();
            continue;
        }
        if let Some(notches) = line.strip_prefix("scroll ") {
            let notches: i32 = notches.parse().unwrap();
            assert!((1..=8).contains(&notches.unsigned_abs()));
            pointer.axis_source(wl_pointer::AxisSource::Wheel);
            pointer.axis_discrete(
                time,
                wl_pointer::Axis::VerticalScroll,
                15.0 * f64::from(notches),
                notches,
            );
            pointer.frame();
            queue.roundtrip(&mut PointerFixture).unwrap();
            println!("fixture-pointer-scrolled");
            io::stdout().flush().unwrap();
            continue;
        }
        if let Some(delta) = line.strip_prefix("relative-press ") {
            let values: Vec<i32> = delta.split_whitespace().map(|value| value.parse().unwrap()).collect();
            let [dx, dy] = values[..] else {
                panic!("expected dx dy");
            };
            pointer.button(time, 0x110, wl_pointer::ButtonState::Pressed);
            pointer.frame();
            pointer.motion(time, f64::from(dx), f64::from(dy));
            pointer.frame();
            queue.roundtrip(&mut PointerFixture).unwrap();
            println!("fixture-pointer-pressed-with-motion");
            io::stdout().flush().unwrap();
            continue;
        }
        if let Some(delta) = line.strip_prefix("relative-release ") {
            let values: Vec<i32> = delta.split_whitespace().map(|value| value.parse().unwrap()).collect();
            let [dx, dy, after_dx, after_dy] = values[..] else {
                panic!("expected dx dy after_dx after_dy");
            };
            pointer.motion(time, f64::from(dx), f64::from(dy));
            pointer.frame();
            pointer.button(time, 0x110, wl_pointer::ButtonState::Released);
            pointer.frame();
            pointer.motion(time, f64::from(after_dx), f64::from(after_dy));
            pointer.frame();
            queue.roundtrip(&mut PointerFixture).unwrap();
            println!("fixture-pointer-released-with-motion");
            io::stdout().flush().unwrap();
            continue;
        }
        if let Some(delta) = line.strip_prefix("relative ") {
            let values: Vec<i32> = delta.split_whitespace().map(|value| value.parse().unwrap()).collect();
            let [dx, dy] = values[..] else {
                panic!("expected relative dx dy");
            };
            pointer.motion(time, f64::from(dx), f64::from(dy));
            pointer.frame();
            queue.roundtrip(&mut PointerFixture).unwrap();
            println!("fixture-pointer-moved");
            io::stdout().flush().unwrap();
            continue;
        }
        let fields: Vec<u32> = line
            .split_whitespace()
            .map(|value| value.parse().unwrap())
            .collect();
        let [x, y, width, height] = fields[..] else {
            panic!("expected x y width height")
        };
        assert!(x < width && y < height);
        pointer.motion_absolute(time, x, y, width, height);
        pointer.frame();
        queue.roundtrip(&mut PointerFixture).unwrap();
        println!("fixture-pointer-moved");
        io::stdout().flush().unwrap();
    }
    pointer.destroy();
    queue.roundtrip(&mut PointerFixture).unwrap();
}
