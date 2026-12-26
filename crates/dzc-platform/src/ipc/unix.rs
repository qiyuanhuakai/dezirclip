use super::{denied, namespace, PeerIdentity};
use std::{fs, io, os::{fd::AsRawFd, unix::fs::{MetadataExt, OpenOptionsExt, PermissionsExt}}, path::{Path, PathBuf}, pin::Pin, task::{Context, Poll}, time::Duration};
use tokio::{io::{AsyncRead, AsyncWrite, ReadBuf}, net::{UnixListener, UnixStream}};

pub fn current_identity() -> io::Result<PeerIdentity> {
    // Native identity is independent of USER, HOME and any hello message.
    let uid = unsafe { libc::geteuid() };
    #[cfg(target_os = "linux")]
    let session = std::env::var("WAYLAND_DISPLAY").or_else(|_| std::env::var("DISPLAY")).unwrap_or_else(|_| "headless".into());
    #[cfg(target_os = "macos")]
    let session = "user".into();
    Ok(PeerIdentity { user: uid.to_string(), session, pid: Some(std::process::id()) })
}

fn private_directory(path: &Path) -> io::Result<()> {
    use std::os::unix::fs::DirBuilderExt;
    match fs::DirBuilder::new().mode(0o700).create(path) {
        Ok(()) => (),
        Err(error) if error.kind() == io::ErrorKind::AlreadyExists => (),
        Err(error) => return Err(error),
    }
    let metadata = fs::symlink_metadata(path)?;
    if !metadata.is_dir() || metadata.file_type().is_symlink() || metadata.uid() != unsafe { libc::geteuid() } || metadata.mode() & 0o077 != 0 { return Err(denied()); }
    Ok(())
}

/// Resolve the profile before deriving its endpoint namespace. Reject a symlink
/// at the profile itself and aliases through parents converge on the same path.
#[cfg(target_os = "macos")]
pub fn canonical_private_directory(path: &Path) -> io::Result<PathBuf> {
    if !path.is_absolute() { return Err(io::Error::from(io::ErrorKind::InvalidInput)); }
    private_directory(path)?;
    let canonical = fs::canonicalize(path)?;
    private_directory(&canonical)?;
    Ok(canonical)
}

/// Keep profile ownership independent of temporary socket directory cleanup.
#[cfg(target_os = "macos")]
pub fn lock_private_profile(directory: &Path) -> io::Result<fs::File> {
    private_directory(directory)?;
    let file = fs::File::options().read(true).write(true).create(true).mode(0o600)
        .custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK | libc::O_CLOEXEC)
        .open(directory.join("profile.lock"))?;
    let metadata = file.metadata()?;
    if !metadata.is_file() || metadata.uid() != unsafe { libc::geteuid() } ||
        metadata.nlink() != 1 || metadata.mode() & 0o077 != 0 {
        return Err(denied());
    }
    if unsafe { libc::flock(file.as_raw_fd(), libc::LOCK_EX | libc::LOCK_NB) } != 0 {
        let error = io::Error::last_os_error();
        return Err(if error.kind() == io::ErrorKind::WouldBlock {
            io::Error::from(io::ErrorKind::AddrInUse)
        } else { error });
    }
    Ok(file)
}

const SOCKET_LIMIT: usize = 100;

// Headless sessions may have no XDG_RUNTIME_DIR. Keep the existing address
// whenever it fits, including upgraded profiles. A deeply nested data path
// must not exceed sockaddr_un or be mistaken for a running desktop.
#[cfg(target_os = "linux")]
fn linux_endpoint_directory(root: &Path, name: &str) -> io::Result<PathBuf> {
    let directory = root.join(name);
    if directory.join("host.sock").as_os_str().as_encoded_bytes().len() <= SOCKET_LIMIT {
        return Ok(directory);
    }
    // Use a stable, short parent for every participant in the session.
    // in_directory still checks private ownership, mode and symlinks.
    let temp = Path::new("/tmp");
    let metadata = fs::symlink_metadata(temp)?;
    if !metadata.is_dir() || metadata.uid() != 0 || metadata.mode() & 0o1000 == 0 {
        return Err(denied());
    }
    Ok(temp.join(name))
}

#[derive(Debug, Clone)]
pub struct Endpoint { path: PathBuf, identity: PeerIdentity }
impl Endpoint {
    pub fn for_current_session(data_directory: &Path) -> io::Result<Self> {
        let identity = current_identity()?;
        #[cfg(target_os = "linux")]
        let root = std::env::var_os("XDG_RUNTIME_DIR").map(PathBuf::from).unwrap_or_else(|| data_directory.to_path_buf());
        // The Darwin socket path has a short sockaddr_un limit. The
        // sticky system directory contains a private, per-user profile scope.
        #[cfg(target_os = "macos")]
        let root = Path::new("/private/tmp");
        let name = format!("dzc-{}", namespace(data_directory, &identity));
        #[cfg(target_os = "linux")]
        let directory = linux_endpoint_directory(&root, &name)?;
        #[cfg(target_os = "macos")]
        let directory = root.join(name);
        Self::in_directory(&directory)
    }
    /// Explicit private directory for isolated profiles and transport tests.
    pub fn in_directory(directory: &Path) -> io::Result<Self> {
        private_directory(directory)?;
        let path = directory.join("host.sock");
        if path.as_os_str().as_encoded_bytes().len() > SOCKET_LIMIT { return Err(io::Error::new(io::ErrorKind::InvalidInput, "local endpoint path too long")); }
        Ok(Self { path, identity: current_identity()? })
    }
    pub fn address(&self) -> &Path { &self.path }
    pub fn control_path(&self) -> PathBuf { self.path.with_extension("control.json") }
    pub async fn connect(&self, timeout: Duration) -> io::Result<Stream> {
        let stream = tokio::time::timeout(timeout, UnixStream::connect(&self.path)).await.map_err(|_| io::Error::from(io::ErrorKind::TimedOut))??;
        let peer = authenticated_peer(&stream, &self.identity)?;
        Ok(Stream(stream, peer))
    }
    pub fn bind(&self) -> io::Result<Listener> {
        let lock = fs::OpenOptions::new().read(true).write(true).create(true).mode(0o600).custom_flags(libc::O_NOFOLLOW | libc::O_CLOEXEC).open(self.path.with_extension("lock"))?;
        let metadata = lock.metadata()?;
        if !metadata.is_file() || metadata.uid().to_string() != self.identity.user || metadata.mode() & 0o077 != 0 { return Err(denied()); }
        if unsafe { libc::flock(lock.as_raw_fd(), libc::LOCK_EX | libc::LOCK_NB) } != 0 { return Err(io::Error::from(io::ErrorKind::AddrInUse)); }
        // A stale socket is removed only after proving it is not accepting clients.
        if self.path.exists() {
            let metadata = fs::symlink_metadata(&self.path)?;
            use std::os::unix::fs::FileTypeExt;
            if !metadata.file_type().is_socket() || metadata.uid().to_string() != self.identity.user { return Err(denied()); }
            match std::os::unix::net::UnixStream::connect(&self.path) {
                Ok(_) => return Err(io::Error::from(io::ErrorKind::AddrInUse)),
                Err(error) if error.kind() == io::ErrorKind::ConnectionRefused => fs::remove_file(&self.path)?,
                Err(error) => return Err(error),
            }
        }
        let listener = UnixListener::bind(&self.path)?;
        fs::set_permissions(&self.path, fs::Permissions::from_mode(0o600))?;
        Ok(Listener {
            listener, endpoint: self.clone(), _lock: lock,
            #[cfg(target_os = "macos")]
            required_pid: None,
        })
    }

    /// Restrict an inherited helper endpoint to its actual launcher. The
    /// caller still provides a private grant and watches launcher lifetime.
    #[cfg(target_os = "macos")]
    pub fn bind_for_parent(&self) -> io::Result<Listener> {
        let parent = unsafe { libc::getppid() };
        if parent <= 1 { return Err(denied()); }
        let mut listener = self.bind()?;
        listener.required_pid = Some(parent as u32);
        Ok(listener)
    }
}

pub struct Listener {
    listener: UnixListener,
    endpoint: Endpoint,
    _lock: fs::File,
    #[cfg(target_os = "macos")]
    required_pid: Option<u32>,
}
impl Listener {
    pub async fn accept(&mut self) -> io::Result<Stream> {
        let (stream, _) = self.listener.accept().await?;
        let credentials = authenticated_peer(&stream, &self.endpoint.identity);
        #[cfg(target_os = "macos")]
        let credentials = credentials.map_err(|error| {
            // Darwin can lose the peer credentials between accept and lookup.
            // Reject just that stream, as for any other unauthenticated peer.
            if error.kind() == io::ErrorKind::NotConnected { denied() } else { error }
        });
        let peer = credentials?;
        #[cfg(target_os = "macos")]
        if self.required_pid.is_some_and(|pid| peer.pid() != Some(pid)) { return Err(denied()); }
        Ok(Stream(stream, peer))
    }
}
impl Drop for Listener { fn drop(&mut self) { let _ = fs::remove_file(&self.endpoint.path); } }

fn authenticated_peer(stream: &UnixStream, local: &PeerIdentity) -> io::Result<PeerIdentity> {
    let peer = stream.peer_cred()?;
    if peer.uid().to_string() != local.user { return Err(denied()); }
    let pid = peer.pid().and_then(|pid| u32::try_from(pid).ok()).filter(|&pid| pid != 0);
    #[cfg(target_os = "macos")]
    if pid.is_none() { return Err(denied()); }
    Ok(PeerIdentity { pid, ..local.clone() })
}

pub struct Stream(UnixStream, PeerIdentity);
impl Stream {
    pub fn authenticate_after_read(&self) -> io::Result<PeerIdentity> { Ok(self.1.clone()) }
}
impl AsyncRead for Stream {
    fn poll_read(mut self: Pin<&mut Self>, cx: &mut Context<'_>, buffer: &mut ReadBuf<'_>) -> Poll<io::Result<()>> { Pin::new(&mut self.0).poll_read(cx, buffer) }
}
impl AsyncWrite for Stream {
    fn poll_write(mut self: Pin<&mut Self>, cx: &mut Context<'_>, data: &[u8]) -> Poll<io::Result<usize>> { Pin::new(&mut self.0).poll_write(cx, data) }
    fn poll_flush(mut self: Pin<&mut Self>, cx: &mut Context<'_>) -> Poll<io::Result<()>> { Pin::new(&mut self.0).poll_flush(cx) }
    fn poll_shutdown(mut self: Pin<&mut Self>, cx: &mut Context<'_>) -> Poll<io::Result<()>> { Pin::new(&mut self.0).poll_shutdown(cx) }
}

#[cfg(all(test, target_os = "linux"))]
mod endpoint_path_tests {
    use super::*;

    #[test]
    fn headless_upgrade_preserves_short_addresses_and_bounds_long_utf8_paths() {
        let user = current_identity().unwrap();
        let name = format!("dzc-{}", namespace(Path::new("/some/profile"), &user));
        let short = Path::new("/run/user/1000");
        assert_eq!(linux_endpoint_directory(short, &name).unwrap(), short.join(&name));
        let limit = SOCKET_LIMIT - short.join(&name).join("host.sock").as_os_str().as_encoded_bytes().len();
        let boundary = PathBuf::from(format!("{}{}", short.display(), "x".repeat(limit)));
        assert_eq!(linux_endpoint_directory(&boundary, &name).unwrap(), boundary.join(&name));
        for root in [boundary.join("x"), short.join("测试".repeat(12))] {
            let directory = linux_endpoint_directory(&root, &name).unwrap();
            assert_eq!(directory, Path::new("/tmp").join(&name));
            assert!(directory.join("host.sock").as_os_str().as_encoded_bytes().len() <= SOCKET_LIMIT);
        }
    }
}
