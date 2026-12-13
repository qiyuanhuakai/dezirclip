//! Kernel-owned plaintext exports exist only while the initiating Core authorization is current.
use dzc_core::ports::{ClipboardAuthorization, ClipboardFile};
use std::{fs::File, io::Write, path::PathBuf};
static ACTIVE: std::sync::OnceLock<std::sync::Mutex<Vec<ActiveLease>>> = std::sync::OnceLock::new();
struct ActiveLease {
    lease: std::sync::Arc<std::sync::Mutex<Option<Exports>>>,
    clipboard: bool,
}
const MAX_TOTAL: usize = 32 * 1024 * 1024;
pub(crate) struct Exports {
    #[cfg(target_os = "macos")]
    guard: Option<crate::darwin_export::Owner>,
    #[cfg(target_os = "windows")]
    guardian: Option<crate::export_guard::Guardian>,
    handles: Vec<File>,
    paths: Vec<String>,
    directory: Option<PathBuf>,
    #[cfg(target_os = "linux")]
    owner: Option<linux_owner::Owner>,
}
impl Exports {
    fn empty() -> Self {
        Self {
            #[cfg(target_os = "windows")]
            guardian: None,
            #[cfg(target_os = "macos")]
            guard: None,
            handles: Vec::new(),
            paths: Vec::new(),
            directory: None,
            #[cfg(target_os = "linux")]
            owner: None,
        }
    }

    #[cfg(test)]
    pub(crate) fn create(files: Vec<ClipboardFile>) -> Result<Self, String> {
        Self::create_with_access(files, false)
    }
    fn attachment(files: Vec<ClipboardFile>) -> Result<Self, String> {
        #[cfg(unix)]
        { Self::create_with_access(files, false) }
        #[cfg(target_os = "windows")]
        {
            use std::os::windows::io::{AsRawHandle, FromRawHandle};
            use windows::Win32::{Foundation::HANDLE, Storage::FileSystem::{ReOpenFile, FILE_SHARE_READ, FILE_SHARE_WRITE, FILE_SHARE_DELETE, FILE_FLAGS_AND_ATTRIBUTES}};
            // The guardian owns cleanup, so attachment readers need neither
            // write nor delete sharing. Reopen the same file identity read-only
            // after initialization; ordinary File.OpenRead must work.
            let mut exports = Self::create_with_access(files, true)?;
            for file in &mut exports.handles {
                let handle = unsafe { ReOpenFile(HANDLE(file.as_raw_handle()), 0x80000000,
                    FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE, FILE_FLAGS_AND_ATTRIBUTES(0)) }
                    .map_err(|_| "PrivateExportRejected")?;
                *file = unsafe { File::from_raw_handle(handle.0) };
            }
            Ok(exports)
        }
    }
    fn create_with_access(files: Vec<ClipboardFile>, writable: bool) -> Result<Self, String> {
        validate_files(&files)?;
        let mut exports = Self::empty();
        #[cfg(target_os = "macos")]
        {
            let (owner,path) = crate::darwin_export::Owner::start().map_err(|_| "PrivateExportRejected")?;
            exports.directory = Some(path);
            exports.guard = Some(owner);
        }
        #[cfg(target_os = "windows")]
        {
            let directory =
                std::env::temp_dir().join(format!("dzc-private-{}", uuid::Uuid::new_v4()));
            create_private_directory(&directory)?;
            exports.directory = Some(directory);
        }
        for (index, file) in files.iter().enumerate() {
            #[cfg(target_os = "linux")]
            let (handle, path) = {
                let _ = index;
                use std::os::fd::FromRawFd;
                let name = std::ffi::CString::new(file.name.as_str())
                    .map_err(|_| "PrivateExportRejected")?;
                let fd = unsafe {
                    libc::memfd_create(name.as_ptr(), libc::MFD_CLOEXEC | libc::MFD_ALLOW_SEALING)
                };
                if fd < 0 {
                    return Err("PrivateExportRejected".into());
                }
                let handle = unsafe { File::from_raw_fd(fd) };
                let path = String::new();
                (handle, path)
            };
            #[cfg(target_os = "macos")]
            let (handle, path) = {
                use std::os::unix::fs::{DirBuilderExt,OpenOptionsExt};
                let directory = exports.directory.as_ref().ok_or("PrivateExportRejected")?.join(index.to_string());
                std::fs::DirBuilder::new().mode(0o700).create(&directory).map_err(|_| "PrivateExportRejected")?;
                let path = directory.join(&file.name);
                let handle=std::fs::OpenOptions::new().read(true).write(true).create_new(true)
                    .mode(if writable {0o600}else{0o400}).custom_flags(libc::O_NOFOLLOW)
                    .open(&path).map_err(|_|"PrivateExportRejected")?;
                (handle,path.to_str().ok_or("PrivateExportRejected")?.to_owned())
            };
            #[cfg(target_os = "windows")]
            let (handle, path) = {
                use std::os::windows::fs::OpenOptionsExt;
                let directory = exports
                    .directory
                    .as_ref()
                    .ok_or("PrivateExportRejected")?
                    .join(index.to_string());
                create_private_directory(&directory)?;
                let path = directory.join(&file.name);
                let handle = std::fs::OpenOptions::new()
                    .write(true)
                    .read(true)
                    .create_new(true)
                    .access_mode(0x80000000 | 0x40000000 | if writable { 0 } else { 0x00010000 })
                    .share_mode(7)
                    .custom_flags(if writable { 0 } else { 0x04000000 })
                    .open(&path)
                    .map_err(|_| "PrivateExportRejected")?;
                (handle, path.to_string_lossy().into_owned())
            };
            exports.handles.push(handle);
            exports.paths.push(path);
        }
        #[cfg(target_os = "linux")]
        {
            use std::os::fd::AsRawFd;
            // The new owner has only empty files until its never-before-used PID is approved.
            let owner = linux_owner::Owner::start(&exports.handles)?;
            exports.paths = exports
                .handles
                .iter()
                .map(|file| format!("/proc/{}/fd/{}", owner.pid(), file.as_raw_fd()))
                .collect();
            exports.owner = Some(owner);
        }
        #[cfg(target_os = "windows")]
        if writable {
            exports.guardian = Some(crate::export_guard::Guardian::start(exports.directory.as_ref().ok_or("PrivateExportRejected")?, &exports.paths)?);
        }
        for (handle, file) in exports.handles.iter_mut().zip(&files) {
            handle
                .write_all(&file.bytes)
                .map_err(|_| "PrivateExportRejected")?;
            #[cfg(target_os = "linux")]
            if !writable {
                use std::os::fd::AsRawFd;
                if unsafe {
                    libc::fcntl(
                        handle.as_raw_fd(),
                        libc::F_ADD_SEALS,
                        libc::F_SEAL_WRITE
                            | libc::F_SEAL_GROW
                            | libc::F_SEAL_SHRINK
                            | libc::F_SEAL_SEAL,
                    )
                } < 0
                {
                    return Err("PrivateExportRejected".into());
                }
            }
        }
        Ok(exports)
    }

    #[cfg(target_os = "linux")]
    fn email_attachment(files: Vec<ClipboardFile>) -> Result<Self, String> {
        use std::fs::{DirBuilder, OpenOptions, Permissions};
        use std::os::unix::fs::{DirBuilderExt, OpenOptionsExt, PermissionsExt};

        validate_files(&files)?;
        let root = tempfile::Builder::new()
            .prefix("dezirclip-mail-")
            .permissions(Permissions::from_mode(0o700))
            .tempdir_in(email_export_root()?)
            .map_err(|_| "PrivateExportRejected")?
            .keep();
        let mut exports = Self::empty();
        exports.directory = Some(root.clone());
        // Preserve each attachment's name, even when two sources share a basename.
        for (index, file) in files.iter().enumerate() {
            let directory = root.join(index.to_string());
            DirBuilder::new()
                .mode(0o700)
                .create(&directory)
                .map_err(|_| "PrivateExportRejected")?;
            let path = directory.join(&file.name);
            exports.paths.push(path.into_os_string().into_string().map_err(|_| "PrivateExportRejected")?);
        }
        // Start cleanup before any plaintext can be written.
        exports.owner = Some(linux_owner::Owner::start_named(&root, &exports.paths)?);
        for (path, file) in exports.paths.iter().zip(files) {
            let mut handle = OpenOptions::new()
                .write(true)
                .create_new(true)
                .mode(0o600)
                .custom_flags(libc::O_NOFOLLOW)
                .open(path)
                .map_err(|_| "PrivateExportRejected")?;
            handle.write_all(&file.bytes).map_err(|_| "PrivateExportRejected")?;
            handle.set_permissions(Permissions::from_mode(0o400)).map_err(|_| "PrivateExportRejected")?;
        }
        Ok(exports)
    }

    pub(crate) fn stop(&mut self) -> Result<(), String> {
        #[cfg(target_os = "linux")]
        if let Some(owner) = &mut self.owner {
            owner.stop()?;
        }
        self.remove_named_files()
    }

    fn remove_named_files(&self) -> Result<(), String> {
        if self.directory.is_none() {
            return Ok(());
        }
        for path in &self.paths {
            if let Err(error) = std::fs::remove_file(path) {
                if error.kind() != std::io::ErrorKind::NotFound {
                    return Err("PrivateExportRevocationUnconfirmed".into());
                }
            }
        }
        Ok(())
    }
    fn modified(&self, index: usize) -> Result<std::time::SystemTime, String> {
        self.handles
            .get(index)
            .ok_or("PrivateExportRejected")?
            .metadata()
            .and_then(|metadata| metadata.modified())
            .map_err(|_| "PrivateExportRejected".into())
    }
    fn read(&self, index: usize) -> Result<Vec<u8>, String> {
        let file = self.handles.get(index).ok_or("PrivateExportRejected")?;
        let size = file.metadata().map_err(|_| "PrivateExportRejected")?.len();
        if size > 16 * 1024 * 1024 {
            return Err("PrivateExportRejected".into());
        }
        let mut bytes = vec![0; size as usize];
        let mut offset = 0usize;
        while offset < bytes.len() {
            #[cfg(unix)]
            let count = {
                use std::os::unix::fs::FileExt;
                file.read_at(&mut bytes[offset..], offset as u64)
            };
            #[cfg(target_os = "windows")]
            let count = {
                use std::os::windows::fs::FileExt;
                file.seek_read(&mut bytes[offset..], offset as u64)
            };
            let count = count.map_err(|_| "PrivateExportRejected")?;
            if count == 0 {
                return Err("PrivateExportRejected".into());
            }
            offset += count;
        }
        Ok(bytes)
    }
    pub(crate) fn paths(&self) -> Vec<String> {
        self.paths.clone()
    }
}

fn validate_files(files: &[ClipboardFile]) -> Result<(), String> {
    if files.is_empty() || files.len() > 64 {
        return Err("PrivateExportRejected".into());
    }
    let mut total = 0usize;
    for file in files {
        total = total.checked_add(file.bytes.len()).ok_or("PrivateExportRejected")?;
        if total > MAX_TOTAL
            || file.name.is_empty()
            || file.name.contains(['/', '\\', ':'])
            || file.name.chars().any(char::is_control)
            || matches!(file.name.as_str(), "." | "..")
        {
            return Err("PrivateExportRejected".into());
        }
    }
    Ok(())
}

#[cfg(target_os = "linux")]
fn email_export_root() -> Result<PathBuf, String> {
    use std::os::unix::{ffi::OsStrExt, fs::MetadataExt};
    use std::path::Path;

    let checked_tmpfs = |path: &Path| -> Option<(PathBuf, std::fs::Metadata)> {
        if !path.is_absolute() {
            return None;
        }
        let path = path.canonicalize().ok()?;
        let metadata = path.metadata().ok()?;
        let c_path = std::ffi::CString::new(path.as_os_str().as_bytes()).ok()?;
        let mut info = std::mem::MaybeUninit::<libc::statfs>::uninit();
        if !metadata.is_dir() || unsafe { libc::statfs(c_path.as_ptr(), info.as_mut_ptr()) } != 0
            || unsafe { info.assume_init().f_type } != libc::TMPFS_MAGIC
        {
            return None;
        }
        Some((path, metadata))
    };
    if let Some((path, metadata)) = std::env::var_os("XDG_RUNTIME_DIR")
        .and_then(|directory| checked_tmpfs(Path::new(&directory)))
    {
        if metadata.uid() == unsafe { libc::geteuid() } && metadata.mode() & 0o777 == 0o700 {
            return Ok(path);
        }
    }
    checked_tmpfs(Path::new("/dev/shm"))
        .filter(|(_, metadata)| metadata.uid() == 0 && metadata.mode() & 0o1000 != 0)
        .map(|(path, _)| path)
        .ok_or_else(|| "PrivateExportRejected".into())
}
#[cfg(target_os = "windows")]
fn create_private_directory(path: &std::path::Path) -> Result<(), String> {
    use std::os::windows::ffi::OsStrExt;
    use windows::{
        core::{PCWSTR, PWSTR},
        Win32::{
            Foundation::{CloseHandle, LocalFree, HANDLE, HLOCAL},
            Security::{
                Authorization::{
                    ConvertSidToStringSidW, ConvertStringSecurityDescriptorToSecurityDescriptorW,
                    SDDL_REVISION_1,
                },
                GetTokenInformation, TokenUser, PSECURITY_DESCRIPTOR, SECURITY_ATTRIBUTES,
                TOKEN_QUERY, TOKEN_USER,
            },
            Storage::FileSystem::CreateDirectoryW,
            System::Threading::{GetCurrentProcess, OpenProcessToken},
        },
    };
    fn rejected<T>(_: T) -> String {
        "PrivateExportRejected".to_owned()
    }
    struct OwnedHandle(HANDLE);
    impl Drop for OwnedHandle {
        fn drop(&mut self) {
            unsafe {
                let _ = CloseHandle(self.0);
            }
        }
    }
    struct Allocation(*mut std::ffi::c_void);
    impl Drop for Allocation {
        fn drop(&mut self) {
            unsafe {
                let _ = LocalFree(Some(HLOCAL(self.0)));
            }
        }
    }
    let mut token = HANDLE::default();
    unsafe {
        OpenProcessToken(GetCurrentProcess(), TOKEN_QUERY, &mut token).map_err(rejected)?;
    }
    let token = OwnedHandle(token);
    let mut length = 0;
    unsafe {
        let _ = GetTokenInformation(token.0, TokenUser, None, 0, &mut length);
    }
    if length == 0 || length > 65_536 {
        return Err("PrivateExportRejected".into());
    }
    let mut storage = vec![0usize; (length as usize).div_ceil(std::mem::size_of::<usize>())];
    unsafe {
        GetTokenInformation(
            token.0,
            TokenUser,
            Some(storage.as_mut_ptr().cast()),
            length,
            &mut length,
        )
        .map_err(rejected)?;
    }
    let user = unsafe { &*storage.as_ptr().cast::<TOKEN_USER>() };
    let mut sid = PWSTR::null();
    unsafe {
        ConvertSidToStringSidW(user.User.Sid, &mut sid).map_err(rejected)?;
    }
    let _sid = Allocation(sid.0.cast());
    let sid = unsafe { sid.to_string().map_err(rejected)? };
    let sddl: Vec<u16> = format!("D:P(A;OICI;GA;;;{sid})")
        .encode_utf16()
        .chain(Some(0))
        .collect();
    let mut descriptor = PSECURITY_DESCRIPTOR::default();
    unsafe {
        ConvertStringSecurityDescriptorToSecurityDescriptorW(
            PCWSTR(sddl.as_ptr()),
            SDDL_REVISION_1,
            &mut descriptor,
            None,
        )
        .map_err(rejected)?;
    }
    let _descriptor = Allocation(descriptor.0);
    let attributes = SECURITY_ATTRIBUTES {
        nLength: std::mem::size_of::<SECURITY_ATTRIBUTES>() as u32,
        lpSecurityDescriptor: descriptor.0,
        bInheritHandle: false.into(),
    };
    let path: Vec<u16> = path.as_os_str().encode_wide().chain(Some(0)).collect();
    unsafe {
        CreateDirectoryW(PCWSTR(path.as_ptr()), Some(&attributes)).map_err(rejected)?;
    }
    Ok(())
}

pub(crate) struct BoundExport {
    lease: std::sync::Arc<std::sync::Mutex<Option<Exports>>>,
    authorization: ClipboardAuthorization,
    retained: bool,
}
enum ExportPurpose {
    Clipboard,
    Editor,
    Attachment,
    #[cfg(target_os = "linux")]
    EmailAttachment,
}
impl BoundExport {
    pub(crate) fn new(
        files: Vec<ClipboardFile>,
        authorization: ClipboardAuthorization,
    ) -> Result<Self, String> {
        Self::with_access(files, authorization, ExportPurpose::Editor)
    }
    pub(crate) fn readonly(
        files: Vec<ClipboardFile>,
        authorization: ClipboardAuthorization,
    ) -> Result<Self, String> {
        Self::with_access(files, authorization, ExportPurpose::Clipboard)
    }
    pub(crate) fn attachment(files: Vec<ClipboardFile>, authorization: ClipboardAuthorization) -> Result<Self, String> {
        Self::with_access(files, authorization, ExportPurpose::Attachment)
    }
    #[cfg(target_os = "linux")]
    pub(crate) fn email_attachment(files: Vec<ClipboardFile>, authorization: ClipboardAuthorization) -> Result<Self, String> {
        Self::with_access(files, authorization, ExportPurpose::EmailAttachment)
    }
    fn with_access(
        files: Vec<ClipboardFile>,
        authorization: ClipboardAuthorization,
        purpose: ExportPurpose,
    ) -> Result<Self, String> {
        if !authorization.is_current() {
            return Err("PrivacyEpochChanged".into());
        }
        let exports = match purpose {
            ExportPurpose::Attachment => Exports::attachment(files)?,
            #[cfg(target_os = "linux")]
            ExportPurpose::EmailAttachment => Exports::email_attachment(files)?,
            ExportPurpose::Editor => Exports::create_with_access(files, true)?,
            ExportPurpose::Clipboard => Exports::create_with_access(files, false)?,
        };
        let lease = std::sync::Arc::new(std::sync::Mutex::new(Some(exports)));
        {
            let mut active = ACTIVE
                .get_or_init(Default::default)
                .lock()
                .unwrap_or_else(std::sync::PoisonError::into_inner);
            active.retain(|entry| {
                entry
                    .lease
                    .lock()
                    .unwrap_or_else(std::sync::PoisonError::into_inner)
                    .is_some()
            });
            active.push(ActiveLease {
                lease: lease.clone(),
                clipboard: matches!(purpose, ExportPurpose::Clipboard),
            });
        }
        if !authorization.is_current() {
            let _ = close_exports(
                &mut lease
                    .lock()
                    .unwrap_or_else(std::sync::PoisonError::into_inner),
            );
            return Err("PrivacyEpochChanged".into());
        }
        let owned = lease.clone();
        let check = authorization.clone();
        std::thread::spawn(move || {
            let deadline = std::time::Instant::now() + std::time::Duration::from_secs(300);
            while check.is_current() && std::time::Instant::now() < deadline {
                if owned
                    .lock()
                    .unwrap_or_else(std::sync::PoisonError::into_inner)
                    .is_none()
                {
                    return;
                }
                std::thread::sleep(std::time::Duration::from_millis(100));
            }
            while close_exports(
                &mut owned
                    .lock()
                    .unwrap_or_else(std::sync::PoisonError::into_inner),
            )
            .is_err()
            {
                std::thread::sleep(std::time::Duration::from_millis(100));
            }
        });
        Ok(Self {
            lease,
            authorization,
            retained: false,
        })
    }
    pub(crate) fn paths(&self) -> Result<Vec<String>, String> {
        if !self.authorization.is_current() {
            return Err("PrivacyEpochChanged".into());
        }
        self.lease
            .lock()
            .map_err(|_| "PrivateExportRejected".to_owned())?
            .as_ref()
            .map(Exports::paths)
            .ok_or("PrivacyEpochChanged".into())
    }
    pub(crate) fn modified(&self, index: usize) -> Result<std::time::SystemTime, String> {
        if !self.authorization.is_current() {
            return Err("PrivacyEpochChanged".into());
        }
        self.lease
            .lock()
            .map_err(|_| "PrivateExportRejected")?
            .as_ref()
            .ok_or("PrivacyEpochChanged")?
            .modified(index)
    }
    pub(crate) fn read(&self, index: usize) -> Result<Vec<u8>, String> {
        if !self.authorization.is_current() {
            return Err("PrivacyEpochChanged".into());
        }
        let result = self
            .lease
            .lock()
            .map_err(|_| "PrivateExportRejected")?
            .as_ref()
            .ok_or("PrivacyEpochChanged")?
            .read(index)?;
        if !self.authorization.is_current() {
            return Err("PrivacyEpochChanged".into());
        }
        Ok(result)
    }
    pub(crate) fn retain(mut self) {
        self.retained = true;
    }
    pub(crate) fn close(&mut self) -> Result<(), String> {
        let mut lease = self
            .lease
            .lock()
            .map_err(|_| "PrivateExportRevocationUnconfirmed")?;
        close_exports(&mut lease)
    }
}
impl Drop for BoundExport {
    fn drop(&mut self) {
        if !self.retained {
            let _ = close_exports(
                &mut self
                    .lease
                    .lock()
                    .unwrap_or_else(std::sync::PoisonError::into_inner),
            );
        }
    }
}

fn close_exports(lease: &mut Option<Exports>) -> Result<(), String> {
    if let Some(exports) = lease.as_mut() {
        exports.stop()?;
    }
    lease.take();
    Ok(())
}
pub(crate) fn revoke() -> Result<(), String> {
    revoke_matching(false)
}
#[cfg(any(target_os = "linux", target_os = "windows"))]
pub(crate) fn revoke_clipboard() -> Result<(), String> {
    revoke_matching(true)
}
fn revoke_matching(clipboard_only: bool) -> Result<(), String> {
    let Some(active) = ACTIVE.get() else {
        return Ok(());
    };
    let mut active = active
        .lock()
        .unwrap_or_else(std::sync::PoisonError::into_inner);
    let mut failed = false;
    active.retain(|entry| {
        let mut lease = entry
            .lease
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner);
        if !clipboard_only || entry.clipboard {
            if close_exports(&mut lease).is_err() {
                failed = true;
            }
        }
        lease.is_some()
    });
    if failed {
        Err("PrivateExportRevocationUnconfirmed".into())
    } else {
        Ok(())
    }
}

impl Drop for Exports {
    fn drop(&mut self) {
        #[cfg(target_os = "linux")]
        self.owner.take();
        self.handles.clear();
        let _ = self.remove_named_files();
        if let Some(directory) = self.directory.take() {
            if let Ok(children) = std::fs::read_dir(&directory) {
                for child in children.flatten() {
                    let _ = std::fs::remove_dir(child.path());
                }
            }
            let _ = std::fs::remove_dir(directory);
        }
    }
}
#[cfg(target_os = "linux")]
#[path = "private_file_owner.rs"]
mod linux_owner;

#[cfg(test)]
mod tests {
    // BoundExport registers leases in the process-wide ACTIVE list. A test
    // calling revoke() would otherwise close another test's live attachment.
    static BOUND_EXPORTS: std::sync::Mutex<()> = std::sync::Mutex::new(());

    #[cfg(target_os = "windows")]
    #[test]
    fn attachment_reader_can_deny_write_and_delete_sharing() {
        use std::io::Read;
        use std::os::windows::fs::OpenOptionsExt;
        let mut export = Exports::attachment(vec![ClipboardFile { name: "attachment.png".into(), bytes: b"fixture image bytes".to_vec() }]).unwrap();
        let path = export.paths()[0].clone();
        let mut reader = std::fs::OpenOptions::new().read(true).share_mode(1).open(&path).unwrap();
        let mut bytes = Vec::new();
        reader.read_to_end(&mut bytes).unwrap();
        assert_eq!(bytes, b"fixture image bytes");
        assert!(export.stop().is_err(), "an unconfirmed external read cannot acknowledge revocation");
        drop(reader);
        export.stop().unwrap();
        drop(export);
        assert!(!std::path::Path::new(&path).exists());
    }
    #[cfg(target_os = "windows")]
    #[test]
    fn export_owner_subprocess() {
        if std::env::var_os("DZC_EXPORT_OWNER_TEST_CHILD").is_none() { return; }
        let export = Exports::create_with_access(vec![ClipboardFile { name: "crash.txt".into(), bytes: b"synthetic crash fixture".to_vec() }], true).unwrap();
        println!("DZC_EXPORT_PATH={}", serde_json::to_string(&export.paths()[0]).unwrap());
        std::io::stdout().flush().unwrap();
        loop { std::thread::park(); }
    }

    #[cfg(target_os = "windows")]
    #[test]
    fn guardian_cleans_after_owner_crash_and_nonsharing_editor_close() {
        use std::{io::BufRead, os::windows::{fs::OpenOptionsExt, process::CommandExt}, process::{Command, Stdio}};
        let mut owner = Command::new(std::env::current_exe().unwrap())
            .args(["--exact", "private_files::tests::export_owner_subprocess", "--nocapture"])
            .env("DZC_EXPORT_OWNER_TEST_CHILD", "1").creation_flags(0x08000000)
            .stdin(Stdio::null()).stdout(Stdio::piped()).stderr(Stdio::null()).spawn().unwrap();
        let reader = std::io::BufReader::new(owner.stdout.take().unwrap());
        let path: String = reader.lines().map(Result::unwrap).find_map(|line| line.split_once("DZC_EXPORT_PATH=")
            .map(|(_, value)| serde_json::from_str(value).unwrap())).expect("owner published fixture path");
        let editor = std::fs::OpenOptions::new().read(true).share_mode(3).open(&path).unwrap();
        owner.kill().unwrap();
        owner.wait().unwrap();
        drop(editor);
        let deadline = std::time::Instant::now() + std::time::Duration::from_secs(10);
        while std::path::Path::new(&path).exists() && std::time::Instant::now() < deadline {
            std::thread::sleep(std::time::Duration::from_millis(25));
        }
        assert!(!std::path::Path::new(&path).exists(), "guardian must remove plaintext after abrupt owner exit");
    }
    #[cfg(target_os = "windows")]
    #[test]
    fn external_editor_without_delete_sharing_can_open_but_blocks_revocation_until_closed() {
        use std::os::windows::fs::OpenOptionsExt;
        let mut export = Exports::create_with_access(vec![ClipboardFile { name: "editor.txt".into(), bytes: b"synthetic".to_vec() }], true).unwrap();
        let path = export.paths()[0].clone();
        let editor = std::fs::OpenOptions::new().read(true).write(true).share_mode(3).open(&path).unwrap();
        assert!(export.stop().is_err());
        drop(editor);
        export.stop().unwrap();
        drop(export);
        assert!(!std::path::Path::new(&path).exists());
    }
    use super::*;
    #[cfg(target_os = "linux")]
    #[test]
    fn named_email_export_revokes_duplicate_names_without_affecting_existing_readers() {
        let _leases = BOUND_EXPORTS.lock().unwrap();
        use dzc_core::api::{HistoryService, PrivacySessionCommand, SensitiveAccess};
        use std::os::unix::fs::PermissionsExt;

        let history = HistoryService::open(std::path::Path::new(":memory:")).unwrap();
        let entry = serde_json::from_value(serde_json::json!({
            "id":0, "content_type":"text", "content":"test attachment", "preview":"test attachment",
            "source_app":"Synthetic", "timestamp":1, "is_pinned":false,
        })).unwrap();
        let id = history.save(&entry, None).unwrap();
        let permit = history.privacy().authorize_selected_copy(id, None, SensitiveAccess::Denied, None, 1).unwrap();
        let export = history.external_files_authorized(id, &permit, 1).unwrap();
        let lease = BoundExport::email_attachment(
            [b"first".to_vec(), b"second".to_vec()].into_iter().map(|bytes| ClipboardFile {
                name: "capture.png".into(), bytes,
            }).collect(),
            export.authorization,
        ).unwrap();
        let paths = lease.paths().unwrap();
        assert_ne!(paths[0], paths[1]);
        for (path, content) in paths.iter().zip([b"first".as_slice(), b"second"]) {
            let path = std::path::Path::new(path);
            assert_eq!(path.file_name().unwrap(), "capture.png");
            assert_eq!(path.metadata().unwrap().permissions().mode() & 0o777, 0o400);
            assert_eq!(path.parent().unwrap().metadata().unwrap().permissions().mode() & 0o777, 0o700);
            assert_eq!(std::fs::read(path).unwrap(), content);
        }
        let mut reader = File::open(&paths[0]).unwrap();
        history.privacy().set_session(PrivacySessionCommand::On { duration_ms: None }, 2).unwrap();
        assert!(lease.paths().is_err());
        lease.retain();
        let deadline = std::time::Instant::now() + std::time::Duration::from_secs(3);
        while std::path::Path::new(&paths[0]).exists() && std::time::Instant::now() < deadline {
            std::thread::sleep(std::time::Duration::from_millis(10));
        }
        for path in &paths {
            assert!(!std::path::Path::new(path).exists());
        }
        // An email client that already took the attachment controls its own copy.
        let mut bytes = Vec::new();
        std::io::Read::read_to_end(&mut reader, &mut bytes).unwrap();
        assert_eq!(bytes, b"first");
    }

    #[cfg(target_os = "linux")]
    #[test]
    fn named_email_export_owner_subprocess() {
        if std::env::var_os("DZC_EMAIL_EXPORT_TEST_CHILD").is_none() { return; }
        let export = Exports::email_attachment(vec![ClipboardFile {
            name: "capture.png".into(),
            bytes: b"fictional screenshot".to_vec(),
        }]).unwrap();
        println!("DZC_EXPORT_PATH={}", serde_json::to_string(&export.paths()[0]).unwrap());
        std::io::stdout().flush().unwrap();
        loop { std::thread::park(); }
    }

    #[cfg(target_os = "linux")]
    #[test]
    fn named_email_export_removes_files_after_abrupt_host_exit() {
        use std::{io::BufRead, process::{Command, Stdio}};
        let mut child = Command::new(std::env::current_exe().unwrap())
            .args(["--exact", "private_files::tests::named_email_export_owner_subprocess", "--nocapture"])
            .env("DZC_EMAIL_EXPORT_TEST_CHILD", "1")
            .stdin(Stdio::null()).stdout(Stdio::piped()).stderr(Stdio::null()).spawn().unwrap();
        let reader = std::io::BufReader::new(child.stdout.take().unwrap());
        let path: String = reader.lines().map(Result::unwrap).find_map(|line| line.split_once("DZC_EXPORT_PATH=")
            .map(|(_, value)| serde_json::from_str(value).unwrap())).expect("owner published fixture path");
        let contents = std::fs::read(&path);
        child.kill().unwrap();
        child.wait().unwrap();
        assert_eq!(contents.unwrap(), b"fictional screenshot");
        let path = std::path::Path::new(&path);
        let root = path.parent().unwrap().parent().unwrap();
        let deadline = std::time::Instant::now() + std::time::Duration::from_secs(3);
        while root.exists() && std::time::Instant::now() < deadline {
            std::thread::sleep(std::time::Duration::from_millis(10));
        }
        assert!(!root.exists(), "the export directory must disappear after a crash");
    }

    #[cfg(target_os = "linux")]
    #[test]
    fn owner_descriptor_table_excludes_the_hosts_other_files() {
        let unrelated = std::fs::File::open("/proc/self/status").unwrap();
        let exports = Exports::create(vec![ClipboardFile {
            name: "synthetic.txt".into(),
            bytes: b"one member".to_vec(),
        }])
        .unwrap();
        let path = exports.paths().remove(0);
        let pid = path.split('/').nth(2).unwrap();
        let descriptors: Vec<_> = std::fs::read_dir(format!("/proc/{pid}/fd"))
            .unwrap()
            .collect();
        assert_eq!(descriptors.len(), 2, "one member and one control pipe");
        use std::os::fd::AsRawFd;
        assert!(std::fs::read_link(format!("/proc/{pid}/fd/{}", unrelated.as_raw_fd())).is_err());
    }
    #[test]
    fn external_editor_reads_the_bound_handle_and_revoke_stops_following_it() {
        let _leases = BOUND_EXPORTS.lock().unwrap();
        use dzc_core::api::{
            HistoryService, PrivacySessionCommand, SensitiveAccess,
        };
        let history = HistoryService::open(std::path::Path::new(":memory:")).unwrap();
        let entry = serde_json::from_value(serde_json::json!({"id":0,"content_type":"text","content":"editor A","preview":"editor A","source_app":"Synthetic","timestamp":1,"is_pinned":false})).unwrap();
        let id = history.save(&entry, None).unwrap();
        let permit = history
            .privacy()
            .authorize_selected_copy(
                id,
                None,
                SensitiveAccess::Denied,
                None,
                1,
            )
            .unwrap();
        let export = history.external_files_authorized(id, &permit, 1).unwrap();
        let original = BoundExport::new(export.files, export.authorization).unwrap();
        let old_path = original.paths().unwrap().remove(0);
        std::fs::write(&old_path, b"edited A").unwrap();
        assert_eq!(original.read(0).unwrap(), b"edited A");
        history
            .privacy()
            .set_session(PrivacySessionCommand::On { duration_ms: None }, 2)
            .unwrap();
        assert!(original.read(0).is_err());
        revoke().unwrap();
        let next = Exports::create(vec![ClipboardFile {
            name: "DezirClip.txt".into(),
            bytes: b"editor B".to_vec(),
        }])
        .unwrap();
        assert!(original.read(0).is_err());
        assert!(original.modified(0).is_err());
        assert!(std::fs::read(&old_path).is_err());
        assert_eq!(next.read(0).unwrap(), b"editor B");
    }
    #[test]
    fn revoked_export_never_aliases_a_later_export_in_this_host() {
        let first = Exports::create(vec![ClipboardFile {
            name: "same.txt".into(),
            bytes: b"export A".to_vec(),
        }])
        .unwrap();
        let old_path = first.paths().remove(0);
        drop(first);
        let second = Exports::create(vec![ClipboardFile {
            name: "same.txt".into(),
            bytes: b"export B".to_vec(),
        }])
        .unwrap();
        assert_ne!(old_path, second.paths()[0]);
        assert!(std::fs::read(&old_path).is_err());
        assert_eq!(std::fs::read(&second.paths()[0]).unwrap(), b"export B");
        assert_eq!(second.read(0).unwrap(), b"export B");
    }
    #[test]
    fn equal_and_case_equivalent_basenames_preserve_every_member() {
        let names = ["same.txt", "same.txt", "SAME.TXT"];
        let exports = Exports::create(
            names
                .iter()
                .enumerate()
                .map(|(index, name)| ClipboardFile {
                    name: (*name).into(),
                    bytes: vec![index as u8],
                })
                .collect(),
        )
        .unwrap();
        let paths = exports.paths();
        assert_eq!(paths.len(), names.len());
        for (index, path) in paths.iter().enumerate() {
            assert_eq!(std::fs::read(path).unwrap(), vec![index as u8]);
            assert_eq!(exports.read(index).unwrap(), vec![index as u8]);
        }
        drop(exports);
        for path in paths {
            assert!(std::fs::read(path).is_err());
        }
    }
    #[test]
    fn new_readers_are_revoked_while_an_existing_reader_can_finish() {
        use std::io::Read;
        let exports = Exports::create(vec![ClipboardFile {
            name: "synthetic.txt".into(),
            bytes: b"shared existing reader".to_vec(),
        }])
        .unwrap();
        let path = exports.paths().remove(0);
        let mut reader = std::fs::File::open(&path).unwrap();
        drop(exports);
        assert!(std::fs::File::open(&path).is_err());
        let mut bytes = Vec::new();
        reader.read_to_end(&mut bytes).unwrap();
        assert_eq!(bytes, b"shared existing reader");
        drop(reader);
        assert!(!std::path::Path::new(&path).exists());
    }
    #[test]
    fn independent_reader_gets_complete_bytes_and_closed_kernel_lease_leaves_no_file() {
        let exports = Exports::create(vec![ClipboardFile {
            name: "synthetic.txt".into(),
            bytes: b"private synthetic bytes".to_vec(),
        }])
        .unwrap();
        let paths = exports.paths();
        assert_eq!(
            std::fs::read(&paths[0]).unwrap(),
            b"private synthetic bytes"
        );
        #[cfg(target_os = "linux")]
        assert!(!paths[0].starts_with(&format!("/proc/{}/fd/", std::process::id())));
        drop(exports);
        assert!(!std::path::Path::new(&paths[0]).exists());
    }
}

#[cfg(all(test, target_os = "windows", not(feature = "portable")))]
mod native_protected_resource_tests {
    use dzc_core::api::{
        HistoryService, PrivacySessionCommand, SensitiveAccess,
    };
    #[test]
    fn native_dpapi_protected_files_remain_ciphertext_and_external_lease_revocation_closes_new_readers(
    ) {
        const CHILD: &str = "DZC_NATIVE_PROTECTED_EXPORT_TEST_CHILD";
        if std::env::var_os(CHILD).is_none() {
            use std::os::windows::process::CommandExt;
            let output = std::process::Command::new(std::env::current_exe().unwrap())
                .args([
                    "--exact",
                    "private_files::native_protected_resource_tests::native_dpapi_protected_files_remain_ciphertext_and_external_lease_revocation_closes_new_readers",
                    "--nocapture",
                ])
                .env(CHILD, "1")
                .creation_flags(0x08000000)
                .output()
                .unwrap();
            assert!(output.status.success(), "isolated export scenario failed: {}\n{}",
                String::from_utf8_lossy(&output.stdout), String::from_utf8_lossy(&output.stderr));
            assert!(String::from_utf8_lossy(&output.stdout).contains("1 passed"));
            return;
        }
        crate::install_default_key_provider();
        let directory =
            std::env::temp_dir().join(format!("dzc-native-private-{}", uuid::Uuid::new_v4()));
        let database = directory.join("synthetic.db");
        let history = HistoryService::open(&database).unwrap();
        let source = directory.join("synthetic.txt");
        std::fs::write(&source, b"qvxnativesyntheticfile").unwrap();
        let entry=serde_json::from_value(serde_json::json!({"id":0,"content_type":"file","content":source.to_string_lossy(),"preview":"synthetic","source_app":"Synthetic Native","timestamp":1,"is_pinned":false,"tags":["sensitive"]})).unwrap();
        let id = history.save(&entry, Some(&directory)).unwrap();
        let conn = rusqlite::Connection::open(&database).unwrap();
        let raw: String = conn
            .query_row(
                "SELECT content FROM clipboard_history WHERE id=?1",
                [id],
                |row| row.get(0),
            )
            .unwrap();
        assert!(raw.starts_with("dpapi:"));
        assert!(!raw.contains("qvxnativesyntheticfile"));
        assert!(!directory.join("attachments").exists());
        let permit = history
            .privacy()
            .authorize_selected_copy(
                id,
                None,
                SensitiveAccess::ExplicitUserAction,
                None,
                1,
            )
            .unwrap();
        let preview = history
            .get_entry_for_preview_authorized(id, &permit, 1)
            .unwrap()
            .unwrap();
        assert!(preview.content.is_empty());
        assert_eq!(preview.preview, "synthetic.txt");
        let export = history.external_files_authorized(id, &permit, 1).unwrap();
        let native = crate::runtime::private_file_export(export).unwrap();
        let path = native.paths().unwrap().remove(0);
        let mut reader = std::fs::File::open(&path).unwrap();
        history
            .privacy()
            .set_session(PrivacySessionCommand::On { duration_ms: None }, 2)
            .unwrap();
        crate::runtime::revoke_private_exports().unwrap();
        assert!(std::fs::File::open(&path).is_err());
        use std::io::Read;
        let mut bytes = Vec::new();
        reader.read_to_end(&mut bytes).unwrap();
        assert_eq!(bytes, b"qvxnativesyntheticfile");
        drop(reader);
        assert!(!std::path::Path::new(&path).exists());
        assert!(native.paths().is_err());
        assert_eq!(std::fs::read(&source).unwrap(), b"qvxnativesyntheticfile");
        drop((native, conn, history));
        let _ = std::fs::remove_dir_all(directory);
    }
}
