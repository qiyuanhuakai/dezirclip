//! One-time protection for the last shared Tauri/Native database. The writer
//! reservation spans the SQLite snapshot, sidecars, version gate and checks.
//! We never include a WAL/SHM file, an external file reference or a raw key.
use super::{migrations, profile_migration};
use crate::infrastructure::{encryption, local_file};
use rusqlite::{Connection, OpenFlags};
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use std::{
    fs, io,
    path::{Path, PathBuf},
};
use zeroize::Zeroizing;

type Result<T> = std::result::Result<T, String>;
fn message(e: impl std::fmt::Display) -> String {
    e.to_string()
}
const RECEIPT: &str = "recovery.json";
const DATA: [&str; 3] = ["attachments", "emoji_favorites", "profile-id"];
const PREFIX: &str = ".dzc-recovery-";
const SHARED: i32 = 24;

#[derive(Serialize, Deserialize, Debug, PartialEq, Eq)]
#[serde(deny_unknown_fields)]
pub struct ProfileSummary {
    pub version: i32,
    pub records: i64,
    pub protected: i64,
    pub pinned: i64,
    pub tags: i64,
    pub rules: i64,
}

#[derive(Serialize, Deserialize, Debug)]
#[serde(deny_unknown_fields)]
pub struct RecoveryInfo {
    pub directory: PathBuf,
    pub profile: ProfileSummary,
    pub created_ms: i64,
    pub bytes: u64,
}

#[derive(Serialize, Deserialize, Debug)]
#[serde(deny_unknown_fields)]
struct Manifest {
    database: String,
    profile: ProfileSummary,
    created_ms: i64,
    settings: String,
    contents: Tree,
}

fn readonly(path: &Path) -> Result<Connection> {
    local_file::open_regular_nofollow(path).map_err(message)?;
    let conn =
        Connection::open_with_flags(path, OpenFlags::SQLITE_OPEN_READ_ONLY).map_err(message)?;
    migrations::register_privacy_functions(&conn).map_err(message)?;
    Ok(conn)
}

fn summary(conn: &Connection) -> Result<ProfileSummary> {
    let version = conn
        .query_row("SELECT MAX(version) FROM schema_migrations", [], |r| {
            r.get::<_, i32>(0)
        })
        .map_err(message)?;
    let rules = if version >= 24 {
        conn.query_row("SELECT count(*) FROM privacy_rules", [], |r| r.get(0))
            .map_err(message)?
    } else {
        0
    };
    conn.query_row("SELECT count(*),coalesce(sum(NOT dc_search_visible(tags,content,preview,html_content,ocr_text)),0),coalesce(sum(is_pinned<>0),0),(SELECT count(*) FROM saved_tags) FROM clipboard_history",[],|r|Ok(ProfileSummary{
        version,records:r.get(0)?,protected:r.get(1)?,pinned:r.get(2)?,tags:r.get(3)?,rules
    })).map_err(message)
}

pub fn profile_needs_upgrade(path: &Path) -> Result<bool> {
    if !matches!(
        path.file_name().and_then(|s| s.to_str()),
        Some("clipboard.db" | "history.sqlite3")
    ) || !path.try_exists().map_err(message)?
    {
        return Ok(false);
    }
    let db = readonly(path)?;
    let exists:bool=db.query_row("SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='schema_migrations')",[],|r|r.get(0)).map_err(message)?;
    if !exists {
        return Ok(false);
    }
    let version = db
        .query_row(
            "SELECT COALESCE(MAX(version),0) FROM schema_migrations",
            [],
            |r| r.get::<_, i32>(0),
        )
        .map_err(message)?;
    Ok(version == SHARED)
}

pub fn inspect_profile(path: &Path) -> Result<ProfileSummary> {
    summary(&readonly(path)?)
}

fn feed(hash: &mut Sha256, value: &[u8]) {
    hash.update((value.len() as u64).to_le_bytes());
    hash.update(value);
}

fn settings(conn: &Connection) -> Result<String> {
    // Includes explicitly empty accelerators, paste preferences, custom theme
    // catalogs and startup/language settings without logging their contents.
    let mut hash = Sha256::new();
    let mut stmt = conn
        .prepare("SELECT key,value FROM settings ORDER BY key")
        .map_err(message)?;
    let mut rows = stmt.query([]).map_err(message)?;
    while let Some(row) = rows.next().map_err(message)? {
        for i in 0..2 {
            let value = row.get_ref(i).map_err(message)?;
            if value == rusqlite::types::ValueRef::Null {
                hash.update([0]);
            } else {
                hash.update([1]);
                feed(&mut hash, value.as_bytes().map_err(message)?);
            }
        }
    }
    Ok(format!("{:x}", hash.finalize()))
}

fn verify_keys(conn: &Connection) -> Result<()> {
    let mut stmt = conn
        .prepare(
            "SELECT content,preview,html_content,ocr_text FROM clipboard_history
            WHERE NOT dc_search_visible(tags,content,preview,html_content,ocr_text)
            UNION ALL SELECT encrypted_rule,NULL,NULL,NULL FROM privacy_rules",
        )
        .map_err(message)?;
    let mut rows = stmt.query([]).map_err(message)?;
    while let Some(row) = rows.next().map_err(message)? {
        for i in 0..4 {
            if let rusqlite::types::ValueRef::Text(value) = row.get_ref(i).map_err(message)? {
                let cipher = std::str::from_utf8(value).map_err(message)?;
                if encryption::has_ciphertext_envelope(cipher) {
                    let _clear=Zeroizing::new(encryption::decrypt_value(cipher)
                        .ok_or("ProfileKeyUnavailable: unlock the original account key store before upgrading")?);
                }
            }
        }
    }
    Ok(())
}

fn private_dir(path: &Path) -> io::Result<()> {
    let dir = fs::DirBuilder::new();
    #[cfg(unix)]
    let mut dir = dir;
    #[cfg(unix)]
    {
        use std::os::unix::fs::DirBuilderExt;
        dir.mode(0o700);
    }
    dir.create(path)
}

#[derive(Serialize, Deserialize, Debug, PartialEq, Eq)]
#[serde(deny_unknown_fields)]
struct Tree {
    bytes: u64,
    files: u64,
    sha256: String,
}
struct Scan {
    bytes: u64,
    files: u64,
    hash: Sha256,
    read: bool,
}

impl Scan {
    fn entry(&mut self, path: &Path, depth: u8) -> Result<()> {
        if depth > 48 {
            return Err("profile directory nesting exceeds 48".into());
        }
        let meta = path.symlink_metadata().map_err(message)?;
        #[cfg(windows)]
        let link = {
            use std::os::windows::fs::MetadataExt;
            meta.file_attributes() & 0x400 != 0
        };
        #[cfg(not(windows))]
        let link = meta.is_symlink();
        if link || (!meta.is_dir() && !meta.is_file()) {
            return Err("profile migration requires ordinary files and directories".into());
        }
        feed(
            &mut self.hash,
            path.file_name()
                .ok_or("invalid profile path")?
                .as_encoded_bytes(),
        );
        if meta.is_dir() {
            self.hash.update([1]);
            let mut paths = fs::read_dir(path)
                .map_err(message)?
                .map(|e| e.map(|x| x.path()))
                .collect::<io::Result<Vec<_>>>()
                .map_err(message)?;
            paths.sort_unstable();
            for entry in paths {
                self.entry(&entry, depth + 1)?;
            }
            self.hash.update([2]);
        } else {
            self.hash.update([0]);
            self.bytes = self
                .bytes
                .checked_add(meta.len())
                .ok_or("profile size overflow")?;
            self.files += 1;
            self.hash.update(meta.len().to_le_bytes());
            if self.read {
                let mut input = local_file::open_regular_nofollow(path).map_err(message)?;
                let mut content = Sha256::new();
                if io::copy(&mut input, &mut content).map_err(message)? != meta.len() {
                    return Err("file changed during profile upgrade".into());
                }
                self.hash.update(content.finalize());
            }
        }
        Ok(())
    }
}

fn scan(dir: &Path, database: Option<&str>, read: bool) -> Result<Tree> {
    let mut scan = Scan {
        bytes: 0,
        files: 0,
        hash: Sha256::new(),
        read,
    };
    for name in DATA.into_iter().chain(database) {
        let path = dir.join(name);
        match path.symlink_metadata() {
            Ok(_) => scan.entry(&path, 0)?,
            Err(e) if e.kind() == io::ErrorKind::NotFound && Some(name) != database => (),
            Err(e) => return Err(message(e)),
        }
    }
    Ok(Tree {
        bytes: scan.bytes,
        files: scan.files,
        sha256: format!("{:x}", scan.hash.finalize()),
    })
}

fn copy_resources(from: &Path, to: &Path) -> Result<()> {
    for name in DATA {
        let src = from.join(name);
        if src.try_exists().map_err(message)? {
            if name == "profile-id" {
                profile_migration::copy_file_new(&src, &to.join(name)).map_err(message)?;
            } else {
                profile_migration::copy_dir_recursive(&src, &to.join(name)).map_err(message)?;
            }
        }
    }
    Ok(())
}

fn checked_database(path: &Path) -> Result<Connection> {
    let db = readonly(path)?;
    let result: String = db
        .query_row("PRAGMA quick_check", [], |r| r.get(0))
        .map_err(message)?;
    if result != "ok" {
        return Err("snapshot failed SQLite verification".into());
    }
    Ok(db)
}

fn require_space(dir: &Path, bytes: u64) -> Result<()> {
    if fs4::available_space(dir).map_err(message)? < bytes.saturating_add(8 * 1024 * 1024) {
        return Err(
            "ProfileUpgradeNeedsSpace: free space for a verified local recovery copy".into(),
        );
    }
    Ok(())
}

pub(super) struct Checkpoint {
    manifest: Manifest,
    directory: PathBuf,
}

pub(super) fn before_migration(conn: &Connection, version: i32) -> Result<Option<Checkpoint>> {
    if version != SHARED {
        return Ok(None);
    }
    let Some(name) = conn.path().filter(|v| !v.is_empty()) else {
        return Ok(None);
    };
    let path = Path::new(name);
    let source = path.parent().ok_or("missing profile location")?;
    let database = match path.file_name().and_then(|s| s.to_str()) {
        Some("clipboard.db") => "clipboard.db",
        Some("history.sqlite3") => "history.sqlite3",
        // A standalone --database override need not own its parent directory.
        _ => return Ok(None),
    };
    if conn.is_autocommit() {
        return Err("profile recovery requires a write reservation".into());
    }
    let profile = summary(conn)?;
    let preferences = settings(conn)?;
    verify_keys(conn)?;
    let required = scan(source, None, false)?.bytes;
    let db_size = conn
        .query_row(
            "SELECT page_count*page_size FROM pragma_page_count,pragma_page_size",
            [],
            |r| r.get::<_, i64>(0),
        )
        .map_err(message)?;
    require_space(
        source,
        required.saturating_add(db_size.try_into().map_err(message)?),
    )?;
    let id = uuid::Uuid::new_v4();
    let stage = source.join(format!(".dzc-incomplete-{id}"));
    let directory = source.join(format!("{PREFIX}{id}"));
    private_dir(&stage).map_err(message)?;
    let snapshot = (|| {
        let control = readonly(path)?;
        let db = stage.join(database);
        control
            .execute(
                "VACUUM main INTO ?1",
                [db.to_str().ok_or("invalid database path")?],
            )
            .map_err(message)?;
        drop(control);
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            fs::set_permissions(&db, fs::Permissions::from_mode(0o600)).map_err(message)?;
        }
        fs::OpenOptions::new()
            .write(true)
            .open(&db)
            .and_then(|f| f.sync_all())
            .map_err(message)?;
        let check = checked_database(&db)?;
        if summary(&check)? != profile || settings(&check)? != preferences {
            return Err("recovery copy does not match history or preferences".into());
        }
        drop(check);
        copy_resources(source, &stage)?;
        if scan(&stage, None, true)? != scan(source, None, true)? {
            return Err("profile resources changed while making the recovery copy".into());
        }
        let manifest = Manifest {
            database: database.into(),
            profile,
            created_ms: chrono::Utc::now().timestamp_millis(),
            settings: preferences,
            contents: scan(&stage, Some(database), true)?,
        };
        local_file::write_new(
            &stage.join(RECEIPT),
            &serde_json::to_vec_pretty(&manifest).map_err(message)?,
        )
        .map_err(message)?;
        fs::rename(&stage, &directory).map_err(message)?;
        #[cfg(unix)]
        fs::File::open(source)
            .and_then(|f| f.sync_all())
            .map_err(message)?;
        Ok(Checkpoint {
            manifest,
            directory,
        })
    })();
    if snapshot.is_err() {
        let _ = fs::remove_dir_all(stage);
    }
    snapshot.map(Some)
}

impl Checkpoint {
    pub(super) fn confirm(self, conn: &Connection) -> Result<()> {
        let mut actual = summary(conn)?;
        if actual.version != migrations::SUPPORTED_SCHEMA_VERSION {
            return Err("profile migration did not reach the expected version".into());
        }
        actual.version = self.manifest.profile.version;
        if actual != self.manifest.profile
            || settings(conn)? != self.manifest.settings
            || !self.directory.is_dir()
        {
            return Err("profile changed during migration, canceling the upgrade".into());
        }
        Ok(())
    }
}

fn receipt(dir: &Path) -> Result<Manifest> {
    let directory = dir
        .file_name()
        .and_then(|s| s.to_str())
        .ok_or("expected recovery directory")?;
    let id = directory
        .strip_prefix(PREFIX)
        .ok_or("expected recovery directory")?;
    uuid::Uuid::parse_str(id).map_err(message)?;
    if !dir
        .symlink_metadata()
        .map_err(message)?
        .file_type()
        .is_dir()
    {
        return Err("expected local non-link recovery directory".into());
    }
    let bytes = local_file::read_bounded_nofollow(&dir.join(RECEIPT), 4096).map_err(message)?;
    let manifest: Manifest = serde_json::from_slice(&bytes).map_err(message)?;
    if manifest.profile.version != SHARED
        || !matches!(
            manifest.database.as_str(),
            "clipboard.db" | "history.sqlite3"
        )
    {
        return Err("unsupported recovery material".into());
    }
    Ok(manifest)
}

pub fn recovery_copies(profile: &Path) -> Result<Vec<RecoveryInfo>> {
    let mut found = Vec::new();
    for entry in fs::read_dir(profile).map_err(message)? {
        let directory = entry.map_err(message)?.path();
        if !directory
            .file_name()
            .and_then(|s| s.to_str())
            .is_some_and(|n| n.starts_with(PREFIX))
        {
            continue;
        }
        let manifest = receipt(&directory)?;
        found.push(RecoveryInfo {
            directory,
            profile: manifest.profile,
            created_ms: manifest.created_ms,
            bytes: manifest.contents.bytes,
        });
    }
    found.sort_by_key(|info| std::cmp::Reverse(info.created_ms));
    Ok(found)
}

pub fn verify_recovery(directory: &Path) -> Result<ProfileSummary> {
    let manifest = receipt(directory)?;
    if scan(directory, Some(&manifest.database), true)? != manifest.contents {
        return Err("recovery checksum or file set changed".into());
    }
    let db = checked_database(&directory.join(&manifest.database))?;
    if summary(&db)? != manifest.profile || settings(&db)? != manifest.settings {
        return Err("recovery copy has inconsistent history or preferences".into());
    }
    Ok(manifest.profile)
}

/// Recover only into a new directory. No process is stopped and neither the live
/// profile nor its data-path redirect is changed by this command.
pub fn recover_profile_copy(directory: &Path, destination: &Path) -> Result<ProfileSummary> {
    let directory = std::path::absolute(directory).map_err(message)?;
    let expected = verify_recovery(&directory)?;
    let manifest = receipt(&directory)?;
    let destination = std::path::absolute(destination).map_err(message)?;
    let parent = destination
        .parent()
        .ok_or("choose a new directory")?
        .canonicalize()
        .map_err(message)?;
    if destination.try_exists().map_err(message)?
        || parent.starts_with(directory.canonicalize().map_err(message)?)
    {
        return Err("choose a new directory outside the recovery copy".into());
    }
    let target = parent.join(destination.file_name().ok_or("expected directory name")?);
    require_space(&parent, manifest.contents.bytes)?;
    let stage = parent.join(format!(".dzc-restore-{}", uuid::Uuid::new_v4()));
    private_dir(&stage).map_err(message)?;
    let result = (|| {
        let db = stage.join(&manifest.database);
        profile_migration::copy_file_new(&directory.join(&manifest.database), &db)
            .map_err(message)?;
        copy_resources(&directory, &stage)?;
        if scan(&stage, Some(&manifest.database), true)? != manifest.contents {
            return Err("restored files differ from the recovery copy".into());
        }
        // The Darwin helper reopens the exact profile-id/database pair under
        // its private directory. Its device key stays in the same Keychain.
        if manifest.database == "clipboard.db" {
            let original = directory
                .parent()
                .ok_or("missing original profile directory")?;
            if target != original {
                let snapshot = checked_database(&db)?;
                verify_keys(&snapshot)?;
                drop(snapshot);
                profile_migration::retarget_copy(&db, original, &target).map_err(message)?;
            }
        }
        if summary(&checked_database(&db)?)? != expected {
            return Err("restored history does not match original".into());
        }
        if target.try_exists().map_err(message)? {
            return Err("destination already exists".into());
        }
        fs::rename(&stage, target).map_err(message)?;
        Ok(expected)
    })();
    if result.is_err() {
        let _ = fs::remove_dir_all(stage);
    }
    result
}

#[cfg(test)]
mod tests {
    use super::*;
    use rusqlite::params;
    struct Place(PathBuf);
    impl Drop for Place {
        fn drop(&mut self) {
            let _ = fs::remove_dir_all(&self.0);
        }
    }
    fn old() -> (Place, Connection) {
        let root = Place(std::env::temp_dir().join(format!("fixture-{}", uuid::Uuid::new_v4())));
        private_dir(&root.0).unwrap();
        let conn = crate::database::init_db(root.0.join("clipboard.db").to_str().unwrap()).unwrap();
        conn.execute_batch("PRAGMA wal_autocheckpoint=0; DROP TABLE theme_sources; DELETE FROM schema_migrations WHERE version>=25;
            INSERT OR REPLACE INTO settings(key,value) VALUES ('app.hotkey',''), ('app.theme','custom:original'), ('app.custom_themes','[ ]'), ('app.language','en'), ('app.auto_start','false');
            INSERT INTO clipboard_history(id,content_type,content,source_app,timestamp,preview,is_pinned) VALUES(1,'text','test','fixture',1,'test',1);
        ").unwrap();
        let data = encryption::encrypt_value("synthetic protected text").unwrap();
        conn.execute("INSERT INTO clipboard_history(id,content_type,content,source_app,timestamp,preview,tags) VALUES(2,'text',?1,'fixture',2,?1,?2)",params![data,r#"["sensitive"]"#]).unwrap();
        let attachment = root.0.join("attachments");
        private_dir(&attachment).unwrap();
        fs::write(attachment.join("sample.bin"), b"sample").unwrap();
        let dir = root.0.join("emoji_favorites");
        private_dir(&dir).unwrap();
        fs::write(dir.join("example"), b"favorite").unwrap();
        (root, conn)
    }
    #[test]
    fn upgrade_snapshot_restores_the_committed_wal_and_empty_bindings_without_overwrite() {
        let (dir, mut db) = old();
        let before = summary(&db).unwrap();
        assert_eq!(
            (
                before.version,
                before.protected,
                before.records,
                before.pinned
            ),
            (24, 1, 2, 1)
        );
        let preferences = settings(&db).unwrap();
        migrations::run_migrations(&mut db).unwrap();
        assert_eq!(summary(&db).unwrap().version, 25);
        migrations::run_migrations(&mut db).unwrap();
        let copies = recovery_copies(&dir.0).unwrap();
        assert_eq!(copies.len(), 1);
        let backup = &copies[0].directory;
        assert_eq!(verify_recovery(backup).unwrap(), before);
        assert!(recover_profile_copy(backup, &dir.0).is_err());
        let new = dir.0.join("restored");
        assert_eq!(recover_profile_copy(backup, &new).unwrap(), before);
        assert_eq!(
            settings(&readonly(&new.join("clipboard.db")).unwrap()).unwrap(),
            preferences
        );
        assert_eq!(
            fs::read(new.join("attachments/sample.bin")).unwrap(),
            b"sample"
        );
        assert_eq!(
            fs::read(new.join("emoji_favorites/example")).unwrap(),
            b"favorite"
        );
        fs::write(backup.join("attachments/sample.bin"), b"edited").unwrap();
        assert!(verify_recovery(backup).is_err());
        assert_eq!(settings(&db).unwrap(), preferences);
    }
    #[test]
    fn active_writer_unavailable_key_or_rejected_upgrade_cannot_cut_over() {
        let (dir, mut db) = old();
        let mut other = Connection::open(dir.0.join("clipboard.db")).unwrap();
        other.busy_timeout(std::time::Duration::ZERO).unwrap();
        let hold = db
            .transaction_with_behavior(rusqlite::TransactionBehavior::Immediate)
            .unwrap();
        assert!(migrations::run_migrations(&mut other).is_err());
        drop(hold);
        assert!(recovery_copies(&dir.0).unwrap().is_empty());
        let broken = encryption::encrypt_with_key(
            "test",
            || Ok([23; 32]),
            |nonce| {
                nonce.fill(1);
                Ok(())
            },
        )
        .unwrap();
        db.execute("INSERT INTO privacy_rules VALUES('abc',?1,1)", [broken])
            .unwrap();
        assert!(migrations::run_migrations(&mut db)
            .unwrap_err()
            .to_string()
            .contains("ProfileKeyUnavailable"));
        assert_eq!(summary(&db).unwrap().version, 24);
        db.execute_batch("DELETE FROM privacy_rules; CREATE TRIGGER interrupt_upgrade BEFORE INSERT ON schema_migrations WHEN new.version=25 BEGIN SELECT RAISE(ABORT,'stop'); END;").unwrap();
        let profile = summary(&db).unwrap();
        assert!(migrations::run_migrations(&mut db)
            .unwrap_err()
            .to_string()
            .contains("stop"));
        assert_eq!(summary(&db).unwrap(), profile);
        assert_eq!(
            verify_recovery(&recovery_copies(&dir.0).unwrap()[0].directory).unwrap(),
            profile
        );
        assert!(db.prepare("SELECT * FROM theme_sources").is_err());
        assert!(require_space(&dir.0, u64::MAX).is_err());
    }
}
