fn main() {
    if std::env::var("CARGO_CFG_TARGET_OS").as_deref() != Ok("macos") {
        return;
    }
    println!("cargo:rerun-if-changed=src/apps/workspace.m");
    println!("cargo:rerun-if-changed=src/sound_darwin.m");
    println!("cargo:rustc-link-lib=framework=AVFAudio");
    cc::Build::new()
        .file("src/apps/workspace.m")
        .file("src/sound_darwin.m")
        .flag("-fobjc-arc")
        .flag("-fobjc-exceptions")
        .compile("dzc_workspace");
    println!("cargo:rustc-link-lib=framework=AppKit");
    println!("cargo:rustc-link-lib=framework=UniformTypeIdentifiers");
    if std::env::var_os("CARGO_FEATURE_NATIVE_OCR").is_some() {
        println!("cargo:rerun-if-changed=src/ocr/vision.m");
        cc::Build::new()
            .file("src/ocr/vision.m")
            .flag("-fobjc-arc")
            .flag("-fobjc-exceptions")
            .compile("dzc_vision");
        println!("cargo:rustc-link-lib=framework=Vision");
        println!("cargo:rustc-link-lib=framework=Foundation");
    }
}
