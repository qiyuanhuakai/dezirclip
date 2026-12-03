use futures_util::StreamExt;
use std::{collections::HashMap, sync::{OnceLock, atomic::Ordering}, time::Duration};
use tauri::{AppHandle, Emitter, Manager};
use tokio::sync::watch;
use zbus::{
    zvariant::{OwnedObjectPath, Value},
    Connection, Proxy,
};

const BUS: &str = "org.freedesktop.portal.Desktop";
const PATH: &str = "/org/freedesktop/portal/desktop";
const INTERFACE: &str = "org.freedesktop.portal.GlobalShortcuts";
const REGISTRY: &str = "org.freedesktop.host.portal.Registry";
type Options<'a> = HashMap<&'a str, Value<'a>>;

#[derive(Clone, Copy, PartialEq, Eq)]
pub(crate) enum Action {
    Main,
    Settings,
    Search,
    TogglePrivacy,
    SequentialPaste,
    Screenshot,
    RegionScreenshot,
    QuickPaste,
}

impl Action {
    pub(crate) fn from_launcher(args: &[String]) -> Option<Self> {
        let [_, command] = args else { return None };
        if !dzc_platform::runtime::is_native_wayland() {
            return None;
        }
        match command.as_str() {
            "--settings" => Some(Self::Settings),
            "--search" => Some(Self::Search),
            "--toggle-privacy" => Some(Self::TogglePrivacy),
            "--paste-next" => Some(Self::SequentialPaste),
            "--screenshot" => Some(Self::Screenshot),
            "--screenshot-region" => Some(Self::RegionScreenshot),
            "--quick-paste" => Some(Self::QuickPaste),
            _ => None,
        }
    }

    pub(crate) fn keep_main_hidden(self) -> bool {
        !matches!(self, Self::Main | Self::Search)
    }

    pub(crate) fn launch(self, app: AppHandle) {
        match self {
            Self::QuickPaste => {
                let ui = app.clone();
                let _ = app.run_on_main_thread(move || super::queue_quick_paste_toggle(ui));
            }
            Self::Settings => {
                let ui = app.clone();
                let _ = app.run_on_main_thread(move || super::tray::show_settings(&ui));
            }
            _ => self.invoke(app, None),
        }
    }

    fn description(self) -> &'static str {
        match self {
            Self::Main => "Show or hide DezirClip",
            Self::Settings => "Open DezirClip settings",
            Self::Search => "Search clipboard history",
            Self::TogglePrivacy => "Toggle the privacy session",
            Self::SequentialPaste => "Paste the next queued text",
            Self::Screenshot => "Capture the full screen",
            Self::RegionScreenshot => "Capture a selected region",
            Self::QuickPaste => "Open Quick Paste",
        }
    }

    fn invoke(self, app: AppHandle, activation: Option<String>) {
        if self == Self::SequentialPaste {
            crate::services::paste_queue::start_step(app, false);
            return;
        }
        if self == Self::Search {
            crate::app::main_search::present(app, activation);
            return;
        }
        if self == Self::Main {
            let ui = app.clone();
            let _ = app.run_on_main_thread(move || {
                if !crate::app::idle_destroyer::ensure_main_window(&ui) {
                    return;
                }
                if let Some(window) = ui.get_webview_window("main") {
                    if let (Some(token), Ok(widget)) = (activation, window.gtk_window()) {
                        use gtk::prelude::GtkWindowExt;
                        widget.set_startup_id(&token);
                    }
                }
                crate::app::window_manager::toggle_window(&ui);
            });
            return;
        }
        tauri::async_runtime::spawn(async move {
            let result = match self {
                Self::QuickPaste => {
                    crate::app::commands::quick_paste_cmd::toggle_quick_paste(app).await
                }
                Self::RegionScreenshot => crate::app::commands::screenshot_cmd::show_region_selector(app, None, None).await,
                Self::TogglePrivacy => match app.try_state::<crate::app::ipc_host::DesktopHost>() {
                    Some(host) => match host.wait_for_startup().await {
                        Ok(()) => crate::app::commands::toggle_privacy_session(app.clone()).await.map(|_| ()),
                        Err(error) => Err(error),
                    },
                    None => Err("ClipboardHostUnavailable".into()),
                },
                Self::Screenshot => crate::app::commands::screenshot_cmd::capture_full_screen(app, None, None)
                    .await
                    .map(|_| ()),
                _ => return,
            };
            if let Err(error) = result {
                crate::warn!("[Wayland shortcuts] Action failed: {error}");
            }
        });
    }
}

type Bindings = Vec<(Action, String)>;
static BINDINGS: OnceLock<watch::Sender<Bindings>> = OnceLock::new();

pub(crate) fn sync(app: &AppHandle, requested: Bindings) {
    let mut bindings = Vec::new();
    for (action, key) in requested {
        if let Ok(key) = dzc_platform::shortcut::normalize_shortcut(&key) {
            if !bindings.iter().any(|(_, current)| *current == key) {
                bindings.push((action, key));
            }
        }
    }
    let sender = BINDINGS.get_or_init(|| {
        let (send, mut updates) = watch::channel(Vec::new());
        let app = app.clone();
        tauri::async_runtime::spawn(async move {
            loop {
                let bindings = updates.borrow_and_update().clone();
                if !bindings.is_empty() {
                    tokio::select! {
                        changed = updates.changed() => {
                            if changed.is_err() { break; }
                            continue;
                        }
                        result = listen(&app, &bindings) => {
                            if let Err(error) = result {
                                crate::info!("[Wayland shortcuts] {error}");
                            }
                        }
                    }
                }
                if updates.changed().await.is_err() {
                    break;
                }
            }
        });
        send
    });
    sender.send_if_modified(|current| {
        if *current == bindings {
            return false;
        }
        *current = bindings;
        true
    });
}

fn trigger(chord: &str) -> String {
    let (modifiers, key) = chord.rsplit_once('+').unwrap_or(("", chord));
    let modifiers = modifiers
        .split('+')
        .filter(|part| !part.is_empty())
        .map(|part| match part {
            "Ctrl" => "CTRL",
            "Alt" => "ALT",
            "Shift" => "SHIFT",
            "Super" => "LOGO",
            _ => part,
        });
    let key = match key {
        "Enter" => "Return",
        "Backspace" => "BackSpace",
        "Space" => "space",
        "PageUp" => "Page_Up",
        "PageDown" => "Page_Down",
        "CapsLock" => "Caps_Lock",
        "NumLock" => "Num_Lock",
        "ScrollLock" => "Scroll_Lock",
        "PrintScreen" => "Print",
        "ContextMenu" => "Menu",
        "Backquote" => "grave",
        "Minus" => "minus",
        "Equal" => "equal",
        "BracketLeft" => "bracketleft",
        "BracketRight" => "bracketright",
        "Backslash" => "backslash",
        "IntlBackslash" => "less",
        "Semicolon" => "semicolon",
        "Quote" => "apostrophe",
        "Comma" => "comma",
        "Period" => "period",
        "Slash" => "slash",
        "VolumeMute" => "XF86AudioMute",
        "VolumeDown" => "XF86AudioLowerVolume",
        "VolumeUp" => "XF86AudioRaiseVolume",
        "MediaTrackNext" => "XF86AudioNext",
        "MediaTrackPrevious" => "XF86AudioPrev",
        "MediaStop" => "XF86AudioStop",
        "MediaPlayPause" => "XF86AudioPlay",
        _ => key,
    };
    let key = if key.len() == 1 {
        key.to_ascii_lowercase()
    } else if let Some(keypad) = key.strip_prefix("Numpad") {
        format!("KP_{keypad}")
    } else {
        key.to_owned()
    };
    modifiers
        .chain(std::iter::once(key.as_str()))
        .collect::<Vec<_>>()
        .join("+")
}

fn desktop_id() -> String {
    // Tauri's Linux packages install DezirClip.desktop. An integrated
    // AppImage can instead be launched through a prefixed desktop file.
    for key in ["GIO_LAUNCHED_DESKTOP_FILE", "BAMF_DESKTOP_FILE_HINT"] {
        if let Some(id) = std::env::var_os(key).and_then(|path| {
            std::path::Path::new(&path)
                .file_stem()
                .and_then(|name| name.to_str())
                .map(str::to_owned)
        }) {
            if id == "DezirClip" || id.ends_with("-DezirClip") {
                return id;
            }
        }
    }
    "DezirClip".to_owned()
}

async fn listen(
    app: &AppHandle,
    bindings: &Bindings,
) -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let connection = Connection::session().await?;
    // Newer portals require an application ID on this exact connection before
    // any other portal call. Older releases and peers with an existing identity
    // can still use GlobalShortcuts even when registration is unavailable.
    let registry = Proxy::new(&connection, BUS, PATH, REGISTRY).await?;
    let _ = tokio::time::timeout(
        Duration::from_secs(4),
        registry.call::<_, _, ()>("Register", &(desktop_id(), Options::new())),
    )
    .await;
    let probe = Proxy::new(&connection, BUS, PATH, INTERFACE).await?;
    let _: u32 = tokio::time::timeout(Duration::from_secs(4), probe.get_property("version"))
        .await?
        .map_err(|_| "GlobalShortcuts portal is unavailable on this desktop")?;
    let daemon = zbus::fdo::DBusProxy::new(&connection).await?;
    let owner = daemon
        .get_name_owner(zbus::names::BusName::try_from(BUS)?)
        .await?;
    let portal = Proxy::new(&connection, owner.clone(), PATH, INTERFACE).await?;

    let sender = connection
        .unique_name()
        .ok_or("Portal session bus name is unavailable")?
        .trim_start_matches(':')
        .replace('.', "_");
    let token = format!("dezirclip_{}", uuid::Uuid::new_v4().simple());
    let request_path = |suffix: &str| format!("{PATH}/request/{sender}/{token}_{suffix}");
    let specs = || {
        bindings
            .iter()
            .map(|(action, key)| {
                let options = Options::from([
                    ("description", Value::from(action.description())),
                    ("preferred_trigger", Value::from(trigger(key))),
                ]);
                (key.as_str(), options)
            })
            .collect::<Vec<_>>()
    };
    // Plasma 5 reads the draft-era shortcuts option during CreateSession.
    let create = Proxy::new(
        &connection,
        owner.clone(),
        request_path("create"),
        "org.freedesktop.portal.Request",
    )
    .await?;
    let mut response = create.receive_signal("Response").await?;
    let returned: OwnedObjectPath = portal
        .call(
            "CreateSession",
            &(Options::from([
                ("handle_token", Value::from(format!("{token}_create"))),
                ("session_handle_token", Value::from(token.clone())),
                ("shortcuts", Value::from(specs())),
            ]),),
        )
        .await?;
    if returned.as_str() != create.path().as_str() {
        return Err("Unexpected shortcut request path".into());
    }
    let reply = tokio::time::timeout(Duration::from_secs(8), response.next())
        .await?
        .ok_or("GlobalShortcuts session response unavailable")?;
    let body = reply.body();
    let (code, result): (u32, Options<'_>) = body.deserialize()?;
    if code != 0 {
        return Err("Desktop declined the global shortcut session".into());
    }
    let session: OwnedObjectPath = result
        .get("session_handle")
        .ok_or("Missing global shortcut session handle")?
        .downcast_ref::<&str>()?
        .try_into()?;
    let mut activated = portal.receive_signal("Activated").await?;
    let session_proxy = Proxy::new(
        &connection,
        owner.clone(),
        session.clone(),
        "org.freedesktop.portal.Session",
    )
    .await?;
    let mut closed = session_proxy.receive_signal("Closed").await?;
    let bind = Proxy::new(
        &connection,
        owner,
        request_path("bind"),
        "org.freedesktop.portal.Request",
    )
    .await?;
    let mut response = bind.receive_signal("Response").await?;
    let returned: OwnedObjectPath = portal
        .call(
            "BindShortcuts",
            &(
                &session,
                specs(),
                "",
                Options::from([("handle_token", Value::from(format!("{token}_bind")))]),
            ),
        )
        .await?;
    if returned.as_str() != bind.path().as_str() {
        return Err("Unexpected shortcut binding request path".into());
    }
    let reply = tokio::time::timeout(Duration::from_secs(120), response.next())
        .await?
        .ok_or("GlobalShortcuts binding response unavailable")?;
    let (code, _): (u32, Options<'_>) = reply.body().deserialize()?;
    if code != 0 {
        return Err("Desktop declined global shortcut bindings".into());
    }

    loop {
        let signal = tokio::select! {
            _ = closed.next() => break,
            value = activated.next() => value,
        };
        let Some(signal) = signal else {
            break;
        };
        let body = signal.body();
        let (handle, id, _, options): (OwnedObjectPath, &str, u64, Options<'_>) =
            body.deserialize()?;
        if handle == session {
            if let Some((action, key)) = bindings.iter().find(|(_, key)| key == id) {
                if crate::global_state::IS_RECORDING.load(Ordering::Acquire) {
                    let _ = app.emit("hotkey-recorded", key);
                    continue;
                }
                let token = options
                    .get("activation_token")
                    .and_then(|value| value.downcast_ref::<&str>().ok())
                    .map(str::to_owned);
                action.invoke(app.clone(), token);
            }
        }
    }
    Ok(())
}
