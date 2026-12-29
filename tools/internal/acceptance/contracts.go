package acceptance

// These tests cross process or authority boundaries. A renamed, skipped or
// accidentally empty suite must not count as successful source acceptance.
var controllerCases = map[string][]string{
	"desktop/quickpaste": {
		"TestQuickPasteDropsAbandonedPrefetchAtNextDisplay",
		"TestQuickPasteLatePageCannotChangeReplacementDisplay",
		"TestQuickPasteDelayedEventCannotRewindAcceptedPage",
	},
	"desktop/ocr": {
		"TestOCRPreviewCancelsOnCollapseAndRejectsAnotherRow",
		"TestOCRRecognizeAndCopyUseHostWithoutAnOpenPreview",
	},
	"desktop/backuprestore": {
		"TestRestoreKeepsOriginalFileAndAuthority",
	},
	"desktop/clitools": {
		"TestPackageToolsRetriesStatusWithoutRepeatingRegistration",
		"TestPackageToolsChecksUncertainWritesAndConflicts",
	},
	"desktop/defaultapps": {
		"TestDefaultApplicationsRetireAndRetryCatalogReads",
		"TestDefaultApplicationsProjectChoicesWithoutRenderer",
	},
	"desktop/profilemove": {
		"TestRejectsReadAndConfirmationFromPreviousHostAtSameEpoch",
		"TestCommittedMoveSurvivesSessionRetirementAndRetriesOnlyRestart",
	},
	"desktop/updater": {
		"TestConsentMustBelongToTheCurrentPromptAndCandidate",
	},
	"desktop/emojifavorites": {
		"TestMutationRetiresAnOlderReadAndPreservesImportOrder",
		"TestFavoritesRejectResultsAfterHostSwitchAtTheSameEpoch",
	},
	"desktop/privacyrules": {
		"TestRuleRemovalBindsOriginalHostEpochAndView",
		"TestRuleListDiscardsRetiredRead",
	},
	"desktop/pastequeue": {
		"TestQueueEventsRetireReadsAndGateClearing",
		"TestQueueDropsPreviousHostReceiptsAtTheSameEpoch",
	},
	"desktop/screencapture": {
		"TestCaptureAuthorityRejectsReplacementHostAtSameEpoch",
		"TestScreenBeginRetriesOnlyExplicitBusy",
		"TestSelectionRejectsFrameAndDeliveryFromCanceledAttempt",
		"TestRegionShortcutQueuesOnceUnderTheCompletedCaptureAuthority",
		"TestCaptureCapabilitiesRequireAcquisitionAndDelivery",
		"TestSettingsCaptureIgnoresRetiredOrForeignReceipts",
	},
	"desktop/privacysession": {
		"TestSessionChangeDoesNotReleaseReplacementPresentation",
	},
	"desktop/privacyfeedback": {
		"TestPrivacyFeedbackBindsOriginalDecisionAndAuthority",
	},
	"desktop/privacytexts": {
		"TestCloseQueuesLatestPrivacyTextAgainstPriorReceipt",
		"TestPrivacyDraftRetainsOriginalValueAndScope",
	},
	"desktop/tagbatch": {
		"TestConfirmationBindsSelectedQueryAndCurrentOwner",
	},
	"desktop/tagedit": {
		"TestCatalogFormKeepsOriginalHostAndSelection",
		"TestCatalogFormSelectsDuplicateWithoutWriting",
		"TestEntryTagFormRejectsConflictsAndWritesOnlyTheBoundEntry",
	},
	"desktop/taglibrary": {
		"TestTagCatalogRejectsRetiredReadsAndPreservesUnchangedSnapshot",
	},
	"desktop/qrpreview": {
		"TestQRControllerBindsCopyAndRequiresReopenAfterChange",
		"TestQRControllerDropsPreviewAfterClose",
	},
	"desktop/entryedit": {
		"TestClosingEntryEditorRejectsQueuedProtectedRead",
		"TestEntryEditorConflictKeepsConfirmedDraft",
		"TestEntryEditorAdditionPreservesOriginalTagAndIgnoresLateSave",
	},
	"desktop/disclosure": {
		"TestRevealRejectsLateRequestAndReplacementAuthority",
		"TestBatchKeepsOnlyCurrentReadyBodiesAfterDeletion",
	},
	"desktop/filetransfer": {
		"TestDropKeepsOriginalPathsAndNeverRepeatsUnknownDelivery",
	},
	"desktop/texttransform": {
		"TestTransformCopyKeepsRevealAuthorityUntilTheOffer",
	},
	"desktop/history": {
		"TestHistoryIgnoresLateRevisionAfterAnIndependentPage",
		"TestHistoryFencesRowsAcrossPresentationAndPrivacyChanges",
		"TestHistoryRangeDoesNotMixRevisions",
		"TestHistoryKeepsNoRowsAcrossUnknownRevisions",
		"TestHistoryRequestBelongsToOneModel",
		"TestHistoryRowsDoNotExposeMutableStorage",
		"TestPinUpdatesVisibleRowsWithoutDiscardingTheLoadedRange",
		"TestHistoryActionRejectsRetiredReferencesAndUndispatchedWork",
		"TestHistoryActionCopyFallbackRequiresAnExplicitMissingTarget",
		"TestHistoryConfirmedDeleteRechecksTheOriginalGrant",
	},
	"cmd/dzc-desktop": {
		"TestNativeHistoryReflowsWithoutBlankingUnchangedCards",
		"TestNativeSupersededReadCannotFinishReplacement",
		"TestNativeHistoryReadFinishesBehindSettings",
		"TestNativeCoveredHistoryDefersReadsUntilPanelCloses/settings",
		"TestNativeCoveredHistoryDefersReadsUntilPanelCloses/emoji",
		"TestNativeTagBatchIncludesUnloadedMatchesAndPreservesExclusions",
		"TestNativeTagFormsCloseAfterHostReplacementAtTheSameEpoch",
		"TestNativeBackupFormatsAndReplaceConfirmation",
		"TestNativeEmojiSwitchKeepsPanelAndHistory",
		"TestNativePrivacyRuleConfirmationStaysInItsCard",
		"TestNativePrivacyRulesShortcutRevealsTheManager",
		"TestNativePrivacyFeedbackWaitsForTheHostDecision",
		"TestNativePrivacyExclusionDraftSurvivesSettingsCloseWhileBusy",
		"TestNativeCustomPrivacyPatternsUseAnInlineAutosaveDraft",
		"TestCaptureReplyBelongsToRequest",
		"TestProfileMoveSendsTheConfirmedHostToTheResident",
		"TestResidentInstallRequiresTheConfirmedVersionChannelAndArtifact",
		"TestNativeClipboardSettingsKeepSequentialControlsTogether",
		"TestWinVStatusRepaintsTheOpenClipboardSettings",
	},
}
var serviceCases = map[string][]string{
	"cmd/dzc-desktop": {
		"TestNativeLibraryWithService",
		"TestNativeLibraryWithService/owned_queue_clear",
		"TestNativeLibraryWithService/archive_round_trip",
		"TestBundledUpdateChannels",
		"TestDesktopServiceShutdown",
	},
}
