//! Shared version and icon resources for the two Windows executables.
use std::{env, fs, path::PathBuf};

pub fn embed(binary: &str) {
    println!("cargo:rerun-if-changed=../windows_resource.rs");
    println!("cargo:rerun-if-changed=../../packaging/icons/icon.ico");
    if env::var("CARGO_CFG_TARGET_OS").as_deref() != Ok("windows") {
        return;
    }

    // Resource compiler paths are relative to the crate root. Keep them ASCII
    // even when the checkout is under a localized profile or contains spaces.
    let out = PathBuf::from(env::var_os("OUT_DIR").expect("Cargo OUT_DIR"));
    let rc = out.join("dezirclip.rc");
    let version = env!("CARGO_PKG_VERSION");
    let numeric = [
        env!("CARGO_PKG_VERSION_MAJOR"),
        env!("CARGO_PKG_VERSION_MINOR"),
        env!("CARGO_PKG_VERSION_PATCH"),
        "0",
    ]
    .join(",");
    let flags = if env!("CARGO_PKG_VERSION_PRE").is_empty() {
        0
    } else {
        2
    };
    let resource = format!(
        r#"
1 ICON "../../packaging/icons/icon.ico"
1 VERSIONINFO
 FILEVERSION {numeric}
 PRODUCTVERSION {numeric}
 FILEFLAGSMASK 0x3fL
 FILEFLAGS {flags}
 FILEOS 0x40004L
 FILETYPE 1
 FILESUBTYPE 0
BEGIN
 BLOCK "StringFileInfo"
 BEGIN
  BLOCK "040904b0"
  BEGIN
   VALUE "CompanyName", "qiyuanhuakai\0"
   VALUE "FileDescription", "DezirClip\0"
   VALUE "FileVersion", "{version}\0"
   VALUE "InternalName", "{binary}\0"
   VALUE "OriginalFilename", "{binary}.exe\0"
   VALUE "ProductName", "DezirClip\0"
   VALUE "ProductVersion", "{version}\0"
  END
 END
 BLOCK "VarFileInfo"
 BEGIN
  VALUE "Translation", 0x409, 1200
 END
END
"#
    );
    fs::write(&rc, resource).expect("write Windows resources");
    embed_resource::compile_for(rc, [binary], embed_resource::NONE)
        .manifest_required()
        .expect("compile Windows icon and version resources");
}
