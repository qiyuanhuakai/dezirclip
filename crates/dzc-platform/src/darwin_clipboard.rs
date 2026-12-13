//! The Darwin helper owns pasteboard access on its process main thread.
use dzc_core::{
    capture::{
        CaptureData, CaptureFailure, CaptureReadRequest, CaptureReader, CaptureStage,
        PrivacyHintAvailability, PrivacyPreflight,
    },
    ports::{ClipboardPayload, PrivacyHint},
};
use objc2::rc::{Retained, autoreleasepool};
use objc2::runtime::ProtocolObject;
use objc2_app_kit::{NSPasteboard, NSPasteboardItem, NSPasteboardTypeString};
use objc2_app_kit::{NSPasteboardTypeFileURL, NSPasteboardTypeHTML, NSPasteboardWriting};
use objc2_foundation::{NSArray, NSData, NSString, NSURL};
use std::{io, marker::PhantomData, rc::Rc};

pub struct MainThreadClipboard {
    pasteboard: Retained<NSPasteboard>,
    _thread: PhantomData<Rc<()>>,
}

impl MainThreadClipboard {
    pub fn open() -> io::Result<Self> {
        if unsafe { libc::pthread_main_np() } != 1 {
            return Err(io::Error::new(
                io::ErrorKind::Unsupported,
                "Darwin clipboard requires the main thread",
            ));
        }
        Ok(Self {
            pasteboard: autoreleasepool(|_| NSPasteboard::generalPasteboard()),
            _thread: PhantomData,
        })
    }

    pub fn change_count(&self) -> isize {
        autoreleasepool(|_| self.pasteboard.changeCount())
    }

    pub fn write_text(&mut self, text: &str) -> io::Result<()> {
        self.write_text_owned(text).map(|_| ())
    }

    /// The ownership count returned by clearContents identifies this write,
    /// even if a different process takes the pasteboard again immediately.
    pub fn write_text_owned(&self, text: &str) -> io::Result<isize> {
        autoreleasepool(|_| {
            let count = self.pasteboard.clearContents();
            let value = NSString::from_str(text);
            if self
                .pasteboard
                .setString_forType(&value, unsafe { NSPasteboardTypeString })
            {
                Ok(count)
            } else {
                Err(io::Error::other("Darwin clipboard text write failed"))
            }
        })
    }

    /// Compose all representations and privacy markers before taking the
    /// pasteboard, so readers cannot observe an unmarked intermediate value.
    pub fn write_payload(&mut self, payload: &ClipboardPayload) -> io::Result<isize> {
        autoreleasepool(|_| {
            let (payload, auth) = match payload {
                ClipboardPayload::Private {
                    payload,
                    authorization,
                } => (&**payload, Some(authorization)),
                other => (other, None),
            };
            let make_item = || -> io::Result<Retained<NSPasteboardItem>> {
                let item = NSPasteboardItem::new();
                if auth.is_some() {
                    for tag in [
                        "org.nspasteboard.ConcealedType",
                        "org.nspasteboard.TransientType",
                    ] {
                        if !item.setData_forType(&NSData::with_bytes(&[]), &NSString::from_str(tag))
                        {
                            return Err(io::Error::other("Cannot set pasteboard privacy markers"));
                        }
                    }
                }
                Ok(item)
            };
            let failed = || io::Error::other("pasteboard write failed");
            let mut items = Vec::new();
            match payload {
                ClipboardPayload::Text(text) | ClipboardPayload::Html { text, .. } => {
                    let item = make_item()?;
                    if !item.setString_forType(&NSString::from_str(text), unsafe {
                        NSPasteboardTypeString
                    }) {
                        return Err(failed());
                    }
                    if let ClipboardPayload::Html { html, .. } = payload {
                        if !item.setData_forType(&NSData::with_bytes(html.as_bytes()), unsafe {
                            NSPasteboardTypeHTML
                        }) {
                            return Err(failed());
                        }
                    }
                    items.push(item);
                }
                ClipboardPayload::Image { bytes, mime } => {
                    let kind = match mime.as_str() {
                        "image/png" => "public.png",
                        "image/jpeg" => "public.jpeg",
                        "image/tiff" => "public.tiff",
                        "image/gif" => "com.compuserve.gif",
                        "image/webp" => "org.webmproject.webp",
                        "image/bmp" => "com.microsoft.bmp",
                        _ => return Err(io::ErrorKind::Unsupported.into()),
                    };
                    let item = make_item()?;
                    if !item.setData_forType(&NSData::with_bytes(bytes), &NSString::from_str(kind))
                    {
                        return Err(failed());
                    }
                    items.push(item);
                }
                ClipboardPayload::Files(files) if !files.is_empty() => {
                    for path in files {
                        let url = url::Url::from_file_path(path)
                            .map_err(|_| io::ErrorKind::InvalidInput)?;
                        let item = make_item()?;
                        if !item.setString_forType(&NSString::from_str(url.as_str()), unsafe {
                            NSPasteboardTypeFileURL
                        }) {
                            return Err(failed());
                        }
                        items.push(item);
                    }
                }
                _ => return Err(io::ErrorKind::Unsupported.into()),
            }
            let objects: Vec<&ProtocolObject<dyn NSPasteboardWriting>> = items
                .iter()
                .map(|item| ProtocolObject::from_ref(&**item))
                .collect();
            if auth.is_some_and(|authorization| !authorization.is_current()) {
                return Err(io::ErrorKind::PermissionDenied.into());
            }
            let count = self.pasteboard.clearContents();
            if !self.pasteboard.writeObjects(&NSArray::from_slice(&objects)) {
                return Err(failed());
            }
            if auth.is_some_and(|authorization| !authorization.is_current()) {
                self.clear_if_owned(count);
                return Err(io::ErrorKind::PermissionDenied.into());
            }
            Ok(count)
        })
    }

    /// Never clear a selection another application has already replaced.
    pub fn clear_if_owned(&mut self, count: isize) {
        autoreleasepool(|_| {
            if self.pasteboard.changeCount() == count {
                self.pasteboard.clearContents();
            }
        })
    }

    pub fn read_text(&mut self) -> io::Result<String> {
        autoreleasepool(|_| {
            self.pasteboard
                .stringForType(unsafe { NSPasteboardTypeString })
                .map(|value| value.to_string())
                .ok_or_else(|| {
                    io::Error::new(io::ErrorKind::NotFound, "Darwin clipboard text unavailable")
                })
        })
    }

    pub fn capture_reader(&self, change_count: isize) -> DarwinTextReader<'_> {
        DarwinTextReader {
            clipboard: self,
            change_count,
            readable: false,
            files: false,
            image: None,
            html: false,
        }
    }
}

pub struct DarwinTextReader<'a> {
    clipboard: &'a MainThreadClipboard,
    change_count: isize,
    readable: bool,
    files: bool,
    image: Option<(&'static str, &'static str)>,
    html: bool,
}

impl CaptureReader for DarwinTextReader<'_> {
    fn preflight_privacy(&mut self) -> Result<PrivacyPreflight, CaptureFailure> {
        autoreleasepool(|_| {
            if self.clipboard.pasteboard.changeCount() != self.change_count {
                return Err(selection_changed());
            }
            let Some(types) = self.clipboard.pasteboard.types() else {
                self.readable = false;
                return Ok(PrivacyPreflight::default());
            };
            let mut hints = Vec::new();
            let mut has_text = false;
            self.files = false;
            self.image = None;
            self.html = false;
            let text_type = unsafe { NSPasteboardTypeString }.to_string();
            for format in types.iter() {
                let format = format.to_string();
                match format.as_str() {
                    "org.nspasteboard.ConcealedType" | "com.agilebits.onepassword" => {
                        hints.push(PrivacyHint::Sensitive)
                    }
                    "org.nspasteboard.TransientType"
                    | "org.nspasteboard.AutoGeneratedType"
                    | "de.petermaurer.TransientPasteboardType"
                    | "com.typeit4me.clipping"
                    | "Pasteboard generator type" => hints.push(PrivacyHint::ExcludeFromHistory),
                    "public.file-url" => self.files = true,
                    "public.png" => self.image = Some(("public.png", "image/png")),
                    "public.jpeg" if !matches!(self.image, Some(("public.png", _))) => {
                        self.image = Some(("public.jpeg", "image/jpeg"))
                    }
                    "public.tiff" if self.image.is_none() => {
                        self.image = Some(("public.tiff", "image/tiff"))
                    }
                    "com.compuserve.gif" if self.image.is_none() => {
                        self.image = Some(("com.compuserve.gif", "image/gif"))
                    }
                    "org.webmproject.webp" if self.image.is_none() => {
                        self.image = Some(("org.webmproject.webp", "image/webp"))
                    }
                    "com.microsoft.bmp" if self.image.is_none() => {
                        self.image = Some(("com.microsoft.bmp", "image/bmp"))
                    }
                    "public.html" => self.html = true,
                    _ => has_text |= format == text_type,
                }
            }
            self.readable = (has_text || self.files || self.image.is_some()) && hints.is_empty();
            Ok(PrivacyPreflight {
                hints,
                availability: PrivacyHintAvailability::Checked,
                selection_id: Some(self.change_count as u64),
            })
        })
    }

    fn selection_id(&self) -> Option<u64> {
        Some(self.clipboard.change_count() as u64)
    }

    fn read(&mut self, request: CaptureReadRequest) -> Result<Option<CaptureData>, CaptureFailure> {
        if !self.readable {
            return Ok(None);
        }
        autoreleasepool(|_| {
            if self.clipboard.pasteboard.changeCount() != self.change_count {
                return Err(selection_changed());
            }
            if self.files {
                if !request.files {
                    return Ok(None);
                }
                let Some(items) = self.clipboard.pasteboard.pasteboardItems() else {
                    return Ok(None);
                };
                if items.len() > 1024 {
                    return Ok(None);
                }
                let mut paths = Vec::new();
                for item in items.iter() {
                    let Some(raw) = item.stringForType(unsafe { NSPasteboardTypeFileURL }) else {
                        return Ok(None);
                    };
                    let Some(url) = NSURL::URLWithString(&raw).filter(|url| url.isFileURL()) else {
                        return Ok(None);
                    };
                    let Some(path) = url.path() else {
                        return Ok(None);
                    };
                    paths.push(path.to_string());
                }
                if self.selection_id() != Some(self.change_count as u64) {
                    return Err(selection_changed());
                }
                return Ok((!paths.is_empty()).then_some(CaptureData::Files(paths)));
            }
            if let Some((uti, mime)) = self.image {
                if let Some(data) = self
                    .clipboard
                    .pasteboard
                    .dataForType(&NSString::from_str(uti))
                {
                    if self.selection_id() != Some(self.change_count as u64) {
                        return Err(selection_changed());
                    }
                    if data.length() > 32 * 1024 * 1024 {
                        return Ok(None);
                    }
                    return Ok(Some(CaptureData::EncodedImage {
                        bytes: data.to_vec(),
                        mime: mime.into(),
                    }));
                }
            }
            let Some(text) = self
                .clipboard
                .pasteboard
                .stringForType(unsafe { NSPasteboardTypeString })
            else {
                return Ok(None);
            };
            if self.clipboard.pasteboard.changeCount() != self.change_count {
                return Err(selection_changed());
            }
            if text.length() > 10 * 1024 * 1024 {
                return Err(CaptureFailure {
                    stage: CaptureStage::Read,
                    code: "ClipboardTextTooLarge".into(),
                });
            }
            if self.html && request.rich_text {
                if let Some(data) = self
                    .clipboard
                    .pasteboard
                    .dataForType(unsafe { NSPasteboardTypeHTML })
                {
                    if self.selection_id() != Some(self.change_count as u64) {
                        return Err(selection_changed());
                    }
                    if data.length() <= 10 * 1024 * 1024 {
                        if let Ok(html) = String::from_utf8(data.to_vec()) {
                            return Ok(Some(CaptureData::RichText {
                                text: text.to_string(),
                                html,
                            }));
                        }
                    }
                }
            }
            Ok(Some(CaptureData::Text(text.to_string())))
        })
    }
}

fn selection_changed() -> CaptureFailure {
    CaptureFailure {
        stage: CaptureStage::Read,
        code: "ClipboardSelectionChanged".into(),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn worker_cannot_open_the_darwin_clipboard() {
        let error = std::thread::spawn(|| MainThreadClipboard::open().err().unwrap().kind())
            .join()
            .unwrap();
        assert_eq!(error, io::ErrorKind::Unsupported);
    }
}

/// macOS frequently supplies only TIFF. Decode the selection away from the
/// AppKit thread and keep Core's PNG storage and thumbnail contract.
pub fn normalize_image(data: &mut CaptureData) -> Result<(), io::Error> {
    let CaptureData::EncodedImage { bytes, mime } = data else {
        return Ok(());
    };
    if mime != "image/tiff" {
        return Ok(());
    }
    let mut reader = image::ImageReader::with_format(
        io::Cursor::new(bytes.as_slice()),
        image::ImageFormat::Tiff,
    );
    let mut limits = image::Limits::default();
    limits.max_image_width = Some(16384);
    limits.max_image_height = Some(16384);
    limits.max_alloc = Some(256 * 1024 * 1024);
    reader.limits(limits);
    let decoded = reader.decode().map_err(io::Error::other)?.into_rgba8();
    *data = CaptureData::RgbaImage {
        width: decoded.width(),
        height: decoded.height(),
        bytes: decoded.into_raw(),
    };
    Ok(())
}
