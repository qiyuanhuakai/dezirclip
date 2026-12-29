//! Bounded pure computation for the offline MyGo preview process.
//! No profile, target, session, filesystem handles or callback into Go.
use dzc_core::domain::theme::{archive::MAX_ARCHIVE, ThemePackage};
use dzc_protocol::build_info::NATIVE_TOOLS_ID;
use std::{panic::catch_unwind, ptr, slice};

/// # Safety
/// A non-null expected pointer must address len readable bytes until return.
#[no_mangle]
pub unsafe extern "C" fn dzc_native_v1_matches(expected: *const u8, len: usize) -> u32 {
    if expected.is_null() || len != NATIVE_TOOLS_ID.len() {
        return 0;
    }
    (unsafe { slice::from_raw_parts(expected, len) } == NATIVE_TOOLS_ID.as_bytes()) as u32
}

/// Returns 0 for the serialized public theme DTO or 1 for a UTF-8 compiler
/// diagnostic. Both transfer one allocation to the caller. Other statuses
/// return no allocation (2 = invalid arguments or limits, 3 = internal panic).
///
/// # Safety
/// The source is borrowed only until return. It must have len readable bytes.
/// out and size must be valid, aligned, distinct writable locations disjoint
/// from the source. Pass the returned pair to dzc_native_v1_free exactly once.
#[no_mangle]
pub unsafe extern "C" fn dzc_native_v1_theme(
    data: *const u8,
    len: usize,
    out: *mut *mut u8,
    size: *mut usize,
) -> i32 {
    if out.is_null() || size.is_null() {
        return 2;
    }
    unsafe {
        out.write(ptr::null_mut());
        size.write(0);
    }
    if data.is_null() || len == 0 || len > MAX_ARCHIVE {
        return 2;
    }
    let result = catch_unwind(|| {
        let source = unsafe { slice::from_raw_parts(data, len) };
        let (status, bytes) = match ThemePackage::parse(source)
            .and_then(|theme| serde_json::to_vec(&theme).map_err(|e| e.to_string()))
        {
            Ok(dto) => (0, dto),
            Err(reason) => (1, reason.into_bytes()),
        };
        (status, bytes.into_boxed_slice())
    });
    let Ok((status, bytes)) = result else {
        return 3;
    };
    if bytes.is_empty() || bytes.len() > MAX_ARCHIVE {
        return 2;
    }
    unsafe {
        size.write(bytes.len());
        out.write(Box::into_raw(bytes).cast::<u8>());
    }
    status
}

/// # Safety
/// data and size must be the unmodified pair from dzc_native_v1_theme.
/// No borrower may access the allocation after this call.
#[no_mangle]
pub unsafe extern "C" fn dzc_native_v1_free(data: *mut u8, size: usize) {
    if !data.is_null() {
        unsafe { drop(Box::from_raw(ptr::slice_from_raw_parts_mut(data, size))) };
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn identity_and_limit_checks_precede_any_read() {
        unsafe {
            let id = NATIVE_TOOLS_ID.as_bytes();
            assert_eq!(dzc_native_v1_matches(id.as_ptr(), id.len()), 1);
            assert_eq!(dzc_native_v1_matches(id.as_ptr(), 1), 0);
            assert_eq!(dzc_native_v1_matches(ptr::null(), id.len()), 0);
            let mut p = ptr::null_mut();
            let mut len = 1;
            for size in [0, MAX_ARCHIVE + 1] {
                assert_eq!(dzc_native_v1_theme(ptr::null(), size, &mut p, &mut len), 2);
                assert!(p.is_null() && len == 0);
            }
        }
    }

    #[test]
    fn bytes_outlive_input_and_diagnostics_follow_the_same_ownership_rule() {
        let fixture = include_bytes!("../../../skills/dezirclip-theme/assets/forest.theme.json");
        for _ in 0..12 {
            for (data, status) in [(fixture.as_slice(), 0), (b"{}".as_slice(), 1)] {
                let mut p = ptr::null_mut();
                let mut len = 0;
                let mut owned = data.to_vec();
                unsafe {
                    assert_eq!(
                        dzc_native_v1_theme(owned.as_ptr(), owned.len(), &mut p, &mut len),
                        status
                    );
                    owned.fill(0);
                    assert!(!p.is_null() && len > 0);
                    let bytes = slice::from_raw_parts(p, len);
                    if status == 0 {
                        let theme = ThemePackage::parse(fixture).unwrap();
                        assert_eq!(bytes, serde_json::to_vec(&theme).unwrap());
                    } else {
                        assert_eq!(bytes, ThemePackage::parse(data).unwrap_err().as_bytes());
                    }
                    dzc_native_v1_free(p, len);
                }
            }
        }
    }
}
