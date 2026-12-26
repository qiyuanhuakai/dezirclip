use crate::domain::theme::{archive, parse_theme_libraries, ThemePackage, MAX_CUSTOM_THEMES};
use rusqlite::{params, Connection, OptionalExtension, TransactionBehavior};

const LEGACY_LIBRARY_KEY: &str = "app.custom_themes";
const PORTABLE_LIBRARY_KEY: &str = "app.portable_themes";
const NATIVE_LIBRARY_KEY: &str = "app.native_themes";

fn library_key(version: u32) -> &'static str {
    match version {
        1 => LEGACY_LIBRARY_KEY,
        2 => PORTABLE_LIBRARY_KEY,
        _ => NATIVE_LIBRARY_KEY,
    }
}

impl super::clipboard_repo::SqliteClipboardRepository {
    pub(crate) fn custom_themes(&self) -> Result<Vec<ThemePackage>, String> {
        let conn = self.conn.lock().map_err(|error| error.to_string())?;
        load(&conn)
    }
    pub(crate) fn import_theme(
        &self,
        theme: ThemePackage,
        source: Option<&[u8]>,
        epoch: Option<u64>,
    ) -> Result<Vec<ThemePackage>, String> {
        let mut conn = self.conn.lock().map_err(|error| error.to_string())?;
        install(&mut conn, theme, false, source, epoch)
    }

    pub(crate) fn theme_metadata(
        &self,
        id: &str,
    ) -> Result<(ThemePackage, Option<String>), String> {
        let mut conn = self.conn.lock().map_err(|e| e.to_string())?;
        let tx = conn.transaction().map_err(|e| e.to_string())?;
        let theme = load(&tx)?
            .into_iter()
            .find(|v| v.id == id)
            .ok_or("custom theme not found")?;
        let hash: Option<String> = tx
            .query_row(
                "SELECT sha256 FROM theme_sources WHERE theme_id=?1",
                [id],
                |row| row.get(0),
            )
            .optional()
            .map_err(|e| e.to_string())?;
        if theme
            .bundle
            .as_ref()
            .is_some_and(|b| Some(&b.sha256) != hash.as_ref())
        {
            return Err("missing or changed theme archive".into());
        }
        Ok((theme, hash))
    }

    pub(crate) fn theme_source(&self, id: &str) -> Result<(ThemePackage, Option<Vec<u8>>), String> {
        let mut conn = self.conn.lock().map_err(|error| error.to_string())?;
        let tx = conn.transaction().map_err(|e| e.to_string())?;
        let theme = load(&tx)?
            .into_iter()
            .find(|v| v.id == id)
            .ok_or("custom theme not found")?;
        let source: Option<(String, Vec<u8>)> = tx.query_row(
            "SELECT sha256,source FROM theme_sources WHERE theme_id=?1 AND length(source) BETWEEN 1 AND ?2",
            params![id,archive::MAX_ARCHIVE as i64], |row| Ok((row.get(0)?,row.get(1)?))
        ).optional().map_err(|e|e.to_string())?;
        drop(tx);
        drop(conn);
        match source {
            Some((sha, bytes)) => {
                if archive::digest(&bytes) != sha || ThemePackage::parse(&bytes)? != theme {
                    return Err("installed theme original no longer matches catalog".into());
                }
                Ok((theme, Some(bytes)))
            }
            None if theme.bundle.is_some() => Err("missing theme archive".into()),
            None => Ok((theme, None)),
        }
    }

    pub(crate) fn theme_chunk(
        &self,
        id: &str,
        digest: &str,
        offset: usize,
        count: usize,
    ) -> Result<Vec<u8>, String> {
        if !crate::domain::theme::valid_theme_id(id)
            || offset >= archive::MAX_ARCHIVE
            || digest.len() != 64
            || !digest.bytes().all(|c| c.is_ascii_hexdigit())
            || !(1..=128 * 1024).contains(&count)
        {
            return Err("invalid theme range".into());
        }
        let conn = self.conn.lock().map_err(|e| e.to_string())?;
        conn.query_row(
            "SELECT substr(source,?3+1,?4) FROM theme_sources
             WHERE theme_id=?1 AND sha256=?2 AND length(source)>?3 AND length(source)<=?5",
            params![
                id,
                digest,
                offset as i64,
                count as i64,
                archive::MAX_ARCHIVE as i64
            ],
            |row| row.get(0),
        )
        .optional()
        .map_err(|e| e.to_string())?
        .ok_or_else(|| "custom theme not found".into())
    }
    pub(crate) fn remove_theme(
        &self,
        id: &str,
        epoch: Option<u64>,
    ) -> Result<(Vec<ThemePackage>, bool), String> {
        let mut conn = self.conn.lock().map_err(|error| error.to_string())?;
        remove_checked(&mut conn, id, epoch)
    }
}

pub fn load(conn: &Connection) -> Result<Vec<ThemePackage>, String> {
    let read = |key| -> Result<Option<String>, String> {
        conn.query_row("SELECT value FROM settings WHERE key=?1", [key], |row| {
            row.get(0)
        })
        .optional()
        .map_err(|error| error.to_string())
    };
    let legacy = read(LEGACY_LIBRARY_KEY)?;
    let portable = read(PORTABLE_LIBRARY_KEY)?;
    let native = read(NATIVE_LIBRARY_KEY)?;
    parse_theme_libraries([legacy.as_deref(), portable.as_deref(), native.as_deref()])
}

fn save(conn: &Connection, themes: &[ThemePackage], version: u32) -> Result<(), String> {
    let entries: Vec<_> = themes
        .iter()
        .filter(|theme| theme.version == version)
        .collect();
    let raw = serde_json::to_string(&entries).map_err(|error| error.to_string())?;
    conn.execute("INSERT INTO settings(key,value) VALUES(?1,?2) ON CONFLICT(key) DO UPDATE SET value=excluded.value", params![library_key(version), raw]).map_err(|error| error.to_string())?;
    Ok(())
}

#[cfg(test)]
fn upsert(
    conn: &mut Connection,
    theme: ThemePackage,
    replace: bool,
) -> Result<Vec<ThemePackage>, String> {
    conn.execute_batch(super::migrations::THEME_SOURCES)
        .map_err(|e| e.to_string())?;
    install(conn, theme, replace, None, None)
}

fn check_epoch(conn: &Connection, epoch: Option<u64>) -> Result<(), String> {
    if let Some(expected) = epoch {
        let state = crate::api::privacy_session::snapshot_with_conn(
            conn,
            chrono::Utc::now().timestamp_millis(),
        )
        .map_err(|e| e.to_string())?;
        if state.privacy_epoch != expected {
            return Err("PrivacyEpochChanged".into());
        }
    }
    Ok(())
}

fn install(
    conn: &mut Connection,
    mut theme: ThemePackage,
    replace: bool,
    source: Option<&[u8]>,
    epoch: Option<u64>,
) -> Result<Vec<ThemePackage>, String> {
    theme.validate()?;
    if source.is_none() && theme.bundle.is_some() {
        return Err("install a package with its verified original".into());
    }
    let id = theme.id.clone();
    let transaction = conn
        .transaction_with_behavior(TransactionBehavior::Immediate)
        .map_err(|error| error.to_string())?;
    check_epoch(&transaction, epoch)?;
    let mut themes = load(&transaction)?;
    let version = theme.version;
    let previous_version = if let Some(index) = themes.iter().position(|item| item.id == theme.id) {
        if !replace {
            return Err("a theme with this id already exists; edit its id before importing".into());
        }
        let previous_version = themes[index].version;
        themes[index] = theme;
        Some(previous_version)
    } else {
        if themes.len() >= MAX_CUSTOM_THEMES {
            return Err("at most 32 custom themes can be saved".into());
        }
        themes.push(theme);
        None
    };
    if let Some(previous) = previous_version.filter(|previous| *previous != version) {
        save(&transaction, &themes, previous)?;
    }
    transaction
        .execute("DELETE FROM theme_sources WHERE theme_id=?1", [&id])
        .map_err(|e| e.to_string())?;
    if let Some(bytes) = source {
        transaction
            .execute(
                "INSERT INTO theme_sources(theme_id,sha256,source) VALUES(?1,?2,?3)",
                params![id, archive::digest(bytes), bytes],
            )
            .map_err(|e| e.to_string())?;
    }
    themes.sort_by_key(|theme| theme.version);
    save(&transaction, &themes, version)?;
    transaction.commit().map_err(|error| error.to_string())?;
    Ok(themes)
}

#[cfg(test)]
fn remove(conn: &mut Connection, id: &str) -> Result<(Vec<ThemePackage>, bool), String> {
    remove_checked(conn, id, None)
}

fn remove_checked(
    conn: &mut Connection,
    id: &str,
    epoch: Option<u64>,
) -> Result<(Vec<ThemePackage>, bool), String> {
    let transaction = conn
        .transaction_with_behavior(TransactionBehavior::Immediate)
        .map_err(|error| error.to_string())?;
    check_epoch(&transaction, epoch)?;
    let mut themes = load(&transaction)?;
    let index = themes
        .iter()
        .position(|theme| theme.id == id)
        .ok_or("custom theme not found")?;
    let version = themes.remove(index).version;
    transaction
        .execute("DELETE FROM theme_sources WHERE theme_id=?1", [id])
        .map_err(|e| e.to_string())?;
    let selected: Option<String> = transaction
        .query_row(
            "SELECT value FROM settings WHERE key='app.theme'",
            [],
            |row| row.get(0),
        )
        .optional()
        .map_err(|error| error.to_string())?;
    let active = selected.as_deref() == Some(format!("custom:{id}").as_str());
    transaction
        .execute(
            "DELETE FROM settings WHERE key='app.theme_layout' AND value=?1",
            [format!("custom:{id}")],
        )
        .map_err(|e| e.to_string())?;
    if active {
        transaction
            .execute("UPDATE settings SET value='mica' WHERE key='app.theme'", [])
            .map_err(|error| error.to_string())?;
    }
    save(&transaction, &themes, version)?;
    transaction.commit().map_err(|error| error.to_string())?;
    Ok((themes, active))
}

#[cfg(test)]
mod tests {
    use super::*;
    fn sample() -> ThemePackage {
        ThemePackage {
            format: "dezirclip-theme".into(),
            version: 1,
            id: "sample".into(),
            name: "Sample".into(),
            author: None,
            description: None,
            source: None,
            notices: Vec::new(),
            license: None,
            layout: None,
            bundle: None,
            base: "mica".into(),
            css:
                ":root.light-mode{--dc-accent:#123456}.dark-mode .dc-tag-entry{border-radius:12px}"
                    .into(),
            native: None,
            recipe: None,
        }
    }
    #[test]
    fn native_theme_library_is_separate_and_ids_are_unique_across_versions() {
        use crate::domain::theme::{native_builtin_bytes, tests::portable_sample};
        let mut conn = Connection::open_in_memory().unwrap();
        conn.execute_batch("CREATE TABLE settings(key TEXT PRIMARY KEY,value TEXT NOT NULL);")
            .unwrap();
        let legacy = sample();
        let mut portable = portable_sample();
        let native = ThemePackage::parse(native_builtin_bytes("cove").unwrap()).unwrap();
        upsert(&mut conn, legacy.clone(), false).unwrap();
        upsert(&mut conn, portable.clone(), false).unwrap();
        let read = |c: &Connection, key: &str| -> String {
            c.query_row("SELECT value FROM settings WHERE key=?1", [key], |r| {
                r.get(0)
            })
            .unwrap()
        };
        let old = read(&conn, LEGACY_LIBRARY_KEY);
        let previous = read(&conn, PORTABLE_LIBRARY_KEY);
        let expected = vec![legacy.clone(), portable.clone(), native.clone()];
        assert_eq!(upsert(&mut conn, native.clone(), false).unwrap(), expected);
        assert_eq!(load(&conn).unwrap(), expected);
        assert_eq!(read(&conn, LEGACY_LIBRARY_KEY), old);
        assert_eq!(read(&conn, PORTABLE_LIBRARY_KEY), previous);
        portable.id = native.id.clone();
        assert!(upsert(&mut conn, portable.clone(), false).is_err());
        assert_eq!(load(&conn).unwrap(), expected);
        upsert(&mut conn, portable, true).unwrap();
        assert_eq!(read(&conn, NATIVE_LIBRARY_KEY), "[]");
        upsert(&mut conn, native, true).unwrap();
        assert_eq!(load(&conn).unwrap(), expected);
        conn.execute("INSERT INTO settings VALUES('app.theme','cove')", [])
            .unwrap();
        assert!(!remove(&mut conn, "cove").unwrap().1);
        assert_eq!(read(&conn, "app.theme"), "cove");
        assert_eq!(read(&conn, LEGACY_LIBRARY_KEY), old);
        assert_eq!(read(&conn, PORTABLE_LIBRARY_KEY), previous);
    }

    #[test]
    fn portable_import_and_removal_preserve_the_old_reader_bytes() {
        let mut conn = Connection::open_in_memory().unwrap();
        conn.execute_batch("CREATE TABLE settings(key TEXT PRIMARY KEY,value TEXT NOT NULL);")
            .unwrap();
        let legacy = sample();
        let raw = serde_json::to_string_pretty(&vec![legacy.clone()]).unwrap();
        conn.execute(
            "INSERT INTO settings(key,value) VALUES(?1,?2)",
            params![LEGACY_LIBRARY_KEY, &raw],
        )
        .unwrap();
        let mut portable = crate::domain::theme::tests::portable_sample();
        portable.id = legacy.id.clone();
        assert!(
            upsert(&mut conn, portable.clone(), false).is_err(),
            "IDs are unique across both catalogs"
        );
        portable.id = "portable".into();
        let imported = upsert(&mut conn, portable.clone(), false).unwrap();
        assert_eq!(imported, vec![legacy.clone(), portable.clone()]);
        let read_legacy = |conn: &Connection| -> String {
            conn.query_row(
                "SELECT value FROM settings WHERE key=?1",
                [LEGACY_LIBRARY_KEY],
                |row| row.get(0),
            )
            .unwrap()
        };
        assert_eq!(read_legacy(&conn), raw);
        assert_eq!(
            crate::domain::theme::parse_theme_library(Some(&raw)).unwrap(),
            vec![legacy.clone()]
        );
        conn.execute(
            "INSERT INTO settings(key,value) VALUES('app.theme','custom:portable')",
            [],
        )
        .unwrap();
        assert_eq!(
            remove(&mut conn, &portable.id).unwrap(),
            (vec![legacy], true)
        );
        let selected: String = conn
            .query_row(
                "SELECT value FROM settings WHERE key='app.theme'",
                [],
                |row| row.get(0),
            )
            .unwrap();
        assert_eq!(selected, "mica");
        assert_eq!(read_legacy(&conn), raw);
    }

    #[test]
    fn limits_and_failed_save_preserve_the_library_and_active_selection() {
        let mut conn = Connection::open_in_memory().unwrap();
        conn.execute_batch("CREATE TABLE settings(key TEXT PRIMARY KEY,value TEXT NOT NULL);")
            .unwrap();
        for index in 0..MAX_CUSTOM_THEMES {
            let mut theme = sample();
            theme.id = format!("sample-{index}");
            upsert(&mut conn, theme, false).unwrap();
        }
        let original = load(&conn).unwrap();
        assert!(upsert(&mut conn, sample(), false).is_err());
        assert_eq!(load(&conn).unwrap(), original);
        conn.execute(
            "INSERT INTO settings VALUES('app.theme','custom:sample-0')",
            [],
        )
        .unwrap();
        conn.execute_batch("CREATE TRIGGER fail_catalog BEFORE UPDATE ON settings WHEN NEW.key='app.custom_themes' BEGIN SELECT RAISE(ABORT,'fixture failure');END;").unwrap();
        assert!(remove(&mut conn, "sample-0").is_err());
        assert_eq!(load(&conn).unwrap(), original);
        assert_eq!(
            conn.query_row(
                "SELECT value FROM settings WHERE key='app.theme'",
                [],
                |row| row.get::<_, String>(0)
            )
            .unwrap(),
            "custom:sample-0"
        );
    }
    #[test]
    fn import_conflict_is_atomic_and_removing_active_theme_falls_back() {
        let mut conn = Connection::open_in_memory().unwrap();
        conn.execute_batch("CREATE TABLE settings(key TEXT PRIMARY KEY,value TEXT NOT NULL);")
            .unwrap();
        let original = upsert(&mut conn, sample(), false).unwrap();
        let mut changed = sample();
        changed.name = "Changed".into();
        assert!(upsert(&mut conn, changed.clone(), false).is_err());
        assert_eq!(load(&conn).unwrap(), original);
        let mut invalid = sample();
        invalid.id = "external".into();
        invalid.css = ".x{background:url(https://example.invalid/image.png)}".into();
        assert!(upsert(&mut conn, invalid, false).is_err());
        assert_eq!(load(&conn).unwrap(), original);
        assert_eq!(upsert(&mut conn, changed, true).unwrap()[0].name, "Changed");
        conn.execute(
            "INSERT INTO settings VALUES('app.theme','custom:sample')",
            [],
        )
        .unwrap();
        conn.execute("INSERT INTO settings VALUES('app.theme_layout','custom:sample')", []).unwrap();
        let (themes, active) = remove(&mut conn, "sample").unwrap();
        assert_eq!(conn.query_row("SELECT count(*) FROM settings WHERE key='app.theme_layout'",[],|r|r.get::<_,i64>(0)).unwrap(),0);
        assert!(active && themes.is_empty());
        assert_eq!(load(&conn).unwrap(), themes);
        assert_eq!(
            conn.query_row(
                "SELECT value FROM settings WHERE key='app.theme'",
                [],
                |row| row.get::<_, String>(0)
            )
            .unwrap(),
            "mica"
        );
    }
}
