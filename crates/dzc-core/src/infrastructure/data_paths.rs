//! Shared selection of desktop and CLI storage, independent of executable location.
use std::path::{Path, PathBuf};

const DATABASE_NAME: &str = "clipboard.db";
const REDIRECT_NAME: &str = "datapath.txt";

pub fn portable_data_dir(executable_dir: Option<&Path>) -> Option<PathBuf> {
    executable_dir
        .map(|dir| dir.join("data"))
        .filter(|dir| dir.is_dir())
}

pub fn select_data_dir(default_dir: &Path, executable_dir: Option<&Path>) -> PathBuf {
    if let Some(portable) = portable_data_dir(executable_dir) {
        return portable;
    }
    if let Ok(value) = std::fs::read_to_string(default_dir.join(REDIRECT_NAME)) {
        let custom = PathBuf::from(value.trim());
        if !value.trim().is_empty() && custom.is_dir() {
            return custom;
        }
    }
    default_dir.to_path_buf()
}

fn profile_exists(directory: &Path) -> bool {
    directory.join(DATABASE_NAME).exists() || directory.join(REDIRECT_NAME).exists()
}

pub fn cli_database_path(
    default_dir: &Path,
    legacy_dir: &Path,
    executable_dir: Option<&Path>,
) -> PathBuf {
    let base = if !profile_exists(default_dir) && profile_exists(legacy_dir) {
        legacy_dir
    } else {
        default_dir
    };
    select_data_dir(base, executable_dir).join(DATABASE_NAME)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn standalone_then_desktop_keep_the_same_storage_and_redirects() {
        let base = std::env::temp_dir().join(format!(
            "dzc-data-paths-{}-{}",
            std::process::id(),
            uuid::Uuid::new_v4()
        ));
        let current = base.join("current");
        let legacy = base.join("legacy");
        let custom = base.join("custom");
        let binary = base.join("binary");
        for dir in [&current, &legacy, &custom, &binary] {
            std::fs::create_dir_all(dir).unwrap();
        }
        let initial = cli_database_path(&current, &legacy, Some(&binary));
        assert_eq!(
            initial,
            select_data_dir(&current, Some(&binary)).join("clipboard.db")
        );
        std::fs::write(&initial, b"new history").unwrap();
        std::fs::write(legacy.join("clipboard.db"), b"older larger history").unwrap();
        assert_eq!(cli_database_path(&current, &legacy, Some(&binary)), initial);
        std::fs::write(current.join("datapath.txt"), custom.to_str().unwrap()).unwrap();
        assert_eq!(
            cli_database_path(&current, &legacy, Some(&binary)),
            custom.join("clipboard.db")
        );
        assert_eq!(select_data_dir(&current, Some(&binary)), custom);
        std::fs::create_dir_all(binary.join("data")).unwrap();
        assert_eq!(
            cli_database_path(&current, &legacy, Some(&binary)),
            binary.join("data/clipboard.db")
        );
        std::fs::remove_dir_all(base).unwrap();
    }

    #[test]
    fn invalid_redirects_fall_back_and_legacy_redirects_work_before_migration() {
        let base = std::env::temp_dir().join(format!("dzc-data-legacy-{}", uuid::Uuid::new_v4()));
        let current = base.join("current");
        let legacy = base.join("legacy");
        let custom = base.join("custom");
        std::fs::create_dir_all(&legacy).unwrap();
        std::fs::create_dir_all(&custom).unwrap();
        std::fs::write(legacy.join("datapath.txt"), custom.to_str().unwrap()).unwrap();
        assert_eq!(
            cli_database_path(&current, &legacy, None),
            custom.join("clipboard.db")
        );
        std::fs::create_dir_all(&current).unwrap();
        std::fs::write(
            current.join("datapath.txt"),
            base.join("missing").to_str().unwrap(),
        )
        .unwrap();
        assert_eq!(
            cli_database_path(&current, &legacy, None),
            current.join("clipboard.db")
        );
        std::fs::remove_dir_all(base).unwrap();
    }

    #[test]
    fn cli_prefers_even_empty_portable_data_then_current_then_legacy() {
        let base = std::env::temp_dir().join(format!("dzc-cli-paths-{}", uuid::Uuid::new_v4()));
        let current = base.join("current");
        let legacy = base.join("legacy");
        let data = base.join("data");
        for directory in [&current, &legacy] {
            std::fs::create_dir_all(directory).unwrap();
        }
        let legacy_db = legacy.join(DATABASE_NAME);
        std::fs::write(&legacy_db, b"legacy database").unwrap();
        let cli = || cli_database_path(&current, &legacy, Some(&base));
        assert_eq!(cli(), legacy_db);
        let redirect = base.join("自定义");
        std::fs::write(&redirect, b"regular file").unwrap();
        std::fs::write(current.join(REDIRECT_NAME), redirect.to_str().unwrap()).unwrap();
        assert_eq!(cli(), current.join(DATABASE_NAME));
        std::fs::write(current.join(DATABASE_NAME), b"current database").unwrap();
        std::fs::create_dir(&data).unwrap();
        let portable_db = data.join(DATABASE_NAME);
        assert_eq!(cli(), portable_db);
        std::fs::write(&portable_db, b"portable database").unwrap();
        assert_eq!(cli(), portable_db);
        assert_eq!(cli_database_path(&current, &legacy, None), current.join(DATABASE_NAME));
        std::fs::remove_dir_all(base).unwrap();
    }
}
