use dzc_core::qr;
use base64::Engine;

pub(crate) mod zoom;

#[tauri::command]
pub fn set_history_qr_zoom(window: tauri::Window, modules: u32) {
    if window.label() == "main" {
        let main = window.clone();
        let _ = window.run_on_main_thread(move || zoom::apply(&main, modules));
    }
}

/// Generate a QR code PNG for `content` at the given pixel size and return
/// the image as a `data:image/png;base64,...` data-URL string.
///
/// The frontend calls this via `invoke("generate_qr_png", { content, sizePx })`.
#[tauri::command]
pub fn generate_qr_png(content: String, size_px: u32) -> Result<String, String> {
    let bytes = qr::generate_qr_png(&content, size_px).map_err(|e| e.to_string())?;
    let b64 = base64::engine::general_purpose::STANDARD.encode(&bytes);
    Ok(format!("data:image/png;base64,{b64}"))
}

/// Generate a QR code SVG string for `content`.
///
/// The frontend calls this via `invoke("generate_qr_svg", { content })`.
#[tauri::command]
pub fn generate_qr_svg(content: String) -> Result<String, String> {
    qr::generate_qr_svg(&content).map_err(|e| e.to_string())
}

#[tauri::command]
pub async fn get_history_qr(
    window: tauri::WebviewWindow, state: tauri::State<'_, crate::app::ipc_host::DesktopHost>,
    item_id: i64, expected_host_instance_id: String, expected_privacy_epoch: u64, allow_sensitive: bool,
) -> Result<dzc_host::wire::DesktopQrPreview, String> {
    if window.label() != "main" || !window.is_visible().unwrap_or(false)
        || (allow_sensitive && !window.is_focused().unwrap_or(false))
    {
        return Err("QrPreviewUnavailable".into());
    }
    state.history_qr(dzc_host::wire::DesktopEntryParams {
        id: item_id, service_instance_id: expected_host_instance_id,
        expected_epoch: expected_privacy_epoch, reveal: allow_sensitive,
        thumbnail_dimension: None, include_video_frame: None, omit_ocr_text: None,
    }).await
}

#[tauri::command]
pub async fn copy_history_qr(
    window: tauri::WebviewWindow, item_id: i64, expected_host_instance_id: String,
    expected_privacy_epoch: u64, allow_sensitive: bool, content_sha256: String,
) -> Result<(), String> {
    use dzc_host::wire::{DesktopQrCopyParams, LibraryStateParams, Method};
    let request = DesktopQrCopyParams {
        id: item_id, service_instance_id: expected_host_instance_id.clone(),
        expected_epoch: expected_privacy_epoch, reveal: allow_sensitive, content_sha256,
    };
    let scope = LibraryStateParams {
        service_instance_id: expected_host_instance_id, expected_epoch: expected_privacy_epoch,
    };
    crate::services::clipboard_ops::copy_host_result(window, scope, allow_sensitive,
        Method::DesktopClipboardQrCopy, Method::DesktopClipboardQrOffer, request).await
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_generate_qr_png_returns_data_url() {
        let result = generate_qr_png("https://example.com".to_string(), 256);
        assert!(result.is_ok());
        let url = result.unwrap();
        assert!(
            url.starts_with("data:image/png;base64,"),
            "expected data URL prefix, got: {url}"
        );
        // base64 part should be non-trivial (> 100 chars for a QR PNG)
        assert!(url.len() > 50, "data URL too short: {}", url.len());
    }

    #[test]
    fn test_generate_qr_svg_returns_svg() {
        let result = generate_qr_svg("https://example.com".to_string());
        assert!(result.is_ok());
        let svg = result.unwrap();
        assert!(svg.contains("<svg"), "SVG should contain <svg tag");
        assert!(svg.contains("</svg>"), "SVG should contain closing tag");
    }

    #[test]
    fn test_generate_qr_png_empty_content() {
        let result = generate_qr_png(String::new(), 256);
        assert!(
            result.is_ok(),
            "empty content should still produce a QR code"
        );
    }
}
