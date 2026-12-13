//! User-authorized screen capture through the desktop's Wayland portal.
use super::{FrozenScreenFrame, MonitorRect};
use dbus::arg::{PropMap, Variant};
use dbus::blocking::{stdintf::org_freedesktop_dbus::Properties, Connection};
use dbus::message::MatchRule;
use std::fs::OpenOptions;
use std::io::{self, Cursor, Read};
use std::os::unix::fs::OpenOptionsExt;
use std::sync::mpsc;
use std::time::{Duration, Instant};

const BUS: &str = "org.freedesktop.portal.Desktop";
const DESKTOP: &str = "/org/freedesktop/portal/desktop";
const SCREENSHOT: &str = "org.freedesktop.portal.Screenshot";
const REQUEST: &str = "org.freedesktop.portal.Request";
const MAX_IMAGE_BYTES: u64 = 160 * 1024 * 1024;

#[derive(Clone, Copy, PartialEq, Eq)]
pub enum Availability {
    Ready,
    Startable,
    Unavailable,
}

impl Availability {
    pub fn can_request(self) -> bool {
        self != Self::Unavailable
    }
}

pub fn availability() -> Availability {
    if std::env::var_os("DBUS_SESSION_BUS_ADDRESS").is_none() {
        return Availability::Unavailable;
    }
    let Ok(connection) = Connection::new_session() else {
        return Availability::Unavailable;
    };
    let timeout = Duration::from_millis(250);
    let daemon = connection.with_proxy("org.freedesktop.DBus", "/org/freedesktop/DBus", timeout);
    let Ok((owner,)) =
        daemon.method_call::<(String,), _, _, _>("org.freedesktop.DBus", "GetNameOwner", (BUS,))
    else {
        let activatable = daemon.method_call::<(Vec<String>,), _, _, _>(
            "org.freedesktop.DBus", "ListActivatableNames", (),
        );
        return if activatable.is_ok_and(|(names,)| names.iter().any(|name| name == BUS)) {
            Availability::Startable
        } else {
            Availability::Unavailable
        };
    };
    let portal = connection.with_proxy(owner, DESKTOP, timeout);
    let ready = match portal.get::<u32>(SCREENSHOT, "version") {
        Ok(1 | 2) => true,
        Ok(version) if version >= 3 => portal
            .get::<u32>(SCREENSHOT, "AvailableTargets")
            .is_ok_and(|targets| targets & 1 != 0),
        _ => false,
    };
    if ready { Availability::Ready } else { Availability::Unavailable }
}

pub fn capture() -> io::Result<FrozenScreenFrame> {
    if std::env::var_os("DBUS_SESSION_BUS_ADDRESS").is_none() {
        return Err(io::Error::other("Screenshot session bus unavailable"));
    }
    let connection = Connection::new_session().map_err(io::Error::other)?;
    let timeout = Duration::from_secs(2);
    let portal = connection.with_proxy(BUS, DESKTOP, timeout);
    let version = portal
        .get::<u32>(SCREENSHOT, "version")
        .map_err(io::Error::other)?;
    let token = format!("dezirclip_{}", uuid::Uuid::new_v4().simple());
    let sender = connection
        .unique_name()
        .trim_start_matches(':')
        .replace('.', "_");
    let path =
        dbus::Path::new(format!("{DESKTOP}/request/{sender}/{token}")).map_err(io::Error::other)?;
    let rule = MatchRule::new_signal(REQUEST, "Response")
        .with_sender(BUS)
        .with_path(path.clone());
    let (send, receive) = mpsc::sync_channel(1);
    connection
        .add_match(rule, move |(code, results): (u32, PropMap), _, _| {
            let uri = dbus::arg::prop_cast::<String>(&results, "uri").cloned();
            let _ = send.try_send((code, uri));
            false
        })
        .map_err(io::Error::other)?;

    let mut options = PropMap::new();
    options.insert("handle_token".into(), Variant(Box::new(token)));
    if version >= 2 {
        options.insert("interactive".into(), Variant(Box::new(false)));
    }
    if version >= 3 {
        let targets = portal
            .get::<u32>(SCREENSHOT, "AvailableTargets")
            .map_err(io::Error::other)?;
        if targets & 1 == 0 {
            return Err(io::Error::other("Screen target unavailable"));
        }
        options.insert("target".into(), Variant(Box::new(1_u32)));
    }
    let (handle,): (dbus::Path<'static>,) = portal
        .method_call(SCREENSHOT, "Screenshot", ("", options))
        .map_err(io::Error::other)?;
    let request = connection.with_proxy(BUS, handle.clone(), timeout);
    if handle == path {
        let deadline = Instant::now() + Duration::from_secs(45);
        while let Some(remaining) = deadline.checked_duration_since(Instant::now()) {
            match receive.try_recv() {
                Ok((0, Some(uri))) => return read_image(&uri),
                Ok((1, _)) => {
                    return Err(io::Error::new(
                        io::ErrorKind::Interrupted,
                        "Screenshot cancelled",
                    ))
                }
                Ok(_) => return Err(io::Error::other("Screenshot unavailable")),
                Err(mpsc::TryRecvError::Empty) => {
                    connection.process(remaining).map_err(io::Error::other)?
                }
                Err(mpsc::TryRecvError::Disconnected) => break,
            };
        }
    }
    let _ = request.method_call::<(), _, _, _>(REQUEST, "Close", ());
    Err(io::Error::other("Screenshot not confirmed"))
}

fn read_image(uri: &str) -> io::Result<FrozenScreenFrame> {
    let url = url::Url::parse(uri).map_err(io::Error::other)?;
    if url.scheme() != "file"
        || url.host_str().is_some()
        || url.query().is_some()
        || url.fragment().is_some()
    {
        return Err(io::Error::other("Invalid screenshot URI"));
    }
    let path = url
        .to_file_path()
        .map_err(|_| io::Error::other("Invalid screenshot URI"))?;
    let file = OpenOptions::new()
        .read(true)
        .custom_flags(libc::O_NONBLOCK | libc::O_NOFOLLOW)
        .open(path)?;
    let metadata = file.metadata()?;
    if !metadata.is_file() || metadata.len() == 0 || metadata.len() > MAX_IMAGE_BYTES {
        return Err(io::Error::other("Invalid screenshot file"));
    }
    let mut bytes = zeroize::Zeroizing::new(Vec::new());
    file.take(MAX_IMAGE_BYTES + 1).read_to_end(&mut bytes)?;
    if bytes.len() as u64 > MAX_IMAGE_BYTES {
        return Err(io::Error::other("Invalid screenshot file"));
    }
    let mut reader = xcap::image::ImageReader::new(Cursor::new(bytes.as_slice()))
        .with_guessed_format()
        .map_err(io::Error::other)?;
    let mut limits = xcap::image::Limits::default();
    limits.max_alloc = Some(MAX_IMAGE_BYTES);
    reader.limits(limits);
    let pixels = reader.decode().map_err(io::Error::other)?.into_rgba8();
    let (width, height) = pixels.dimensions();
    if u64::from(width) * u64::from(height) > 40_000_000 {
        return Err(io::Error::other(
            "Screenshot dimensions exceed the capture limit",
        ));
    }
    FrozenScreenFrame::from_pixels(
        MonitorRect {
            x: 0,
            y: 0,
            width,
            height,
            is_primary: true,
        },
        pixels,
    )
    .map_err(io::Error::other)
}

pub fn notify_copied(locale: &str) {
    notify(locale, ["Screenshot copied", "截图已复制", "畫面擷取已複製"]);
}

pub fn notify_saved(locale: &str) {
    notify(locale, ["Screenshot saved to history", "截图已保存到历史", "畫面擷取已儲存到歷史記錄"]);
}

fn notify(locale: &str, [english, simplified, traditional]: [&str; 3]) {
    if std::env::var_os("DBUS_SESSION_BUS_ADDRESS").is_none() {
        return;
    }
    let Ok(connection) = Connection::new_session() else {
        return;
    };
    let locale = match locale {
        "" | "system" => crate::message_language::system_language(),
        explicit => explicit,
    };
    let summary = match locale.to_ascii_lowercase().as_str() {
        "zh" | "zh-cn" | "zh-hans" => simplified,
        "tw" | "zh-tw" | "zh-hant" => traditional,
        _ => english,
    };
    let mut hints = PropMap::new();
    hints.insert("transient".into(), Variant(Box::new(true)));
    let interface = "org.freedesktop.Notifications";
    let daemon = connection.with_proxy(
        interface,
        "/org/freedesktop/Notifications",
        Duration::from_millis(250),
    );
    let _: Result<(u32,), _> = daemon.method_call(
        interface,
        "Notify",
        (
            "DezirClip",
            0_u32,
            "dezirclip",
            summary,
            "",
            Vec::<String>::new(),
            hints,
            1200_i32,
        ),
    );
}
