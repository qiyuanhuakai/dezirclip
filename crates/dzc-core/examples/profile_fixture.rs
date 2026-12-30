//! Test-only operations on a newly reserved synthetic profile. No default
//! database, unrestricted query, shell command or application-data lookup.
use rusqlite::{params, Connection, OpenFlags, OptionalExtension};
use serde_json::{json, Value};
use std::{
    env,
    error::Error,
    fs,
    io::Write,
    path::{Path, PathBuf},
    time::Duration,
};

type Checked<T> = Result<T, Box<dyn Error>>;

fn marker(db: &Path) -> PathBuf {
    db.with_extension("dzc-synthetic")
}
fn initialize(db: &Path) -> Checked<()> {
    if !db.is_absolute()
        || !matches!(
            db.extension().and_then(|s| s.to_str()),
            Some("db" | "sqlite" | "sqlite3")
        )
    {
        return Err("expected an absolute new fixture database path".into());
    }
    let db_file = fs::OpenOptions::new()
        .write(true)
        .create_new(true)
        .open(db)?;
    let mut tag = fs::OpenOptions::new()
        .write(true)
        .create_new(true)
        .open(marker(db))?;
    tag.write_all(
        db.canonicalize()?
            .to_str()
            .ok_or("invalid path")?
            .as_bytes(),
    )?;
    drop(db_file);
    Ok(())
}
fn open(db: &Path, write: bool) -> Checked<Connection> {
    if !db.is_absolute()
        || !db.symlink_metadata()?.is_file()
        || !marker(db).symlink_metadata()?.is_file()
        || fs::read_to_string(marker(db))? != db.canonicalize()?.to_str().ok_or("invalid path")?
    {
        return Err("unreserved fixture profile".into());
    }
    let flags = if write {
        OpenFlags::SQLITE_OPEN_READ_WRITE
    } else {
        OpenFlags::SQLITE_OPEN_READ_ONLY
    };
    let c = Connection::open_with_flags(db, flags | OpenFlags::SQLITE_OPEN_NOFOLLOW)?;
    c.busy_timeout(Duration::from_secs(4))?;
    c.execute_batch("PRAGMA secure_delete=ON;PRAGMA foreign_keys=ON;")?;
    if c.query_row("PRAGMA secure_delete", [], |r| r.get::<_, i64>(0))? != 1 {
        return Err("secure_delete unavailable".into());
    }
    dzc_core::register_fixture_privacy(&c)?;
    Ok(c)
}
fn settings(db: &Connection) -> Checked<Value> {
    let mut q = db.prepare("SELECT key,value FROM settings ORDER BY key")?;
    let mut data = json!({});
    let mut rows = q.query([])?;
    while let Some(row) = rows.next()? {
        let key: String = row.get(0)?;
        if key.starts_with("app.") {
            data[key] = json!(row.get::<_, Option<String>>(1)?);
        }
    }
    Ok(data)
}
fn run(db: &Path, cmd: &str, args: &[String]) -> Checked<()> {
    if cmd == "init" && args.is_empty() {
        return initialize(db);
    }
    let mut c = open(
        db,
        matches!(
            cmd,
            "set" | "order" | "edit" | "mark-sensitive" | "watch-privacy" | "upgrade-metadata"
        ),
    )?;
    let value = match (cmd, args) {
        ("set", pairs) if !pairs.is_empty() && pairs.len() % 2 == 0 => {
            let tx = c.transaction()?;
            for pair in pairs.chunks_exact(2) {
                if !pair[0].starts_with("app.") || pair[0].len() > 120 || pair[1].len() > 1 << 20 {
                    return Err("invalid fixture setting".into());
                }
                tx.execute(
                    "INSERT OR REPLACE INTO settings(key,value) VALUES (?1,?2)",
                    params![pair[0], pair[1]],
                )?;
            }
            tx.commit()?;
            return Ok(());
        }
        ("watch-privacy", []) => {
            c.execute_batch(
                "CREATE TABLE fixture_privacy_transitions (enabled INTEGER NOT NULL);
                 CREATE TRIGGER fixture_record_privacy_toggle
                 AFTER UPDATE OF session_enabled ON privacy_runtime_state
                 WHEN NEW.session_enabled != OLD.session_enabled BEGIN
                     INSERT INTO fixture_privacy_transitions VALUES (NEW.session_enabled);
                 END;",
            )?;
            return Ok(());
        }
        ("privacy", []) => {
            let enabled: bool = c.query_row(
                "SELECT session_enabled FROM privacy_runtime_state WHERE singleton=1",
                [],
                |r| r.get(0),
            )?;
            let mut q =
                c.prepare("SELECT enabled FROM fixture_privacy_transitions ORDER BY rowid")?;
            let sequence = q
                .query_map([], |r| r.get::<_, bool>(0))?
                .collect::<Result<Vec<_>, _>>()?;
            json!([enabled, sequence])
        }
        ("setting", [key]) => c
            .query_row("SELECT value FROM settings WHERE key=?1", [key], |r| {
                r.get::<_, String>(0)
            })
            .optional()?
            .into(),
        ("settings", []) => settings(&c)?,
        ("latest", []) => c.query_row(
            "SELECT id,content FROM clipboard_history ORDER BY timestamp DESC,id DESC LIMIT 1",
            [],
            |r| Ok(json!({"id":r.get::<_,i64>(0)?,"content":r.get::<_,String>(1)?})),
        )?,
        ("count", [id]) => json!(c.query_row(
            "SELECT count(*) FROM clipboard_history WHERE id=?1",
            [id.parse::<i64>()?],
            |r| r.get::<_, i64>(0)
        )?),
        ("retained", [text]) => {
            let n: i64 = c.query_row(
                "SELECT count(*) FROM clipboard_history WHERE content=?1",
                [text],
                |row| row.get(0),
            )?;
            let state: String = c.query_row("PRAGMA integrity_check", [], |row| row.get(0))?;
            if n != 1 || state != "ok" {
                return Err("profile integrity or history changed".into());
            }
            return Ok(());
        }
        ("used-once", [text]) => {
            let n:(i64,i64)=c.query_row("SELECT count(*),coalesce(sum(use_count),0) FROM clipboard_history WHERE content=?1",[text],|r|Ok((r.get(0)?,r.get(1)?)))?;
            if n != (1, 1) {
                return Err("expected one matching entry with exactly one use".into());
            }
            return Ok(());
        }
        ("ocr", []) => {
            let (count,status,text):(i64,Option<String>,Option<String>)=c.query_row(
            "SELECT count(*),min(ocr_status),min(ocr_text) FROM clipboard_history WHERE content_type='image'",[],|r|Ok((r.get(0)?,r.get(1)?,r.get(2)?)))?;
            json!(
                count == 1
                    && status.as_deref() == Some("done")
                    && text
                        .unwrap_or_default()
                        .split_whitespace()
                        .eq(["DESKTOP", "TEST"])
            )
        }
        ("ocr-summary", []) => {
            let all = settings(&c)?;
            let mut q=c.prepare("SELECT ocr_status,count(*),sum(length(COALESCE(ocr_text,''))>0) FROM clipboard_history WHERE content_type='image' GROUP BY ocr_status")?;
            let rows = q
                .query_map([], |r| {
                    Ok((
                        r.get::<_, Option<String>>(0)?,
                        r.get::<_, i64>(1)?,
                        r.get::<_, i64>(2)?,
                    ))
                })?
                .collect::<Result<Vec<_>, _>>()?;
            json!({"persistent":all["app.persistent"],"enabled":all["app.ocr_enabled"],"status_counts":rows})
        }
        ("order", []) => json!(c.execute("UPDATE clipboard_history SET timestamp=id", [])?),
        ("edit", [id, content, preview]) => json!(c.execute(
            "UPDATE clipboard_history SET content=?1,preview=?2 WHERE id=?3",
            params![content, preview, id.parse::<i64>()?]
        )?),
        ("mark-sensitive", [id, tag]) if matches!(tag.as_str(), "密码" | "sensitive") => {
            let id = id.parse::<i64>()?;
            let tx = c.transaction()?;
            if tx.execute(
                "UPDATE clipboard_history SET tags=?1 WHERE id=?2",
                params![json!([tag]).to_string(), id],
            )? != 1
            {
                return Err("missing synthetic entry".into());
            }
            tx.execute(
                "INSERT OR IGNORE INTO entry_tags(entry_id,tag) VALUES(?1,?2)",
                params![id, tag],
            )?;
            tx.commit()?;
            return Ok(());
        }
        // Enrich only these synthetic rows. Using the predecessor CLI for all
        // inserts is essential to keep format 24 intact until the upgrade.
        ("upgrade-metadata", []) => {
            let tx = c.transaction()?;
            let html = tx.execute(
                "UPDATE clipboard_history SET html_content='<strong>保留格式</strong>'
                 WHERE id=2 AND content_type='html' AND content='保留格式'",
                [],
            )?;
            let image = tx.execute(
                "UPDATE clipboard_history SET ocr_text='fixture OCR 原图',ocr_status='done'
                 WHERE id=4 AND content_type='image'",
                [],
            )?;
            if (html, image) != (1, 1) {
                return Err("missing synthetic HTML or image".into());
            }
            tx.commit()?;
            return Ok(());
        }
        ("check-upgrade", [png]) => {
            let count: i64 = c.query_row(
                "SELECT count(*) FROM clipboard_history WHERE
                 (id=1 AND is_pinned=1 AND pinned_order=1) OR
                 (id=2 AND is_pinned=1 AND pinned_order=2 AND content_type='html'
                   AND content='保留格式' AND html_content='<strong>保留格式</strong>') OR
                 (id=3 AND content_type='file' AND content='fixture-file.md') OR
                 (id=4 AND content_type='image' AND content=?1
                   AND ocr_text='fixture OCR 原图' AND ocr_status='done') OR
                 (id=5 AND content='private-never-expose upgrade'
                   AND EXISTS (SELECT 1 FROM entry_tags WHERE entry_id=5 AND tag='sensitive'))",
                [png],
                |row| row.get(0),
            )?;
            if count != 5 {
                return Err("upgrade changed a synthetic entry or its metadata".into());
            }
            let prefs = settings(&c)?;
            for (key, expected) in [
                ("app.update_channel", "preview"),
                ("app.excluded_source_apps", "FixtureBlocked"),
                ("app.privacy_protection", "true"),
                (
                    "app.privacy_protection_custom_rules",
                    "fixture-privacy-match",
                ),
            ] {
                if prefs[key] != expected {
                    return Err(format!("upgrade changed {key}").into());
                }
            }
            return Ok(());
        }
        ("check-restored", [png, original]) => {
            use dzc_core::backup_format::{decrypt_to_json, entries_from_json};
            let archive = db.with_extension("dzc");
            let meta = archive.symlink_metadata()?;
            if !meta.is_file() || meta.len() > 1024 * 1024 {
                return Err("unexpected fixture archive".into());
            }
            let data = decrypt_to_json(&fs::read(archive)?, "sample round trip 05")?;
            let mut items = entries_from_json(&data)?;
            items.sort_by_key(|e| e.id);
            if !items.iter().map(|e| e.id).eq(1..=5)
                || items[0].content != *original
                || items[0].tags != ["migration"]
                || !items[0].is_pinned
                || items[0].pinned_order != 1
                || !items[1].is_pinned
                || items[1].pinned_order != 2
                || items[1].content != "保留格式"
                || items[1].html_content.as_deref() != Some("<strong>保留格式</strong>")
                || items[2].content != "fixture-file.md"
                || items[3].ocr_text.as_deref() != Some("fixture OCR 原图")
                || items[3].content != *png
                || items[4].content != "private-never-expose upgrade"
                || items[4].tags != ["sensitive"]
            {
                return Err("encrypted recovery changed synthetic entries".into());
            }
            return Ok(());
        }
        ("check-import", []) => {
            let (total, matching, orphans): (i64, i64, i64) = c.query_row(
                "SELECT count(*),sum(id in (7,42) AND use_count=17 AND is_pinned=1
                 AND pinned_order=9 AND ocr_text='preserved OCR text' AND ocr_status='done'
                 AND json(content_kinds)='[\"code\",\"url\"]' AND json(tags)='[\"imported\"]'),
                 (SELECT count(*) FROM entry_tags et LEFT JOIN clipboard_history ch ON et.entry_id=ch.id WHERE ch.id IS NULL)
                 FROM clipboard_history",
                [],
                |r| Ok((r.get(0)?,r.get(1)?,r.get(2)?)),
            )?;
            if (total, matching, orphans) != (2, 2, 0) {
                return Err(
                    "restore did not preserve sparse IDs, metadata or tag associations".into(),
                );
            }
            return Ok(());
        }
        ("wallpaper", []) => {
            let folder = db.parent().ok_or("missing parent")?.join("emoji_favorites");
            if !folder.symlink_metadata()?.is_dir() {
                return Err("expected a fixture asset directory".into());
            }
            let image_file = folder.join("fav_ca01.png");
            if !image_file.symlink_metadata()?.is_file() {
                return Err("expected a synthetic wallpaper".into());
            }
            let mut state = 17u32;
            let mut sample = || {
                state = state.wrapping_mul(1664525).wrapping_add(1013904223);
                (state >> 24) as u8
            };
            let pixels = image::RgbImage::from_fn(1024, 1024, |_, _| {
                image::Rgb([192 + (sample() & 63), sample() % 48, 192 + (sample() & 63)])
            });
            pixels.save(image_file)?;
            return Ok(());
        }
        _ => return Err("invalid profile fixture operation or argument count".into()),
    };
    println!("{value}");
    Ok(())
}
fn main() -> Checked<()> {
    let mut args = env::args().skip(1);
    let db = PathBuf::from(args.next().ok_or("missing fixture DB")?);
    let cmd = args.next().ok_or("missing operation")?;
    run(&db, &cmd, &args.collect::<Vec<_>>())
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn requires_new_private_database_and_rolls_back_failed_settings() {
        let root = env::temp_dir().join(format!("dzc-profile-{}", uuid::Uuid::new_v4()));
        fs::create_dir(&root).unwrap();
        let other = root.join("existing.db");
        fs::write(&other, b"untouched").unwrap();
        assert!(initialize(&other).is_err());
        assert!(open(&other, true).is_err());
        let db = root.join("profile.db");
        initialize(&db).unwrap();
        {
            let c = open(&db, true).unwrap();
            c.execute_batch("CREATE TABLE settings(key TEXT PRIMARY KEY,value TEXT NOT NULL)")
                .unwrap();
            run(&db, "set", &["app.test".into(), "original".into()]).unwrap();
            assert!(run(
                &db,
                "set",
                &[
                    "app.test".into(),
                    "other".into(),
                    "bad".into(),
                    "value".into()
                ]
            )
            .is_err());
            assert_eq!(settings(&c).unwrap()["app.test"], "original");
            assert!(!c
                .query_row(
                    "SELECT dc_search_visible('[\"sensitive\"]','private',NULL,NULL,NULL)",
                    [],
                    |r| r.get::<_, bool>(0)
                )
                .unwrap());
            assert_eq!(fs::read(&other).unwrap(), b"untouched");
        }
        fs::remove_dir_all(root).unwrap();
    }
}
