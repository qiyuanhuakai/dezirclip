//! A separate owner creates a fresh directory, never accepting any path to
//! clean from another process. On host failure EOF still removes its files.
use std::{
    io::{self, Read, Write},
    path::PathBuf,
};

fn create() -> io::Result<tempfile::TempDir> {
    use std::os::unix::fs::PermissionsExt;
    let dir = tempfile::Builder::new().prefix("dzc-private-").tempdir()?;
    std::fs::set_permissions(dir.path(), std::fs::Permissions::from_mode(0o700))?;
    Ok(dir)
}

pub fn watch() -> io::Result<()> {
    let dir = create()?;
    let mut reply = io::stdout().lock();
    serde_json::to_writer(&mut reply, dir.path())?;
    reply.write_all(b"\n")?;
    reply.flush()?;
    // There is no command channel. Closing the lifetime pipe revokes access.
    let _ = io::stdin().read(&mut [0u8; 1]);
    dir.close()
}

#[cfg(not(test))]
pub(crate) struct Owner(std::process::Child);

#[cfg(not(test))]
impl Owner {
    pub(crate) fn start() -> io::Result<(Self, PathBuf)> {
        use std::{
            io::{BufRead, BufReader},
            os::unix::fs::MetadataExt,
            process::{Command, Stdio},
        };
        let mut child = Self(
            Command::new(std::env::current_exe()?)
                .arg("--own-exports")
                .stdin(Stdio::piped())
                .stdout(Stdio::piped())
                .stderr(Stdio::null())
                .spawn()?,
        );
        let output = child
            .0
            .stdout
            .take()
            .ok_or_else(|| io::Error::other("MissingExportPipe"))?;
        let mut line = String::new();
        BufReader::new(output.take(8192)).read_line(&mut line)?;
        let path: PathBuf = serde_json::from_str(&line)?;
        let meta = std::fs::symlink_metadata(&path)?;
        if !path.is_absolute()
            || !meta.is_dir()
            || meta.mode() & 0o077 != 0
            || meta.uid() != unsafe { libc::geteuid() }
            || path.parent() != Some(std::env::temp_dir().as_path())
            || !path
                .file_name()
                .is_some_and(|name| name.as_encoded_bytes().starts_with(b"dzc-private-"))
        {
            return Err(io::ErrorKind::PermissionDenied.into());
        }
        Ok((child, path))
    }
}

#[cfg(not(test))]
impl Drop for Owner {
    fn drop(&mut self) {
        self.0.stdin.take();
        let _ = self.0.wait();
    }
}

// Unit tests run inside libtest. The packaged helper verifies the independent
// owner and the actual pasteboard in the installed application smoke test.
#[cfg(test)]
pub(crate) struct Owner {
    _dir: tempfile::TempDir,
}
#[cfg(test)]
impl Owner {
    pub(crate) fn start() -> io::Result<(Self, PathBuf)> {
        let dir = create()?;
        let path = dir.path().to_owned();
        Ok((Self { _dir: dir }, path))
    }
}
