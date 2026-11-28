use super::FontInfo;
use std::{ffi::c_void, path::Path, ptr};
use windows::{
    Win32::{
        Globalization::GetUserDefaultLocaleName,
        Graphics::DirectWrite::{
            DWRITE_FACTORY_TYPE_SHARED, DWriteCreateFactory, IDWriteFactory, IDWriteFont1,
            IDWriteFontFile, IDWriteLocalFontFileLoader, IDWriteLocalizedStrings,
        },
    },
    core::{BOOL, Interface, PCWSTR, w},
};

pub(super) fn installed_fonts() -> windows::core::Result<Vec<FontInfo>> {
    let mut locale = [0u16; 85];
    // The buffer is writable and large enough for a Windows locale name.
    let locale =
        unsafe { (GetUserDefaultLocaleName(&mut locale) > 0).then_some(PCWSTR(locale.as_ptr())) };
    // These DirectWrite objects stay on the requesting worker. The picker
    // needs system metadata and one local path per family.
    unsafe {
        let factory: IDWriteFactory = DWriteCreateFactory(DWRITE_FACTORY_TYPE_SHARED)?;
        let mut collection = None;
        factory.GetSystemFontCollection(&mut collection, false)?;
        let Some(collection) = collection else {
            return Ok(Vec::new());
        };
        let mut fonts = Vec::with_capacity(collection.GetFontFamilyCount() as usize);
        for index in 0..collection.GetFontFamilyCount() {
            let Ok(family) = collection.GetFontFamily(index) else {
                continue;
            };
            let Ok(names) = family.GetFamilyNames() else {
                continue;
            };
            let Some(name) = family_name(&names, locale) else {
                continue;
            };
            for index in 0..family.GetFontCount() {
                let Ok(font) = family.GetFont(index) else {
                    continue;
                };
                let Ok(face) = font.CreateFontFace() else {
                    continue;
                };
                let mut count = 0;
                if face.GetFiles(&mut count, None).is_err() || count == 0 {
                    continue;
                }
                let mut files = vec![None; count as usize];
                if face.GetFiles(&mut count, Some(files.as_mut_ptr())).is_err() {
                    continue;
                }
                let Some(path) = files.iter().flatten().find_map(|file| local_path(file)) else {
                    continue;
                };
                let is_mono = font
                    .cast::<IDWriteFont1>()
                    .is_ok_and(|font| font.IsMonospacedFont().as_bool());
                fonts.push(FontInfo {
                    family: name,
                    is_mono,
                    path,
                });
                break;
            }
        }
        Ok(fonts)
    }
}

unsafe fn family_name(names: &IDWriteLocalizedStrings, locale: Option<PCWSTR>) -> Option<String> {
    // DirectWrite supplies the string lengths and includes a trailing NUL.
    unsafe {
        let mut index = 0;
        for locale in locale.into_iter().chain([w!("en-us")]) {
            let mut found = BOOL(0);
            if names.FindLocaleName(locale, &mut index, &mut found).is_ok() && found.as_bool() {
                break;
            }
            index = 0;
        }
        let length = names.GetStringLength(index).ok()? as usize;
        if length == 0 {
            return None;
        }
        let mut name = vec![0u16; length + 1];
        names.GetString(index, &mut name).ok()?;
        String::from_utf16(&name[..length]).ok()
    }
}

unsafe fn local_path(file: &IDWriteFontFile) -> Option<String> {
    // The key borrows from the caller's live font file and is only used
    // with the loader that supplied it.
    unsafe {
        let mut key: *mut c_void = ptr::null_mut();
        let mut size = 0;
        file.GetReferenceKey(&mut key, &mut size).ok()?;
        let loader: IDWriteLocalFontFileLoader = file.GetLoader().ok()?.cast().ok()?;
        let length = loader.GetFilePathLengthFromKey(key, size).ok()? as usize;
        let mut path = vec![0u16; length + 1];
        loader.GetFilePathFromKey(key, size, &mut path).ok()?;
        let path = String::from_utf16_lossy(&path[..length]);
        Path::new(&path).is_file().then_some(path)
    }
}
