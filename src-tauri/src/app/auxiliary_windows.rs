use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Mutex, OnceLock};
use std::time::{Duration, Instant};

use dzc_core::api::HistoryService;
use tauri::{AppHandle, Manager, WebviewUrl, WebviewWindow, WebviewWindowBuilder};

// Creation and showing must be one operation: the idle collector otherwise
// sees a newly built, still-hidden overlay and destroys it before its first use.
static WINDOW_OPERATIONS: Mutex<()> = Mutex::new(());
static ACTIVITY_EPOCH: OnceLock<Instant> = OnceLock::new();
static QUICK_PASTE_ACTIVITY_MS: AtomicU64 = AtomicU64::new(0);
static REGION_SELECT_ACTIVITY_MS: AtomicU64 = AtomicU64::new(0);
static NEXT_GENERATION: AtomicU64 = AtomicU64::new(0);
static QUICK_PASTE_INSTANCE: AuxiliaryInstance = AuxiliaryInstance::new();
static REGION_SELECT_INSTANCE: AuxiliaryInstance = AuxiliaryInstance::new();

fn scoped_document(label: &str) -> Option<(&'static str, &'static str, &'static str)> {
    match label {
        "region-select" => Some((
            "region-select.html",
            "region-select.html",
            "index.html?window=region-select",
        )),
        "quick-paste" => Some((
            "quick-paste.html",
            "quick-paste.html?window=quick-paste",
            "index.html?window=quick-paste",
        )),
        _ => None,
    }
}

struct AuxiliaryInstance {
    generation: AtomicU64,
    ready_generation: AtomicU64,
}

impl AuxiliaryInstance {
    const fn new() -> Self {
        Self {
            generation: AtomicU64::new(0),
            ready_generation: AtomicU64::new(0),
        }
    }

    fn mark_ready(&self, generation: u64) -> bool {
        if generation == 0 || self.generation.load(Ordering::SeqCst) != generation {
            return false;
        }
        self.ready_generation.fetch_max(generation, Ordering::SeqCst);
        true
    }

    fn ready(&self, generation: u64) -> bool {
        generation != 0
            && self.generation.load(Ordering::SeqCst) == generation
            && self.ready_generation.load(Ordering::SeqCst) == generation
    }

    fn expect(&self, generation: u64) {
        self.ready_generation.store(0, Ordering::SeqCst);
        self.generation.store(generation, Ordering::SeqCst);
    }
}

fn instance(label: &str) -> Option<&'static AuxiliaryInstance> {
    match label {
        "quick-paste" => Some(&QUICK_PASTE_INSTANCE),
        "region-select" => Some(&REGION_SELECT_INSTANCE),
        _ => None,
    }
}

/// The renderer's acknowledgement must not take WINDOW_OPERATIONS: a cold
/// opener holds that lock while waiting for this atomic signal.
pub fn mark_ready(label: &str, generation: u64) -> bool {
    instance(label)
        .map(|instance| instance.mark_ready(generation))
        .unwrap_or(false)
}

fn append_instance_query(url: &str, generation: u64) -> String {
    let (path, fragment) = url.split_once('#').unwrap_or((url, ""));
    let separator = if path.contains('?') { '&' } else { '?' };
    let suffix = if fragment.is_empty() {
        String::new()
    } else {
        format!("#{fragment}")
    };
    format!("{path}{separator}instance={generation}{suffix}")
}

fn build_window(app: &AppHandle, label: &str, legacy_route: Option<&str>) -> Result<WebviewWindow, String> {
    let mut config = app
        .config()
        .app
        .windows
        .iter()
        .find(|config| config.label == label)
        .cloned()
        .ok_or_else(|| format!("Auxiliary window '{label}' is not configured"))?;
    if label == "region-select" {
        // A parked selector needs its document, not a display-sized GPU surface.
        // Its show path restores monitor geometry before making it visible.
        config.width = 1.0;
        config.height = 1.0;
    }
    if let Some(route) = legacy_route {
        config.url = WebviewUrl::App(route.into());
    }
    #[cfg(target_os = "linux")]
    if label == "quick-paste" || label == "region-select" && dzc_platform::runtime::is_native_wayland() {
        // GTK fixes the mapped size of a non-resizable window. These
        // transparent auxiliaries change size between uses.
        config.resizable = true;
    }
    if let Some(instance) = instance(label) {
        let generation = NEXT_GENERATION.fetch_add(1, Ordering::SeqCst) + 1;
        match &mut config.url {
            WebviewUrl::App(path) => {
                *path = append_instance_query(&path.to_string_lossy(), generation).into();
            }
            WebviewUrl::External(url) | WebviewUrl::CustomProtocol(url) => {
                url.query_pairs_mut()
                    .append_pair("instance", &generation.to_string());
            }
            _ => return Err(format!("Unsupported auxiliary window URL for '{label}'")),
        }
        instance.expect(generation);
    }
    WebviewWindowBuilder::from_config(app, &config)
        .and_then(|builder| builder.build())
        .map_err(|err| format!("Failed to build auxiliary window '{label}': {err}"))
}

fn uses_legacy_theme_document(app: &AppHandle) -> bool {
    let Some(db) = app.try_state::<HistoryService>() else {
        return false;
    };
    db.desktop_setting("app.theme").ok().flatten().is_some_and(|selection| {
        selection.strip_prefix("custom:").is_some_and(|id| {
            db.custom_theme(id).map_or(true, |theme| theme.version == 1)
        })
    })
}

fn sync_scoped_document(
    window: &WebviewWindow,
    scoped_path: &str,
    route: &str,
    legacy: bool,
) -> Result<(), String> {
    if window.is_visible().map_err(|error| error.to_string())? {
        return Ok(());
    }
    let url = window.url().map_err(|error| error.to_string())?;
    if url.path().ends_with(scoped_path) != legacy {
        return Ok(());
    }
    let generation = NEXT_GENERATION.fetch_add(1, Ordering::SeqCst) + 1;
    let url = url.join(&append_instance_query(route, generation)).map_err(|error| error.to_string())?;
    // Keep the same native window. Destroyed selectors invalidate all capture
    // sessions, including a newer request already preparing its own frame.
    window.navigate(url).map_err(|error| error.to_string())?;
    if let Some(instance) = instance(window.label()) {
        instance.expect(generation);
    }
    Ok(())
}

fn wait_for_instance_ready(instance: &AuxiliaryInstance, generation: u64, timeout: Duration) -> bool {
    let started = Instant::now();
    while !instance.ready(generation) {
        if started.elapsed() >= timeout {
            return false;
        }
        std::thread::sleep(Duration::from_millis(8));
    }
    true
}

fn wait_until_ready(label: &str) -> Result<(), String> {
    let Some(instance) = instance(label) else {
        return Ok(());
    };
    let generation = instance.generation.load(Ordering::SeqCst);
    if !wait_for_instance_ready(instance, generation, Duration::from_millis(1500)) {
        crate::warn!("[auxiliary-windows] '{label}' instance {generation} was not ready in time");
        return Err(format!("Auxiliary window '{label}' is not ready"));
    }
    Ok(())
}

fn activity_clock_ms() -> u64 {
    (ACTIVITY_EPOCH.get_or_init(Instant::now).elapsed().as_millis() as u64).saturating_add(1)
}

fn last_activity(label: &str) -> Option<&'static AtomicU64> {
    match label {
        "quick-paste" => Some(&QUICK_PASTE_ACTIVITY_MS),
        "region-select" => Some(&REGION_SELECT_ACTIVITY_MS),
        _ => None,
    }
}

/// Show and hide paths can call this while already holding WINDOW_OPERATIONS.
pub fn record_activity(label: &str) {
    if let Some(activity) = last_activity(label) {
        activity.fetch_max(activity_clock_ms(), Ordering::SeqCst);
    }
}

fn should_collect(
    visible: bool,
    force: bool,
    last_activity_ms: u64,
    now_ms: u64,
    grace_ms: u64,
) -> bool {
    force
        || (!visible
            && (last_activity_ms == 0 || now_ms.saturating_sub(last_activity_ms) >= grace_ms))
}

/// Run off the main thread: building and querying windows dispatch to it.
pub fn with_window<T>(
    app: &AppHandle,
    label: &str,
    action: impl FnOnce(&WebviewWindow, bool) -> Result<T, String>,
) -> Result<T, String> {
    if crate::app::idle_destroyer::runs_on_main_thread() {
        return Err("Auxiliary windows must be opened off the main thread".to_string());
    }
    let _guard = WINDOW_OPERATIONS
        .lock()
        .map_err(|err| format!("Auxiliary window lock poisoned: {err}"))?;
    let document = scoped_document(label);
    let legacy = document.is_some() && uses_legacy_theme_document(app);
    let (window, created) = match app.get_webview_window(label) {
        Some(window) => {
            if let Some((path, scoped_route, legacy_route)) = document {
                let route = if legacy { legacy_route } else { scoped_route };
                sync_scoped_document(&window, path, route, legacy)?;
            }
            (window, false)
        }
        None => {
            let legacy_route = document.and_then(|(_, _, route)| legacy.then_some(route));
            (build_window(app, label, legacy_route)?, true)
        }
    };
    wait_until_ready(label)?;
    action(&window, created)
}

/// Serialize collection with creation/showing, then wait for asynchronous label
/// release so the next hotkey cannot reuse a handle already being destroyed.
pub fn destroy_windows(
    app: &AppHandle,
    labels: &[&str],
    keep_visible: bool,
    idle_grace_seconds: u64,
) {
    if crate::app::idle_destroyer::runs_on_main_thread() {
        crate::warn!("[auxiliary-windows] Skipped collection on the main thread");
        return;
    }
    let _guard = match WINDOW_OPERATIONS.lock() {
        Ok(guard) => guard,
        Err(err) => {
            crate::warn!("[auxiliary-windows] Window lock poisoned: {err}");
            return;
        }
    };
    destroy_windows_locked(app, labels, keep_visible, idle_grace_seconds);
}

/// Release a previously warmed fallback after selecting MyGo. A fallback
/// already shown by a newer request keeps its normal idle lifetime.
pub fn release_unused_quick_paste(app: AppHandle) {
    std::thread::spawn(move || {
        let Ok(_guard) = WINDOW_OPERATIONS.lock() else { return };
        if crate::app::surface_supervisor::enabled(&app) {
            destroy_windows_locked(&app, &["quick-paste"], true, 0);
        }
    });
}

// The caller holds WINDOW_OPERATIONS and runs off the main thread.
fn destroy_windows_locked(app: &AppHandle, labels: &[&str], keep_visible: bool, idle_grace_seconds: u64) {
    for label in labels {
        let Some(window) = app.get_webview_window(label) else {
            continue;
        };
        let visible = window.is_visible().unwrap_or(true);
        // A capture can hide its native surface before its IPC hide arrives.
        // Keep long visible sessions recent during that brief handoff too.
        if visible {
            record_activity(label);
        }
        let activity_ms = last_activity(label)
            .map(|activity| activity.load(Ordering::SeqCst))
            .unwrap_or(0);
        if !should_collect(
            visible,
            !keep_visible,
            activity_ms,
            activity_clock_ms(),
            idle_grace_seconds.saturating_mul(1000),
        ) {
            continue;
        }
        if let Err(err) = window.destroy() {
            crate::warn!("[auxiliary-windows] Failed to destroy '{label}': {err}");
            continue;
        }
        let started = Instant::now();
        while app.get_webview_window(label).is_some() {
            if started.elapsed() >= Duration::from_millis(800) {
                crate::warn!("[auxiliary-windows] Timed out releasing '{label}'");
                break;
            }
            std::thread::sleep(Duration::from_millis(5));
        }
    }
}

#[cfg(test)]
mod tests {
    use super::{append_instance_query, should_collect, wait_for_instance_ready, AuxiliaryInstance, Ordering};
    use std::time::Duration;

    #[test]
    fn collector_preserves_a_visible_fallback() {
        assert!(should_collect(false, false, 9_000, 9_001, 0));
        assert!(!should_collect(true, false, 9_000, 9_001, 0));
    }

    #[test]
    fn timeout_allows_late_acknowledgement_and_a_recreated_window_requires_a_new_one() {
        let instance = AuxiliaryInstance::new();
        instance.generation.store(21, Ordering::SeqCst);
        assert!(!wait_for_instance_ready(&instance, 21, Duration::ZERO));
        assert!(instance.mark_ready(21));
        assert!(wait_for_instance_ready(&instance, 21, Duration::ZERO));

        instance.ready_generation.store(0, Ordering::SeqCst);
        instance.generation.store(22, Ordering::SeqCst);
        assert!(!instance.mark_ready(21));
        assert!(!wait_for_instance_ready(&instance, 22, Duration::ZERO));
        assert!(instance.mark_ready(22));
        assert!(wait_for_instance_ready(&instance, 22, Duration::ZERO));
    }

    #[test]
    fn only_the_current_instance_acknowledgement_allows_showing() {
        let instance = AuxiliaryInstance::new();
        instance.generation.store(11, Ordering::SeqCst);
        assert!(!instance.mark_ready(10));
        assert!(!instance.ready(11));
        assert!(instance.mark_ready(11));
        assert!(instance.ready(11));

        instance.ready_generation.store(0, Ordering::SeqCst);
        instance.generation.store(12, Ordering::SeqCst);
        assert!(!instance.mark_ready(11));
        assert!(!instance.ready(12));
        assert!(instance.mark_ready(12));
        assert!(instance.ready(12));
    }

    #[test]
    fn instance_query_preserves_the_window_route_and_fragment() {
        assert_eq!(
            append_instance_query("index.html?window=quick-paste#search", 42),
            "index.html?window=quick-paste&instance=42#search"
        );
        assert_eq!(append_instance_query("index.html", 43), "index.html?instance=43");
    }

    #[test]
    fn a_recently_hidden_overlay_keeps_its_full_idle_grace() {
        assert!(!should_collect(false, false, 9_000, 10_000, 60_000));
        assert!(!should_collect(false, false, 9_000, 68_999, 60_000));
        assert!(!should_collect(true, false, 9_000, 100_000, 60_000));
    }

    #[test]
    fn an_expired_or_untracked_hidden_overlay_can_be_collected() {
        assert!(should_collect(false, false, 9_000, 69_000, 60_000));
        assert!(should_collect(false, false, 0, 10_000, 60_000));
    }

    #[test]
    fn an_explicit_gpu_restart_bypasses_visibility_and_idle_grace() {
        assert!(should_collect(false, true, 9_000, 10_000, 60_000));
        assert!(should_collect(true, true, 9_000, 10_000, 60_000));
    }
}
