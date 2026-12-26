//! Round-trip synthetic items only on disposable GitHub-hosted macOS runners.
#[cfg(not(target_os = "macos"))]
fn main() {}

#[cfg(target_os = "macos")]
fn main() {
    use dzc_core::{
        capture::{CaptureData, CaptureReadRequest, CaptureReader},
        ports::ClipboardPayload,
    };
    use dzc_platform::darwin_clipboard::MainThreadClipboard;
    assert_eq!(std::env::var("GITHUB_ACTIONS").as_deref(), Ok("true"));
    assert_eq!(
        std::env::var("RUNNER_ENVIRONMENT").as_deref(),
        Ok("github-hosted")
    );
    let mut board = MainThreadClipboard::open().unwrap();
    let mut round_trip = |item: ClipboardPayload| {
        let selection = board.write_payload(&item).unwrap();
        assert_eq!(
            selection,
            board.change_count(),
            "wrong pasteboard ownership"
        );
        let mut reader = board.capture_reader(selection);
        assert!(reader.preflight_privacy().unwrap().hints.is_empty());
        reader
            .read(CaptureReadRequest {
                files: true,
                rich_text: true,
            })
            .unwrap()
            .unwrap()
    };
    let label = "剪贴板 🧪";
    assert!(
        matches!(round_trip(ClipboardPayload::Text(label.into())),CaptureData::Text(t) if t == label)
    );
    let markup = format!("<b>{label}</b>");
    assert!(
        matches!(round_trip(ClipboardPayload::Html {html:markup.clone(),text:label.into()}),CaptureData::RichText{html,text} if html==markup && text==label)
    );
    let png = include_bytes!("../../../packaging/icons/tray-icon.png");
    assert!(
        matches!(round_trip(ClipboardPayload::Image{bytes: png.to_vec(),mime:"image/png".into()}),CaptureData::EncodedImage {bytes,mime} if bytes==png.as_slice() && mime=="image/png")
    );
    for (format, mime) in [
        (image::ImageFormat::Tiff, "image/tiff"),
        (image::ImageFormat::Jpeg, "image/jpeg"),
    ] {
        let sample = image::DynamicImage::new_rgb8(6, 4);
        let mut encoded = std::io::Cursor::new(Vec::new());
        sample.write_to(&mut encoded, format).unwrap();
        let mut data = round_trip(ClipboardPayload::Image {
            bytes: encoded.into_inner(),
            mime: mime.into(),
        });
        dzc_platform::darwin_clipboard::normalize_image(&mut data).unwrap();
        if mime == "image/tiff" {
            assert!(matches!(
                data,
                CaptureData::RgbaImage {
                    width: 6,
                    height: 4,
                    ..
                }
            ));
        } else {
            assert!(matches!(data,CaptureData::EncodedImage{mime,..} if mime=="image/jpeg"));
        }
    }
    let paths: Vec<String> = ["README.md", "Cargo.toml"]
        .iter()
        .map(|name| {
            std::fs::canonicalize(name)
                .unwrap()
                .to_str()
                .unwrap()
                .to_owned()
        })
        .collect();
    assert!(
        matches!(round_trip(ClipboardPayload::Files(paths.clone())),CaptureData::Files(list) if paths==list)
    );
    println!("verified macOS pasteboard text, HTML, PNG, TIFF, JPEG and file URLs");
}
