//! Creates synthetic database inputs for the distribution tests.
//! Never open a database already present at the supplied path.
use std::{env, error::Error, fs::OpenOptions, path::PathBuf};

fn main() -> Result<(), Box<dyn Error>> {
    let mut args = env::args_os().skip(1);
    let kind = args.next().ok_or("expected fixture kind")?;
    let path = PathBuf::from(args.next().ok_or("expected new fixture path")?);
    if kind != "future" || args.next().is_some() {
        return Err("usage: history_fixture future NEW_FILE".into());
    }
    OpenOptions::new()
        .create_new(true)
        .write(true)
        .open(&path)?;
    let con =
        rusqlite::Connection::open_with_flags(path, rusqlite::OpenFlags::SQLITE_OPEN_READ_WRITE)?;
    con.execute_batch(
        "PRAGMA page_size=1024;
        BEGIN;
        CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY);
        INSERT INTO schema_migrations VALUES(99);
        CREATE TABLE preserved(content TEXT);
        INSERT INTO preserved VALUES('preserve future history');
        COMMIT;",
    )?;
    Ok(())
}
