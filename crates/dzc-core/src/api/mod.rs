//! Business entry points shared by desktop, terminal and automation clients.
mod backup;
mod clipboard;
mod clipboard_payload;
mod desktop_history;
mod error;
mod history;
mod summary;
mod session_history;
pub use session_history::{SessionHistoryStore,SessionHistoryGuard};
pub(crate) mod privacy_session;

pub use crate::domain::models::ClipboardEntry;
pub use crate::privacy::{PrivacyAction, PrivacyDecision, PrivacyEvidence, PrivacyPolicy};
pub use backup::{BackupService, ExportEntry, ImportMode};
pub use clipboard::ClipboardService;
pub use desktop_history::{DesktopHistoryError, DesktopHistoryQuery};
pub use error::{CoreError, CoreErrorCode, CoreResult};
pub use history::{AutomationHistory, HistoryQuery, HistorySearchMode, HistoryService};
pub use summary::{EntrySummary, SearchRequest, SearchResult, SummaryQuery, SummarySearchMode};
pub use privacy_session::{NativeReadLease,CaptureTicket, PrivacyError, PrivacyResult, PrivacySessionCommand,
    PrivacySessionService, PrivacySessionStatus, RuntimeSnapshot, PrivacyAccessIntent,
    PrivacyReadPermit, SensitiveAccess, ManualPersistenceIntent};

pub use crate::infrastructure::repository::profile_upgrade::{
    inspect_profile, profile_needs_upgrade, recover_profile_copy, recovery_copies, verify_recovery, ProfileSummary, RecoveryInfo,
};

/// Storage compatibility version maintained by the authoritative migration code.
pub const DATABASE_SCHEMA_VERSION: i32 = crate::infrastructure::repository::migrations::SUPPORTED_SCHEMA_VERSION;
pub use crate::infrastructure::data_paths::cli_database_path as resolve_database_path;
pub use crate::infrastructure::data_paths::{
    portable_data_dir as portable_desktop_data_dir, select_data_dir as resolve_desktop_data_dir,
    startup_database_path as resolve_startup_database_path,
};

pub use crate::infrastructure::repository::{
    sensitive_tags::SensitiveTagDeletion as TagDeletionReport, tag_batch::TagEntrySelection,
    tag_page::TagItemsPage,
};

pub use crate::capture::{CaptureEngine, CaptureStore, EventSink};

mod capture_store;
mod settings;
pub use settings::{AutomaticUpdatePreference, QuickPastePresentation, QuickSettings, SurfaceAppearancePreferences, UpdateAttemptChannel};
mod desktop_startup;
pub use desktop_startup::{DesktopStartupPreferences, DEFAULT_MAIN_HOTKEY, DEFAULT_QUICK_PASTE_HOTKEY};
mod startup;
pub use startup::probe_startup_disable_webview_gpu;
mod themes;
pub use themes::{ThemeImportOutcome, ThemeInspection, ThemeRemovalOutcome};
mod queue;
pub use queue::PreparedQueueEntry;
mod privacy_policy;
pub use privacy_policy::{PrivacyPolicyService,PrivacyRuleKind,PrivacyRuleSummary,PrivacyFeedbackAction,PrivacyDecisionReport,PrivacyScanStatus};

pub use crate::infrastructure::repository::profile_migration::MigrationError;
