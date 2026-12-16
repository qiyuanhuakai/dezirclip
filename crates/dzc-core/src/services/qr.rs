use image::{ExtendedColorType, ImageEncoder, Luma};

mod encoding;

/// An upper bound for numeric, alphanumeric and UTF-8 byte segments in a
/// single version 40-L symbol. The exact limit depends on the encoded bits.
pub const MAX_SYMBOL_BYTES: usize = 7_089;

const MIN_SIZE_PX: u32 = 64;
const MAX_SIZE_PX: u32 = 1024;

#[derive(Debug)]
pub enum QrError {
    ContentTooLong,
    Encode(qrcode2::Error),
    Render(image::ImageError),
}

impl std::fmt::Display for QrError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            QrError::ContentTooLong => write!(f, "QR content exceeds maximum capacity"),
            QrError::Encode(e) => write!(f, "QR encode error: {e}"),
            QrError::Render(e) => write!(f, "QR render error: {e}"),
        }
    }
}

impl std::error::Error for QrError {}

impl From<qrcode2::Error> for QrError {
    fn from(e: qrcode2::Error) -> Self {
        match e {
            qrcode2::Error::DataTooLong => QrError::ContentTooLong,
            other => QrError::Encode(other),
        }
    }
}

impl From<image::ImageError> for QrError {
    fn from(e: image::ImageError) -> Self {
        QrError::Render(e)
    }
}

pub fn generate_qr_png(content: &str, size_px: u32) -> Result<Vec<u8>, QrError> {
    let code = encoding::encode(content)?;
    let size = size_px.clamp(MIN_SIZE_PX, MAX_SIZE_PX);
    png_bytes(code.render::<Luma<u8>>().min_dimensions(size, size).build())
}

/// A desktop preview draws whole modules with nearest-neighbour scaling.
/// Send the original grid including the quiet zone, avoiding two resizes.
pub fn generate_qr_preview_png(content: &str) -> Result<Vec<u8>, QrError> {
    let code = encoding::encode(content)?;
    png_bytes(code.render::<Luma<u8>>().module_dimensions(1, 1).build())
}

fn png_bytes(image: image::GrayImage) -> Result<Vec<u8>, QrError> {
    let mut bytes = Vec::new();
    let encoder = image::codecs::png::PngEncoder::new(&mut bytes);
    encoder.write_image(
        image.as_raw(),
        image.width(),
        image.height(),
        ExtendedColorType::L8,
    )?;
    Ok(bytes)
}

pub fn generate_qr_svg(content: &str) -> Result<String, QrError> {
    let code = encoding::encode(content)?;
    Ok(code.render::<qrcode2::render::svg::Color>().build())
}

#[cfg(test)]
mod tests {
    use super::*;

    const PNG_MAGIC: [u8; 8] = [0x89, b'P', b'N', b'G', 0x0D, 0x0A, 0x1A, 0x0A];

    // Check what an independent scanner actually reads, not just the PNG header.
    fn scan(text: &str) -> quircs::Data {
        let png = generate_qr_png(text, 740).unwrap();
        let gray = image::load_from_memory(&png).unwrap().into_luma8();
        decode(text, &gray)
    }

    fn decode(text: &str, gray: &image::GrayImage) -> quircs::Data {
        let mut reader = quircs::Quirc::default();
        let result = reader
            .identify(gray.width() as usize, gray.height() as usize, gray.as_raw())
            .filter_map(Result::ok)
            .find_map(|code| code.decode().ok())
            .expect("scan generated QR");
        assert_eq!(result.payload, text.as_bytes());
        result
    }

    #[test]
    fn standard_modes_preserve_text_and_case() {
        assert_eq!(
            scan("0001234567890").data_type,
            Some(quircs::DataType::Numeric)
        );
        assert_eq!(
            scan("AB CD$%*+-./:01234").data_type,
            Some(quircs::DataType::Alpha)
        );
        assert_eq!(scan("aBcDef").data_type, Some(quircs::DataType::Byte));
        let unicode = scan("  你好\nＡＢＣ  😀\tHTTPS://EXAMPLE.ORG/a?X=456  ");
        assert_eq!(unicode.eci, Some(quircs::Eci::Utf8));
        let mixed = format!(
            "https://example.test/{}?id={}",
            "AB:".repeat(700),
            "012345".repeat(450)
        );
        assert!(mixed.len() > 2953);
        scan(&mixed);
    }

    #[test]
    fn desktop_previews_are_crisp_complete_scannable_grids() {
        for text in [
            "OK".to_string(),
            "你好，Mac 👋".to_string(),
            "ABC123".repeat(716),
        ] {
            let png = generate_qr_preview_png(&text).unwrap();
            let grid = image::load_from_memory(&png).unwrap().into_luma8();
            let side = grid.width();
            assert_eq!(grid.height(), side);
            assert!((29..=185).contains(&side));
            assert!(grid.as_raw().iter().all(|value| matches!(value, 0 | 255)));
            assert!(grid.enumerate_pixels().all(|(x, y, p)| {
                (4..side - 4).contains(&x) && (4..side - 4).contains(&y) || p[0] == 255
            }));
            let scaled = image::imageops::resize(
                &grid,
                side * 4,
                side * 4,
                image::imageops::FilterType::Nearest,
            );
            let scanned = decode(&text, &scaled);
            assert_eq!(side, 25 + 4 * scanned.version as u32);
        }
    }

    #[test]
    fn version_40_limits_are_per_mode_and_identical_for_png_and_svg() {
        for (character, limit) in [("1", 7089), ("A", 4296), ("x", 2953)] {
            let text = character.repeat(limit);
            let qr = scan(&text);
            assert_eq!(qr.version, 40);
            assert_eq!(qr.ecc_level, quircs::EccLevel::L);
            assert!(generate_qr_svg(&text).is_ok());
            let too_long = text + character;
            assert!(matches!(
                generate_qr_png(&too_long, 256),
                Err(QrError::ContentTooLong)
            ));
            assert!(matches!(
                generate_qr_svg(&too_long),
                Err(QrError::ContentTooLong)
            ));
        }
    }

    #[test]
    fn test_generate_qr_png_short() {
        let bytes = generate_qr_png("https://example.com/abc", 280).unwrap();
        assert!(
            bytes.len() > 100,
            "PNG should be > 100 bytes, got {}",
            bytes.len()
        );
        assert_eq!(
            &bytes[..8],
            &PNG_MAGIC,
            "Output must start with PNG magic bytes"
        );
    }

    #[test]
    fn test_generate_qr_png_cjk() {
        let bytes = generate_qr_png("你好世界，这是一个二维码测试", 280).unwrap();
        assert!(bytes.len() > 100, "CJK PNG should be > 100 bytes");
        assert_eq!(&bytes[..8], &PNG_MAGIC, "CJK output must be valid PNG");
    }

    #[test]
    fn test_generate_qr_png_emoji() {
        let bytes = generate_qr_png("Hello 🎉🚀✨🌟", 280).unwrap();
        assert!(bytes.len() > 100, "Emoji PNG should be > 100 bytes");
        assert_eq!(&bytes[..8], &PNG_MAGIC, "Emoji output must be valid PNG");
    }

    #[test]
    fn test_generate_qr_svg() {
        let content = "https://example.com/qrcode-test";
        let svg = generate_qr_svg(content).unwrap();
        assert!(svg.contains("<svg"), "SVG output should contain <svg tag");
        assert!(
            svg.contains("</svg>"),
            "SVG output should contain closing </svg> tag"
        );
        // The content substring is rendered into the path data, not as text,
        // so verify the SVG header is well-formed.
        assert!(
            svg.contains("viewBox"),
            "SVG output should have a viewBox attribute"
        );
    }

    #[test]
    fn test_content_too_long() {
        let huge = "A".repeat(10_000);
        let result = generate_qr_png(&huge, 280);
        assert!(
            matches!(result, Err(QrError::ContentTooLong)),
            "Huge content should yield ContentTooLong, got {:?}",
            result.map(|_| "ok")
        );
    }
}
