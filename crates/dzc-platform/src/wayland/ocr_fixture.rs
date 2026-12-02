use base64::Engine;
use dzc_core::api::HistoryService;
use std::{
    env,
    io::Cursor,
    path::Path,
    time::{SystemTime, UNIX_EPOCH},
};

#[test]
#[ignore = "requires the private Wayland desktop acceptance session"]
fn seed_private_ocr_result() {
    let root = crate::native_test::private_runtime("DEZIRCLIP_RUN_WAYLAND_SMOKE_TESTS");
    assert_eq!(root, Path::new("/fixture/runtime"));
    assert!(env::var_os("DISPLAY").is_none());
    let database = env::var("DEZIRCLIP_DB_PATH").unwrap();
    assert!([
        "/fixture/profile-dezirclip/data/io.github.qiyuanhuakai.dezirclip/clipboard.db",
        "/fixture/profile-dzc-desktop/data/io.github.qiyuanhuakai.dezirclip/clipboard.db",
    ]
    .contains(&database.as_str()));
    let history = HistoryService::open(Path::new(&database)).unwrap();
    let mut png = Cursor::new(Vec::new());
    image::DynamicImage::new_rgba8(8, 8)
        .write_to(&mut png, image::ImageFormat::Png)
        .unwrap();
    let content = format!(
        "data:image/png;base64,{}",
        base64::engine::general_purpose::STANDARD.encode(png.get_ref())
    );
    let now = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .unwrap()
        .as_millis() as i64;
    let entry = serde_json::from_value(serde_json::json!({
        "id": 0, "content_type": "image", "content": content, "preview": "Private OCR fixture image",
        "source_app": "OCR fixture", "timestamp": now, "is_pinned": false, "tags": []
    })).unwrap();
    let id = history.save(&entry, None).unwrap();
    let ticket = history.privacy().capture_ticket(now).unwrap();
    assert_eq!(
        history
            .update_ocr_authorized(
                id,
                "Synthetic OCR clipboard proof 0842",
                "done",
                &ticket,
                now
            )
            .unwrap(),
        1
    );
}
