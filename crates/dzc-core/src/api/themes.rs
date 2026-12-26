use super::{CoreError, CoreResult, HistoryService};
use crate::domain::theme::{archive, ThemePackage};
use std::path::Path;

#[derive(Debug, serde::Serialize)]
pub struct ThemeInspection {
    theme: ThemePackage,
    sha256: String,
    #[serde(skip)]
    original: Vec<u8>,
}

impl ThemeInspection {
    pub fn theme(&self) -> &ThemePackage {
        &self.theme
    }
    pub fn sha256(&self) -> &str {
        &self.sha256
    }

    pub fn confirm(self, expected_sha256: Option<&str>) -> CoreResult<ThemePackage> {
        if expected_sha256.is_some_and(|expected| expected != self.sha256) {
            return Err(CoreError::validation("theme file changed after preview"));
        }
        Ok(self.theme)
    }
}

/// The saved theme and complete library produced by one committed import.
#[derive(Debug, Clone, PartialEq)]
pub struct ThemeImportOutcome {
    pub theme: ThemePackage,
    pub themes: Vec<ThemePackage>,
}

/// The complete library and selection change produced by one committed removal.
#[derive(Debug, Clone, PartialEq)]
pub struct ThemeRemovalOutcome {
    pub themes: Vec<ThemePackage>,
    pub active_reset: bool,
}

impl HistoryService {
    pub fn custom_themes(&self) -> CoreResult<Vec<ThemePackage>> {
        self.repository.custom_themes().map_err(CoreError::from)
    }

    pub fn custom_theme_ids(&self) -> CoreResult<Vec<String>> {
        Ok(self
            .custom_themes()?
            .into_iter()
            .map(|theme| theme.id)
            .collect())
    }

    pub fn custom_theme(&self, id: &str) -> CoreResult<ThemePackage> {
        self.custom_themes()?
            .into_iter()
            .find(|theme| theme.id == id)
            .ok_or_else(|| CoreError::validation("custom theme not found"))
    }

    pub fn effective_base_theme(&self, theme: &str) -> String {
        let Some(id) = theme.strip_prefix("custom:") else {
            return crate::domain::theme::native_builtin_base(theme)
                .unwrap_or(theme)
                .to_string();
        };
        self.custom_theme(id)
            .map(|theme| theme.base)
            .unwrap_or_else(|_| "mica".into())
    }

    pub fn import_theme(&self, theme: ThemePackage) -> CoreResult<ThemeImportOutcome> {
        self.install_theme(theme, None, None)
    }

    pub fn import_inspected_theme(
        &self,
        inspection: ThemeInspection,
        expected: Option<&str>,
    ) -> CoreResult<ThemeImportOutcome> {
        self.import_theme_at_epoch(inspection, expected, None)
    }

    pub fn import_theme_at_epoch(
        &self,
        inspection: ThemeInspection,
        expected: Option<&str>,
        epoch: Option<u64>,
    ) -> CoreResult<ThemeImportOutcome> {
        if expected.is_some_and(|sha| sha != inspection.sha256) {
            return Err(CoreError::validation("theme file changed after preview"));
        }
        self.install_theme(inspection.theme, Some(&inspection.original), epoch)
    }

    fn install_theme(
        &self,
        theme: ThemePackage,
        source: Option<&[u8]>,
        epoch: Option<u64>,
    ) -> CoreResult<ThemeImportOutcome> {
        let id = theme.id.clone();
        let themes = self.repository.import_theme(theme, source, epoch)?;
        let theme = themes
            .iter()
            .find(|theme| theme.id == id)
            .cloned()
            .ok_or_else(|| CoreError::validation("saved theme not found"))?;
        Ok(ThemeImportOutcome { theme, themes })
    }

    pub fn inspect_theme_file(path: &Path) -> CoreResult<ThemeInspection> {
        let bytes = crate::filesystem::read_bounded_nofollow(path, archive::MAX_ARCHIVE)
            .map_err(|error| CoreError::validation(error.to_string()))?;
        let theme = ThemePackage::parse(&bytes).map_err(CoreError::validation)?;
        Ok(ThemeInspection {
            theme,
            sha256: archive::digest(&bytes),
            original: bytes,
        })
    }

    pub fn import_theme_file(&self, path: &Path) -> CoreResult<ThemePackage> {
        let inspection = Self::inspect_theme_file(path)?;
        self.import_inspected_theme(inspection, None)
            .map(|outcome| outcome.theme)
    }

    pub fn remove_theme_with_outcome(&self, id: &str) -> CoreResult<ThemeRemovalOutcome> {
        self.remove_theme_at_epoch(id, None)
    }
    pub fn remove_theme_at_epoch(
        &self,
        id: &str,
        epoch: Option<u64>,
    ) -> CoreResult<ThemeRemovalOutcome> {
        let (themes, active_reset) = self.repository.remove_theme(id, epoch)?;
        Ok(ThemeRemovalOutcome {
            themes,
            active_reset,
        })
    }

    pub fn remove_theme(&self, id: &str) -> CoreResult<bool> {
        self.remove_theme_with_outcome(id)
            .map(|outcome| outcome.active_reset)
    }

    pub fn theme_metadata(&self, id: &str) -> CoreResult<(ThemePackage, Option<String>)> {
        self.repository.theme_metadata(id).map_err(CoreError::from)
    }

    pub fn theme_chunk(&self, id: &str, digest: &str, offset: usize) -> CoreResult<Vec<u8>> {
        self.repository
            .theme_chunk(id, digest, offset, 128 * 1024)
            .map_err(CoreError::from)
    }

    pub fn export_theme_file(&self, id: &str, path: &Path) -> CoreResult<()> {
        self.export_theme_source(id, path).map(|_| ())
    }

    /// True when the exact source is available. Older catalogs retain only normalized data.
    pub fn export_theme_source(&self, id: &str, path: &Path) -> CoreResult<bool> {
        self.export_theme_checked(id, path, || Ok(()))
    }

    pub fn export_theme_checked(
        &self,
        id: &str,
        path: &Path,
        before_write: impl FnOnce() -> CoreResult<()>,
    ) -> CoreResult<bool> {
        self.ensure_export_destination(path)?;
        let (theme, source) = self.repository.theme_source(id)?;
        let original = source.is_some();
        let bytes = match source {
            Some(bytes) => bytes,
            None => theme.export_bytes()?,
        };
        before_write()?;
        crate::filesystem::write_new(path, &bytes)
            .map_err(|error| CoreError::validation(error.to_string()))?;
        Ok(original)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sample(id: &str) -> ThemePackage {
        ThemePackage {
            format: "dezirclip-theme".into(),
            version: 1,
            id: id.into(),
            name: " Sample ".into(),
            author: Some(" ".into()),
            description: None,
            source: None,
            notices: Vec::new(),
            license: None,
            layout: None,
            bundle: None,
            base: "retro".into(),
            css: ":root.light-mode{--dc-accent:#123456}".into(),
            native: None,
            recipe: None,
        }
    }

    #[test]
    fn mutation_outcomes_retain_their_complete_committed_library() {
        let history = HistoryService::open(Path::new(":memory:")).unwrap();
        let first = history.import_theme(sample("first")).unwrap();
        assert_eq!(first.theme.name, "Sample");
        assert_eq!(first.theme.author, None);
        assert_eq!(first.themes, vec![first.theme.clone()]);
        assert_eq!(first.themes, history.custom_themes().unwrap());

        let second = history.import_theme(sample("second")).unwrap();
        assert_eq!(
            second.themes,
            vec![first.theme.clone(), second.theme.clone()]
        );
        assert_eq!(second.themes, history.custom_themes().unwrap());
        assert_eq!(history.custom_theme_ids().unwrap(), ["first", "second"]);
        assert_eq!(history.custom_theme("second").unwrap(), second.theme);

        let removed = history.remove_theme_with_outcome("first").unwrap();
        assert!(!removed.active_reset);
        assert_eq!(removed.themes, vec![second.theme.clone()]);
        assert_eq!(removed.themes, history.custom_themes().unwrap());
        assert_eq!(first.themes, vec![first.theme.clone()]);
        assert_eq!(second.themes, vec![first.theme, second.theme]);

        let path =
            std::env::temp_dir().join(format!("dzc-theme-api-{}.json", uuid::Uuid::new_v4()));
        std::fs::write(&path, serde_json::to_vec(&sample("file")).unwrap()).unwrap();
        let imported = history.import_theme_file(&path);
        std::fs::remove_file(&path).unwrap();
        let imported = imported.unwrap();
        assert_eq!(imported.name, "Sample");
        assert_eq!(imported, history.custom_theme("file").unwrap());
    }

    #[test]
    fn failed_mutations_preserve_selection_and_active_removal_commits_fallback() {
        let history = HistoryService::open(Path::new(":memory:")).unwrap();
        let first = history.import_theme(sample("first")).unwrap().theme;
        let second = history.import_theme(sample("second")).unwrap().theme;
        let epoch = history.runtime_snapshot(0).unwrap().privacy_epoch;
        history
            .update_view_setting("app.theme", "custom:first", epoch)
            .unwrap();

        let mut duplicate = sample("first");
        duplicate.name = "Changed".into();
        assert!(history.import_theme(duplicate).is_err());
        let mut invalid = sample("invalid");
        invalid.css = ".x{background:url(https://example.invalid/image.png)}".into();
        assert!(history.import_theme(invalid).is_err());
        assert!(history.remove_theme_with_outcome("missing").is_err());
        assert_eq!(
            history.custom_themes().unwrap(),
            vec![first, second.clone()]
        );
        assert_eq!(
            history
                .desktop_preferences()
                .unwrap()
                .get("app.theme")
                .map(String::as_str),
            Some("custom:first")
        );

        let removed = history.remove_theme_with_outcome("first").unwrap();
        assert!(removed.active_reset);
        assert_eq!(removed.themes, vec![second]);
        assert_eq!(removed.themes, history.custom_themes().unwrap());
        assert_eq!(
            history
                .desktop_preferences()
                .unwrap()
                .get("app.theme")
                .map(String::as_str),
            Some("mica")
        );

        history
            .update_view_setting("app.theme", "custom:second", epoch)
            .unwrap();
        assert!(history.remove_theme("second").unwrap());
        assert!(history.custom_themes().unwrap().is_empty());
    }

    #[test]
    fn confirmation_checks_the_selected_file_bytes_without_mutating_the_catalog() {
        struct ThemeFile(std::path::PathBuf);
        impl Drop for ThemeFile {
            fn drop(&mut self) {
                let _ = std::fs::remove_file(&self.0);
            }
        }
        let file = ThemeFile(
            std::env::temp_dir().join(format!("dzc-theme-{}.json", uuid::Uuid::new_v4())),
        );
        let path = &file.0;
        let history = HistoryService::open(Path::new(":memory:")).unwrap();
        let mut original = sample("source");
        original.validate().unwrap();
        let bytes = original.export_bytes().unwrap();
        std::fs::write(path, &bytes).unwrap();
        let preview = HistoryService::inspect_theme_file(path).unwrap();
        let digest = preview.sha256.clone();
        assert_eq!(preview.theme, original);
        assert!(history.custom_themes().unwrap().is_empty());

        std::fs::write(path, sample("changed").export_bytes().unwrap()).unwrap();
        assert!(HistoryService::inspect_theme_file(path)
            .unwrap()
            .confirm(Some(&digest))
            .is_err());
        assert!(history.custom_themes().unwrap().is_empty());
        std::fs::write(path, &bytes).unwrap();
        let theme = HistoryService::inspect_theme_file(path)
            .unwrap()
            .confirm(Some(&digest))
            .unwrap();
        history.import_theme(theme).unwrap();
        assert_eq!(std::fs::read(path).unwrap(), bytes);
        assert_eq!(history.custom_themes().unwrap(), vec![original]);
    }

    #[test]
    fn originals_survive_restart_and_failed_installs_and_share_the_removal_transaction() {
        struct Fixture(std::path::PathBuf);
        impl Drop for Fixture {
            fn drop(&mut self) {
                let _ = std::fs::remove_dir_all(&self.0);
            }
        }
        let dir =
            Fixture(std::env::temp_dir().join(format!("dzc-originals-{}", uuid::Uuid::new_v4())));
        std::fs::create_dir(&dir.0).unwrap();
        let db = dir.0.join("clipboard.db");
        let mut css = vec![0xef, 0xbb, 0xbf];
        css.extend(sample("source").export_bytes().unwrap());
        css.extend(b"\n\n   ");
        for bytes in [
            css,
            archive::pack(archive::iris_project(), archive::PORTABLE, true).unwrap(),
            archive::pack(archive::iris_project(), archive::APPLICATION, false).unwrap(),
        ] {
            let path = dir.0.join("test.theme");
            std::fs::write(&path, &bytes).unwrap();
            let service = HistoryService::open(&db).unwrap();
            let digest = archive::digest(&bytes);
            let inspection = HistoryService::inspect_theme_file(&path).unwrap();
            assert!(service
                .import_inspected_theme(inspection, Some("stale"))
                .is_err());
            assert!(service.custom_themes().unwrap().is_empty());
            let imported = service.import_theme_file(&path).unwrap();
            assert!(service.import_theme_file(&path).is_err());
            let id = &imported.id;
            let foreign = archive::digest(b"earlier incarnation");
            assert!(service.theme_chunk(id, &foreign, 0).is_err());
            assert!(service.theme_chunk(id, &digest, bytes.len()).is_err());
            assert_eq!(service.theme_chunk(id, &digest, 0).unwrap(), bytes);
            drop(service);
            let service = HistoryService::open(&db).unwrap();
            std::fs::remove_file(&path).unwrap();
            assert!(service.export_theme_source(id, &path).unwrap());
            assert_eq!(std::fs::read(&path).unwrap(), bytes);
            assert!(service.export_theme_source(id, &path).is_err());
            assert_eq!(service.custom_theme(id).unwrap(), imported);
            let guard = rusqlite::Connection::open(&db).unwrap();
            guard.execute_batch("CREATE TRIGGER reject_theme_delete BEFORE DELETE ON theme_sources BEGIN SELECT RAISE(ABORT,'stop'); END;").unwrap();
            assert!(service.remove_theme(id).is_err());
            assert_eq!(service.custom_theme(id).unwrap(), imported);
            guard
                .execute_batch("DROP TRIGGER reject_theme_delete")
                .unwrap();
            service.remove_theme(id).unwrap();
            assert!(service.theme_chunk(id, &digest, 0).is_err());
            guard.execute_batch("CREATE TRIGGER interrupt_catalog BEFORE UPDATE ON settings BEGIN SELECT RAISE(ABORT,'stop'); END;").unwrap();
            assert!(service.import_theme_file(&path).is_err());
            assert!(service.theme_chunk(id, &digest, 0).is_err());
            assert!(service.custom_themes().unwrap().is_empty());
            guard
                .execute_batch("DROP TRIGGER interrupt_catalog")
                .unwrap();
        }
    }

    #[test]
    fn effective_base_theme_preserves_passthrough_and_damaged_library_fallback() {
        let history = HistoryService::open(Path::new(":memory:")).unwrap();
        assert_eq!(history.effective_base_theme("mica"), "mica");
        assert_eq!(history.effective_base_theme("unknown"), "unknown");
        assert_eq!(history.effective_base_theme("cove"), "acrylic");
        assert_eq!(history.effective_base_theme("folio"), "retro");
        assert_eq!(history.effective_base_theme("custom:missing"), "mica");
        history.import_theme(sample("sample")).unwrap();
        assert_eq!(history.effective_base_theme("custom:sample"), "retro");

        let epoch = history.runtime_snapshot(0).unwrap().privacy_epoch;
        history
            .repository
            .set_setting_at_epoch("app.custom_themes", "invalid JSON", epoch)
            .unwrap();
        assert!(history.custom_themes().is_err());
        assert_eq!(history.effective_base_theme("custom:sample"), "mica");
        assert_eq!(history.effective_base_theme("retro"), "retro");
    }
}
