use crate::{Host, Session};
#[cfg(target_os = "macos")]
use dzc_platform::darwin_paste::PasteTarget as RememberedFocus;
#[cfg(any(target_os = "linux", target_os = "windows"))]
use dzc_platform::runtime::{QueueInputTarget, RememberedFocus};
use dzc_protocol::wire::*;
use serde_json::Value;
use std::{
    sync::Mutex,
    time::{Duration, Instant},
};

pub(super) const TIMEOUT: Duration = Duration::from_secs(120);

fn quick_copy_params(selection: QuickPasteParams) -> DesktopCopyParams {
    DesktopCopyParams {
        id: selection.id,
        service_instance_id: selection.service_instance_id,
        expected_epoch: selection.expected_epoch,
        reveal: false,
        paste: true,
        with_format: None,
        derived_text: None,
        image_as_base64: None,
        // Quick paste preserves entries even when main-window paste consumes them.
        delete_after_use: Some(false),
        move_to_top: None,
        expected_paste_target: None,
    }
}

struct FocusTicket {
    token: String,
    state: RuntimeState,
    target: Option<RememberedFocus>,
    foreground_copy: bool,
    expires: Instant,
}
#[derive(Default)]
pub(super) struct FocusSlot(Mutex<Option<FocusTicket>>);
impl FocusSlot {
    pub(super) fn active(&self) -> bool {
        self.0.lock().is_ok_and(|mut slot| {
            if slot
                .as_ref()
                .is_some_and(|item| item.expires <= Instant::now())
            {
                *slot = None;
            }
            slot.is_some()
        })
    }
}

impl Host {
    pub(crate) fn quick_request(
        &self,
        session: &Session,
        method: Method,
        params: Value,
    ) -> Result<Value, WireErrorCode> {
        let invalid = |_| WireErrorCode::InvalidRequest;
        let instance = params["service_instance_id"]
            .as_str()
            .ok_or(WireErrorCode::InvalidRequest)?;
        let epoch = params["expected_epoch"]
            .as_u64()
            .ok_or(WireErrorCode::InvalidRequest)?;
        self.check_library_state(session, instance, epoch)?;
        #[cfg(any(target_os = "linux", target_os = "windows"))]
        let copy_only = dzc_platform::runtime::is_native_wayland();
        #[cfg(target_os = "macos")]
        let copy_only = false;
        session.require(Permission::ClipboardCopy)?;
        let peer = session.peer.as_ref().ok_or(WireErrorCode::PermissionDenied)?;
        let mut slot = session
            .quick
            .0
            .lock()
            .map_err(|_| WireErrorCode::Unavailable)?;
        if slot
            .as_ref()
            .is_some_and(|t| t.expires <= Instant::now() || t.state.privacy_epoch != epoch)
        {
            *slot = None;
        }
        if method == Method::DesktopQuickBegin {
            if slot.is_some() {
                return Err(WireErrorCode::Busy);
            }
            let can_copy = self.actions.can_copy();
            #[cfg(target_os = "macos")]
            let foreground_copy = false;
            #[cfg(any(target_os = "linux", target_os = "windows"))]
            let foreground_copy = !can_copy && copy_only
                && dzc_platform::runtime::needs_foreground_clipboard();
            if !(can_copy || foreground_copy) {
                return Err(WireErrorCode::UnsupportedCapability);
            }
            let state = self.snapshot()?;
            let target = (!copy_only && self.actions.can_paste() && session.require(Permission::ClipboardPaste).is_ok())
                .then(|| {
                    #[cfg(target_os = "macos")]
                    { peer.pid().and_then(RememberedFocus::capture) }
                    #[cfg(any(target_os = "linux", target_os = "windows"))]
                    { RememberedFocus::capture_window(peer).ok() }
                })
                .flatten();
            if !crate::same_surface_state(&state, &self.snapshot()?) {
                return Err(WireErrorCode::HistoryRevisionChanged);
            }
            let token = uuid::Uuid::new_v4().to_string();
            // A copy-only Darwin ticket still uses the helper's pasteboard.
            // It must not be confused with a Wayland foreground offer.
            let manual_copy = (cfg!(target_os = "macos") && target.is_none()).then_some(true);
            *slot = Some(FocusTicket {
                token: token.clone(),
                state: state.clone(),
                target,
                foreground_copy,
                expires: Instant::now() + TIMEOUT,
            });
            return Ok(serde_json::json!(QuickTicket {
                token,
                state,
                foreground_copy: foreground_copy.then_some(true),
                manual_copy,
            }));
        }
        if slot.as_ref().map(|t| t.token.as_str()) != params["token"].as_str() {
            return Err(WireErrorCode::NotFound);
        }
        let ticket = slot.take().ok_or(WireErrorCode::NotFound)?;
        drop(slot);
        match method {
            Method::DesktopQuickDismiss => {
                let p: QuickDismissParams = serde_json::from_value(params).map_err(invalid)?;
                if let Some(target) = ticket.target.filter(|_| p.restore) {
                    #[cfg(any(target_os = "linux", target_os = "windows"))]
                    target.restore().map_err(|_| WireErrorCode::Unavailable)?;
                    #[cfg(target_os = "macos")]
                    if !target.restore() { return Err(WireErrorCode::Unavailable); }
                }
                Ok(serde_json::json!(OperationResult { performed: true }))
            }
            Method::DesktopQuickInsert | Method::DesktopQuickPaste | Method::DesktopQuickOffer => {
                if method != Method::DesktopQuickInsert && ticket.foreground_copy != (method == Method::DesktopQuickOffer) {
                    return Err(WireErrorCode::UnsupportedCapability);
                }
                let p: QuickPasteParams = serde_json::from_value(params).map_err(invalid)?;
                let current = self.snapshot()?;
                if current.privacy_epoch != epoch {
                    return Err(WireErrorCode::PrivacyEpochChanged);
                }
                if current.history_revision != p.expected_history_revision {
                    return Err(WireErrorCode::HistoryRevisionChanged);
                }
                #[cfg(target_os = "macos")]
                let bound = ticket.target.map(|target| {
                    if target.restore() { Ok(target) } else { Err(WireErrorCode::Unavailable) }
                }).transpose()?;
                #[cfg(any(target_os = "linux", target_os = "windows"))]
                let bound = ticket.target.as_ref().map(|target| {
                    let target = target.restore().map_err(|_| WireErrorCode::Unavailable)?;
                    QueueInputTarget::prepare(target).map_err(|_| WireErrorCode::Unavailable)
                }).transpose()?;
                if !crate::same_surface_state(&current, &self.snapshot()?) {
                    return Err(WireErrorCode::HistoryRevisionChanged);
                }
                if method == Method::DesktopQuickInsert {
                    #[cfg(target_os = "linux")]
                    return self.wayland_insert(session, quick_copy_params(p), true);
                    #[cfg(not(target_os = "linux"))]
                    return Err(WireErrorCode::UnsupportedCapability);
                }
                let Some(bound) = bound else {
                    let mut request = quick_copy_params(p);
                    request.paste = false;
                    request.move_to_top = Some(false);
                    #[cfg(any(target_os = "linux", target_os = "windows"))]
                    if ticket.foreground_copy {
                        return self.foreground_clipboard_snapshot(session, request);
                    }
                    return self.desktop_copy_bound(session, request, None);
                };
                self.desktop_copy_bound(session, quick_copy_params(p), Some((bound, current)))
            }
            _ => Err(WireErrorCode::InvalidRequest),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn quick_paste_preserves_the_entry_and_uses_the_saved_promotion_policy() {
        let request = quick_copy_params(QuickPasteParams {
            id: 7,
            token: "selection".into(),
            service_instance_id: "profile".into(),
            expected_epoch: 8,
            expected_history_revision: 9,
        });
        assert_eq!((request.id, request.expected_epoch), (7, 8));
        assert!(request.paste);
        assert_eq!(request.delete_after_use, Some(false));
        assert_eq!(request.move_to_top, None);
    }
}
