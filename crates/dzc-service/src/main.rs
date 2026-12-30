fn main() {
    // NSIS waits for this one-shot operation. Do not start the Host, open
    // the profile or forward the request to an existing service.
    #[cfg(target_os = "windows")]
    if let Some(code) = dzc_platform::system_settings::run_maintenance_command() {
        std::process::exit(code);
    }

    if let Err(error) = dzc_service::main_entry() {
        eprintln!("{error}");
        std::process::exit(1);
    }
}
