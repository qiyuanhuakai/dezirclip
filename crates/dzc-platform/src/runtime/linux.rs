use super::*;
use crate::wayland::{WaylandError, WaylandStatus};

pub fn clipboard_probe() -> CapabilityState {
    if !crate::wayland::requested() {
        return super::x11::clipboard_probe();
    }
    wayland_clipboard_capability(&crate::wayland::WaylandClipboardBackend::probe())
}

pub(super) fn wayland_clipboard_capability(
    probe: &Result<WaylandStatus, WaylandError>,
) -> CapabilityState {
    match probe {
        Ok(status) => CapabilityState::available(status.protocol.backend_name(), false),
        Err(error) => CapabilityState::unsupported(
            "native-wayland",
            match error {
                WaylandError::PermissionDenied => {
                    UnsupportedReason::PermissionDenied
                }
                WaylandError::DataControlUnavailable => {
                    UnsupportedReason::ExtensionUnavailable
                }
                WaylandError::DisabledByConfiguration => {
                    UnsupportedReason::DisabledByConfiguration
                }
                _ => UnsupportedReason::ConnectionUnavailable,
            },
        ),
    }
    .with_probe("wayland_data_device_roundtrip")
}
pub fn source_probe() -> CapabilityState {
    if !crate::wayland::requested() {
        return super::x11::source_probe();
    }
    CapabilityState::unsupported(
        "wayland-data-control-no-source-identity",
        UnsupportedReason::ProtocolLimit,
    )
    .with_probe("data_control_protocol_contract")
}
pub fn source() -> PlatformResult<SourceIdentity> {
    if !crate::wayland::requested() {
        return super::x11::source();
    }
    Err(PlatformError::unsupported(
        Capability::ResolveSource,
        UnsupportedReason::ProtocolLimit,
    ))
}
pub fn paste_probe() -> CapabilityState {
    if !crate::wayland::requested() {
        return super::x11::paste_probe();
    }
    CapabilityState::unsupported(
        "wayland-authorized-paste-not-attached",
        UnsupportedReason::AdapterUnavailable,
    )
    .with_probe("no_authorized_portal_session")
}
pub fn paste() -> PlatformResult<()> {
    if !crate::wayland::requested() {
        return super::x11::paste();
    }
    Err(PlatformError::unsupported(
        Capability::AutoPaste,
        UnsupportedReason::AdapterUnavailable,
    ))
}
