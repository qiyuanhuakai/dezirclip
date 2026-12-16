use super::QrError;
use qrcode2::{bits::Bits, optimize::Segment, types::Mode, EcLevel, QrCode, Version};

// Version 40-L holds at most this many digits. Never run the segment
// optimizer on an entire clipboard entry that cannot fit in one symbol.
pub(super) const MAX_SYMBOL_BYTES: usize = 7089;

pub(super) fn encode(text: &str) -> Result<QrCode, QrError> {
    if text.len() > MAX_SYMBOL_BYTES {
        return Err(QrError::ContentTooLong);
    }
    // Count fields change size at versions 10 and 27. Compute the cheapest
    // mix of modes once per group, then choose the smallest fitting symbol.
    for versions in [1..=9, 10..=26, 27..=40] {
        let (len, segments) = plan(text.as_bytes(), Version::Normal(*versions.start()));
        for number in versions {
            let mut bits = Bits::new(Version::Normal(number));
            let capacity = bits.max_len(EcLevel::L)?;
            if len > capacity {
                continue;
            }
            // The automatic byte parser can mistake UTF-8 pairs for Shift JIS.
            // Explicit UTF-8 ECI costs 12 bits. At the absolute capacity limit
            // retain the UTF-8 bytes even if there is no room for the marker.
            if !text.is_ascii() {
                if len + 12 <= capacity {
                    bits.push_eci_designator(26)?;
                } else if number < 40 {
                    continue;
                }
            }
            bits.push_segments(text.as_bytes(), segments.into_iter())?;
            // Extra redundancy is free when it doesn't add rows or columns.
            let mut ec = EcLevel::L;
            for stronger in [EcLevel::M, EcLevel::Q, EcLevel::H] {
                if bits.len() > bits.max_len(stronger)? {
                    break;
                }
                ec = stronger;
            }
            bits.push_terminator(ec)?;
            return Ok(QrCode::with_bits(bits, ec)?);
        }
    }
    Err(QrError::ContentTooLong)
}

// A numeric group packs 3 digits in 10 bits, alphanumeric packs pairs in
// 11 bits, and byte mode has a fixed cost per byte. Two starts with the
// same remainder have identical future increments. Retaining just the best
// start per remainder gives an exact shortest path in linear time.
fn plan(data: &[u8], version: Version) -> (usize, Vec<Segment>) {
    let mut best = Vec::with_capacity(data.len() + 1);
    best.push((
        0,
        Segment {
            mode: Mode::Byte,
            begin: 0,
            end: 0,
        },
    ));
    let mut digits = [None; 3];
    let mut letters = [None; 2];
    let mut bytes = [None; 1];
    for (i, &byte) in data.iter().enumerate() {
        let numeric = byte.is_ascii_digit();
        let alpha = numeric || byte.is_ascii_uppercase() || b" $%*+-./:".contains(&byte);
        let mut next = (usize::MAX, best[0].1);
        for (mode, allowed, starts) in [
            (Mode::Numeric, numeric, &mut digits[..]),
            (Mode::Alphanumeric, alpha, &mut letters[..]),
            (Mode::Byte, true, &mut bytes[..]),
        ] {
            if !allowed {
                starts.fill(None);
                continue;
            }
            let cost = |begin: usize| {
                let segment = Segment {
                    mode,
                    begin,
                    end: i + 1,
                };
                (best[begin].0 + segment.encoded_len(version), segment)
            };
            let slot = i % starts.len();
            if starts[slot].is_none_or(|old| cost(i).0 < cost(old).0) {
                starts[slot] = Some(i);
            }
            for &begin in starts.iter().flatten() {
                let candidate = cost(begin);
                if candidate.0 < next.0 {
                    next = candidate;
                }
            }
        }
        best.push(next);
    }
    let mut segments = Vec::new();
    let mut end = data.len();
    while end > 0 {
        let segment = best[end].1;
        segments.push(segment);
        end = segment.begin;
    }
    segments.reverse();
    (best[data.len()].0, segments)
}
