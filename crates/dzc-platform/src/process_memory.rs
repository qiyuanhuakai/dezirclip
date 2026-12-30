//! Memory replacement priority for processes which have no foreground UI.
pub fn background_service() -> Result<(), String> {
    #[cfg(target_os = "windows")]
    {
        use windows::Win32::System::Threading::{GetCurrentProcess, SetProcessInformation,
            ProcessMemoryPriority, MEMORY_PRIORITY_INFORMATION, MEMORY_PRIORITY_VERY_LOW};
        let priority = MEMORY_PRIORITY_INFORMATION { MemoryPriority: MEMORY_PRIORITY_VERY_LOW };
        // Only this process is affected; clipboard/OCR CPU scheduling is unchanged.
        unsafe {
            SetProcessInformation(GetCurrentProcess(), ProcessMemoryPriority,
                (&priority as *const MEMORY_PRIORITY_INFORMATION).cast(),
                std::mem::size_of_val(&priority) as u32)
        }.map_err(|error| error.to_string())?;
    }
    Ok(())
}

/// Return free allocator pages without discarding the code and data needed
/// by the next hotkey. A successful trim is deliberately not a requirement.
pub fn release_unused_pages() {
    #[cfg(target_os = "windows")]
    {
        use windows::Win32::System::{
            Memory::{GetProcessHeap, HeapOptimizeResources, HeapSetInformation},
            SystemServices::{HEAP_OPTIMIZE_RESOURCES_CURRENT_VERSION, HEAP_OPTIMIZE_RESOURCES_INFORMATION},
        };
        let info = HEAP_OPTIMIZE_RESOURCES_INFORMATION {
            Version: HEAP_OPTIMIZE_RESOURCES_CURRENT_VERSION,
            Flags: 0,
        };
        // Rust's system allocator uses the process heap. No third-party heaps
        // are enumerated or locked by this pass.
        unsafe {
            if let Ok(heap) = GetProcessHeap() {
                let _ = HeapSetInformation(
                    Some(heap),
                    HeapOptimizeResources,
                    Some(std::ptr::from_ref(&info).cast()),
                    std::mem::size_of_val(&info),
                );
            }
        }
    }
    #[cfg(all(target_os = "linux", target_env = "gnu"))]
    unsafe {
        libc::malloc_trim(0);
    }
}
