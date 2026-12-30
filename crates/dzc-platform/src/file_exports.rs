//! Native clipboard, drag and editor exports share one revocable lifetime.
#[cfg(any(target_os = "windows", target_os = "linux"))]
use crate::runtime::clipboard_failure;
use dzc_core::ports::{ClipboardAuthorization, ClipboardFile, PlatformResult};
use dzc_protocol::{Capability, PlatformError};

#[cfg(target_os = "macos")]
fn clipboard_failure(operation: Capability) -> PlatformError {
    PlatformError::failed(operation)
}

pub fn revoke() -> PlatformResult<()> {
    crate::private_files::revoke().map_err(|_| PlatformError::failed(Capability::Write))
}

/// Local export handles for the native platform. External Surface responses exclude these paths.
pub struct PrivateFileExport(crate::private_files::BoundExport);
impl PrivateFileExport {
    pub fn close(&mut self) -> PlatformResult<()> {
        self.0
            .close()
            .map_err(|_| PlatformError::failed(Capability::Write))
    }
    pub fn paths(&self) -> PlatformResult<Vec<String>> {
        self.0
            .paths()
            .map_err(|_| clipboard_failure(Capability::Write))
    }
    pub fn is_current(&self) -> bool {
        self.0.paths().is_ok()
    }
    pub fn modified(&self, index: usize) -> PlatformResult<std::time::SystemTime> {
        self.0
            .modified(index)
            .map_err(|_| clipboard_failure(Capability::Write))
    }
    pub fn read(&self, index: usize) -> PlatformResult<Vec<u8>> {
        self.0
            .read(index)
            .map_err(|_| clipboard_failure(Capability::Write))
    }
    pub fn retain(self) {
        self.0.retain();
    }
}
pub fn private_file_export(
    export: dzc_core::ports::AuthorizedFileExport,
) -> PlatformResult<PrivateFileExport> {
    crate::private_files::BoundExport::new(export.files, export.authorization)
        .map(PrivateFileExport)
        .map_err(|_| clipboard_failure(Capability::Write))
}

pub fn private_attachment_export(
    export: dzc_core::ports::AuthorizedFileExport,
) -> PlatformResult<PrivateFileExport> {
    crate::private_files::BoundExport::attachment(export.files, export.authorization)
        .map(PrivateFileExport)
        .map_err(|_| clipboard_failure(Capability::Write))
}

#[cfg(target_os = "linux")]
pub fn private_email_attachment_export(
    export: dzc_core::ports::AuthorizedFileExport,
) -> PlatformResult<PrivateFileExport> {
    crate::private_files::BoundExport::email_attachment(export.files, export.authorization)
        .map(PrivateFileExport)
        .map_err(|_| clipboard_failure(Capability::Write))
}

pub fn prepare_private_files(
    files: Vec<ClipboardFile>,
    authorization: ClipboardAuthorization,
) -> PlatformResult<PrivateFileExport> {
    crate::private_files::BoundExport::readonly(files, authorization)
        .map(PrivateFileExport)
        .map_err(|_| clipboard_failure(Capability::Write))
}
