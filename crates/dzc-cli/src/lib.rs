// These terminal and local Service adapters are not part of the Darwin
// bundle. Its offline binary shares the file-based commands directly.
#![cfg(any(target_os = "linux", target_os = "windows"))]

pub mod cli;
pub mod osc52;
mod terminal_ui;
