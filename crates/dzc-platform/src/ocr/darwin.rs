use super::OcrError;
use std::{
    ffi::{CStr, c_char},
    io::Cursor,
};

unsafe extern "C" {
    fn dzc_vision_text(bytes: *const u8, length: usize) -> *mut c_char;
}

#[derive(Debug)]
pub struct OcrService;

impl OcrService {
    pub fn new() -> Result<Self, OcrError> {
        // The desktop application requires macOS 13 or later.
        Ok(Self)
    }

    pub fn recognize(&self, bytes: &[u8]) -> Result<String, OcrError> {
        let image = image::ImageReader::new(Cursor::new(bytes))
            .with_guessed_format()
            .map_err(|e| OcrError::ImageError(e.into()))?;
        let (width, height) = image.into_dimensions()?;
        if width == 0 || height == 0 || u64::from(width) * u64::from(height) > 64 * 1024 * 1024 {
            return Err(OcrError::OcrFailed("Image dimensions out of range".into()));
        }
        // SAFETY: Vision completes synchronously before releasing the borrowed
        // input. The bridge returns null or a strdup allocation owned by us.
        let text = unsafe { dzc_vision_text(bytes.as_ptr(), bytes.len()) };
        if text.is_null() {
            return Err(OcrError::OcrFailed(
                "Apple Vision recognition failed".into(),
            ));
        }
        let result = unsafe { CStr::from_ptr(text) }
            .to_string_lossy()
            .into_owned();
        unsafe { libc::free(text.cast()) };
        Ok(result)
    }
}

#[cfg(test)]
mod tests {
    #[test]
    fn rejects_invalid_images_before_entering_vision() {
        assert!(
            super::OcrService::new()
                .unwrap()
                .recognize(b"invalid")
                .is_err()
        );
    }
}
