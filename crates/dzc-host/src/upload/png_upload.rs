//! Optional PNG payload for desktop.capture.write. The outer requests remain
//! authenticated Protocol v1 JSON. Only the inner data URL is omitted on wire.
use base64::{engine::general_purpose::STANDARD, Engine};
use dzc_protocol::wire::WireErrorCode;
use serde_json::{json, Value};
use std::io::Cursor;

pub(super) const LIMIT: u32 = 16 << 20;

pub(super) fn finish(bytes: &[u8], expected: u32) -> Result<Value, WireErrorCode> {
    if expected == 0
        || expected > LIMIT
        || bytes.len() != expected as usize
        || !bytes.ends_with(b"\0\0\0\0IEND\xaeB\x60\x82")
    {
        return Err(WireErrorCode::InvalidRequest);
    }
    let mut decoder = png::Decoder::new(Cursor::new(bytes));
    decoder.set_limits(png::Limits { bytes: 16 << 20 });
    let info = decoder
        .read_header_info()
        .map_err(|_| WireErrorCode::InvalidRequest)?;
    if u64::from(info.width) * u64::from(info.height) > 64 << 20 {
        return Err(WireErrorCode::FrameTooLarge);
    }
    // Bound decoded working memory to rows. Do not change the user's pixels
    // or keep a second raster copy while the OS clipboard owns the image.
    let mut reader = decoder
        .read_info()
        .map_err(|_| WireErrorCode::InvalidRequest)?;
    if reader.info().animation_control.is_some() {
        return Err(WireErrorCode::InvalidRequest);
    }
    while reader
        .next_row()
        .map_err(|_| WireErrorCode::InvalidRequest)?
        .is_some()
    {}
    reader.finish().map_err(|_| WireErrorCode::InvalidRequest)?;

    let mut url = String::with_capacity(22 + bytes.len().div_ceil(3) * 4);
    url.push_str("data:image/png;base64,");
    STANDARD.encode_string(bytes, &mut url);
    let mut value = json!({"kind":"image"});
    value["text"] = Value::String(url);
    Ok(value)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn png_bytes_survive_without_reencoding_and_truncated_payloads_fail() {
        let input = include_bytes!(
            "../../../../frontends/dzc-surface/cmd/dzc-desktop/testdata/ocr-clipboard.png"
        );
        let n = input.len() as u32;
        let v = finish(input, n).unwrap();
        assert_eq!(
            v["text"],
            format!("data:image/png;base64,{}", STANDARD.encode(input))
        );
        for invalid in [0, n - 1, n + 1, LIMIT + 1] {
            assert_eq!(finish(input, invalid), Err(WireErrorCode::InvalidRequest));
        }
        let mut corrupt = input.to_vec();
        corrupt[0] = 0;
        assert!(finish(&corrupt, n).is_err());
        assert!(finish(&input[0..input.len() - 1], n - 1).is_err());
    }
}
