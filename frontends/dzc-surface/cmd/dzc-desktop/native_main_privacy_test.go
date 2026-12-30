package main

import (
	"context"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/privacyfeedback"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
)

func TestNativePrivacyRuleConfirmationStaysInItsCard(t *testing.T) {
	source := "Example Editor"
	const id = "a032005c-test"
	n := nativeMain{
		preferences: map[string]string{"app.language": "en"},
	}
	seedPrivacyRules(t, &n, protocol.PolicyRuleValue{Id: id, Kind: "ignore_source", SourceApp: &source, CreatedAtMs: 1795040000000},
		protocol.PolicyRuleValue{Id: "ae82023b-test", Kind: "exact_exception", SourceApp: &source})
	view := ui.NewTester(func() { n.drawPrivacyRules(ui.Current()) }, 900, 600)
	removeLabel := n.text("privacy_rule_remove")
	firstHeader := source + " · " + n.text("privacy_rule_ignore_source")
	secondHeader := source + " · " + n.text("privacy_rule_exact_exception")
	if _, found := view.Find(removeLabel); found || view.HasText(n.text("privacy_rule_scope_ignore_source")) {
		t.Fatal("a fresh rule card should only show a summary")
	}
	if err := view.Click(firstHeader); err != nil {
		t.Fatal(err)
	}
	if _, found := view.Find(n.text("privacy_rule_revoke_exception")); found {
		t.Fatal("opening a source rule expanded a different rule")
	}
	if err := view.Click(secondHeader); err != nil {
		t.Fatal(err)
	}
	first, firstOK := view.Find(removeLabel)
	second, secondOK := view.Find(n.text("privacy_rule_revoke_exception"))
	if !firstOK || !secondOK || first.X+first.W > second.X {
		t.Fatalf("side-by-side rule actions overlap: first=%+v second=%+v", first, second)
	}
	if err := view.Click(removeLabel); err != nil {
		t.Fatal(err)
	}
	if n.privacyRules.View().Confirmation != id || n.privacyDialog != nil {
		t.Fatal("confirmation should open in the selected rule")
	}
	if _, ok := view.Find(n.text("privacy_rule_delete_title")); !ok {
		t.Fatal("inline confirmation is missing its accessible group label")
	}
	view.Frame()
	if !view.Focused(n.text("cancel")) {
		t.Fatal("the inline confirmation did not focus its safe action")
	}
	view.Key(0, ui.KeyEscape)
	view.Frame()
	if !view.Focused(removeLabel) {
		t.Fatal("cancelling the inline confirmation did not restore its originating action")
	}
	if state := n.privacyRules.View(); state.Confirmation != "" || len(state.Rules) != 2 {
		t.Fatal("cancel should leave the rule in the list")
	}
	if err := view.Click(removeLabel); err != nil {
		t.Fatal(err)
	}
	if err := view.Click(firstHeader); err != nil {
		t.Fatal(err)
	}
	if n.privacyRules.View().Confirmation != "" {
		t.Fatal("a hidden rule retained a destructive confirmation")
	}
}

func TestRetiringPrivacyRulesClearsPendingActionsBeforeReadingANewEpoch(t *testing.T) {
	source := "Test Application"
	rule := protocol.PolicyRuleValue{Id: "demo-1", Kind: "ignore_source", SourceApp: &source}
	n := nativeMain{showSettings: true, settingsWide: true, settingsSection: "privacy", preferences: map[string]string{"app.language": "en"}}
	seedPrivacyRules(t, &n, rule)
	view := ui.NewTester(func() { n.drawPrivacyRules(ui.Current()) }, 410, 500)
	header := source + " · " + n.text("privacy_rule_ignore_source")
	for _, label := range []string{header, n.text("privacy_rule_remove")} {
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	p := &n.privacyRules
	revision := p.changed.Peek()
	request, ok := p.BeginRemoval(n.privacyRuleScope(), rule.Id)
	if !ok {
		t.Fatal("could not start removal")
	}
	p.syncConfirmation()
	view.Frame()
	if !p.removing.Peek() || p.changed.Peek() != revision || !view.HasText(n.text("privacy_rule_delete_title")) && !view.HasText(n.text("cancel")) {
		t.Fatal("submitting a removal rebuilt or dismissed the confirmation")
	}
	n.retireSession(true)
	view.Frame()
	if p.removing.Peek() || p.confirmation.Peek() != "" || p.View().Started || view.HasText(header) {
		t.Fatal("old privacy actions survived an epoch change")
	}
	seedPrivacyRules(t, &n, protocol.PolicyRuleValue{Id: "demo-2", Kind: "protect_source", SourceApp: &source})
	p.publish()
	view.Frame()
	if p.FinishRemoval(request, n.privacyRuleScope(), nil) || !view.HasText(source+" · "+n.text("privacy_rule_protect_source")) {
		t.Fatal("late removal interfered with freshly authorized rules")
	}
}

func seedPrivacyRules(t *testing.T, n *nativeMain, rules ...protocol.PolicyRuleValue) {
	t.Helper()
	setHistoryInstance(&n.history, "profile-a")
	scope := n.privacyRuleScope()
	request, ok := n.privacyRules.BeginRead(scope)
	if !ok || !n.privacyRules.FinishRead(request, scope, rules, nil) {
		t.Fatal("could not initialize the rule fixture")
	}
}

func TestNativePrivacyFeedbackWaitsForTheHostDecision(t *testing.T) {
	n := nativeMain{preferences: map[string]string{"app.language": "en"}}
	authority := protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 6}
	confirmation := privacyfeedback.New(authority, 8, "ignore_source")
	n.privacyDialog = &nativePrivacyDialog{
		open: ui.NewSignal(true), changed: ui.NewSignal(uint64(0)), confirmation: confirmation, prompt: n.text("privacy_feedback_ignore_confirm"),
	}
	view := ui.NewTester(func() {
		c := ui.Current()
		if dialog := n.privacyDialog; dialog != nil {
			n.privacyDialogView(c, n.mainDialogs(), dialog)
		}
	}, 470, 430)
	if _, found := view.Find(n.text("common_confirm")); found {
		t.Fatal("confirmation appeared before the Host decision")
	}
	source, token := "Confirmed Editor", "confirmation"
	decision := protocol.DesktopPolicyDecision{SourceApp: &source, FeedbackToken: &token}
	if !confirmation.FinishDecision(authority, decision, nil) {
		t.Fatal("could not finish the Host decision")
	}
	n.privacyDialog.changed.Set(1)
	view.Frame()
	if _, found := view.Find(n.text("common_confirm")); !found || !strings.Contains(strings.Join(view.Texts(), "\n"), source) {
		t.Fatal("the dialog must show the source from the Host decision")
	}
	if err := view.Click(n.text("common_cancel")); err != nil || n.privacyDialog != nil {
		t.Fatalf("cancel did not retire the dialog: %v", err)
	}
}

func TestNativePrivacyExclusionsStayInlineAndCustomRulesExpand(t *testing.T) {
	n := nativeMain{preferences: map[string]string{"app.language": "en"}}
	view := ui.NewTester(func() {
		n.drawPrivacyDetection(ui.Current())
	}, 390, 430)
	if _, ok := view.Find(n.text("excluded_source_apps")); ok != (runtime.GOOS != "darwin") {
		t.Fatal("application exclusion input visibility does not match the platform")
	}
	if n.privacyCustomOpen {
		t.Fatal("custom detection patterns should start collapsed")
	}
	if err := view.Click(n.text("privacy_protection_custom_rules")); err != nil || !n.privacyCustomOpen {
		t.Fatalf("custom pattern disclosure did not open: %v", err)
	}
	if n.privacyDialog != nil {
		t.Fatal("opening custom detection patterns should stay in settings")
	}
	if err := view.Click(n.text("privacy_protection_kinds")); err != nil {
		t.Fatal(err)
	}
	if _, found := view.AccessByRole(ui.RoleGroup, n.text("privacy_protection_kinds")); !found {
		t.Fatal("detection switches are missing their group name")
	}
	if option, found := view.AccessByRole(ui.RoleSwitch, n.text("privacy_kind_email")); !found || !option.Checked {
		t.Fatal("email detection should appear as a checked switch")
	}
}

func TestNativePrivacySettingsShowHelpAndTimedSession(t *testing.T) {
	n := nativeMain{
		showSettings: true, settingsSection: "privacy", private: true,
		preferences: map[string]string{"app.language": "en"},
	}
	view := ui.NewTester(n.windowContent(), 820, 680)
	shows := func(text string) bool { return strings.Contains(strings.Join(view.Texts(), "\n"), text) }
	until := n.text("privacy_session_until")
	if shows(until) {
		t.Fatal("an indefinite session displays a time limit")
	}
	expiry := time.Now().Add(15 * time.Minute).UnixMilli()
	n.privateUntil = &expiry
	n.syncNativeView()
	view.Frame()
	if !shows(until) {
		t.Fatal("missing the end of the timed session")
	}
	for _, field := range []struct{ label, description string }{
		{"privacy_session_title", "privacy_session_hint"},
		{"privacy_protection", "privacy_protection_hint"},
	} {
		hint := n.text(field.description)
		if shows(hint) {
			t.Fatalf("%s help starts expanded", field.label)
		}
		if err := view.Click(n.settingsHelpLabel(n.text(field.label))); err != nil || !shows(hint) || !n.private {
			t.Fatalf("%s help did not expand independently: %v", field.label, err)
		}
	}
	n.private = false
	n.syncNativeView()
	view.Frame()
	if shows(until) {
		t.Fatal("an inactive session displays an old time limit")
	}
}

func TestNativePrivacyExclusionDraftSurvivesSettingsCloseWhileBusy(t *testing.T) {
	t.Setenv("XDG_SESSION_TYPE", "x11")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("WAYLAND_SOCKET", "")
	n := nativeMain{
		session: context.Background(), showSettings: true, settingsSection: "privacy",
		preferences: map[string]string{"app.language": "en"},
	}
	seedPrivacyRules(t, &n)
	view := ui.NewTester(n.windowContent(), 820, 640)
	label := n.text("excluded_source_apps")
	if runtime.GOOS == "darwin" {
		if view.HasText(label) || view.HasText(n.text("excluded_source_apps_placeholder")) || view.HasText(n.text("privacy_rules_empty")) {
			t.Fatal("macOS offered unsupported source settings")
		}
		actions := n.privacyFeedbackActions()
		if len(actions) != 1 || actions[0].id != "not_sensitive" {
			t.Fatal("macOS offered rules based on an unverified app")
		}
		return
	}
	if err := view.Click(n.settingsHelpLabel(label)); err != nil {
		t.Fatal(err)
	}
	shown := strings.Join(view.Texts(), "\n")
	hints := []string{"excluded_source_apps_hint", "privacy_rules_legacy_exclusions_hint"}
	for _, key := range hints {
		if !strings.Contains(shown, n.text(key)) {
			t.Fatalf("expanded exclusions are missing %s", key)
		}
	}
	if err := view.Click(n.settingsHelpLabel(label)); err != nil {
		t.Fatal(err)
	}
	labelBox, ok := view.Find(label)
	if !ok {
		t.Fatal("missing application exclusion label")
	}
	view.ClickAt(ui.Point{X: labelBox.X + 12, Y: labelBox.Y + labelBox.H + 30})
	view.Type("Example Editor.exe")
	if draft := n.sourceExclusions; !draft.Editing || !draft.Dirty || draft.Value != "Example Editor.exe" {
		t.Fatalf("typed exclusions were not held in an active draft: %+v", draft)
	}
	if view.HasText(n.text("common_save")) {
		t.Fatal("application exclusions should save without a separate button")
	}
	n.mutating = true
	if err := view.Click(n.text("common_close")); err != nil {
		t.Fatal(err)
	}
	if draft := n.sourceExclusions; n.showSettings || draft.Editing || !draft.Dirty || draft.Value != "Example Editor.exe" {
		t.Fatalf("closing settings should queue the inactive draft: %+v", draft)
	}
	setHistoryInstance(&n.history, "profile-b")
	n.preferences[sourceExclusionsSetting] = "Other Editor"
	n.openSettings()
	n.settingsSection = "privacy"
	n.syncNativeView()
	view.Frame()
	if draft := n.sourceExclusions; draft.Dirty || draft.Value != "Other Editor" || draft.Instance != "profile-b" {
		t.Fatalf("a different profile inherited the previous draft: %+v", draft)
	}
}

func TestNativeHistoryExplainsSourceExclusionPause(t *testing.T) {
	t.Setenv("XDG_SESSION_TYPE", "wayland")
	n := &nativeMain{preferences: map[string]string{"app.language": "en", sourceExclusionsSetting: "Editor"}}
	view := ui.NewTester(n.windowContent(), 480, 620)
	warning := n.text("source_filters_paused")
	if runtime.GOOS == "darwin" {
		if view.HasText(warning) {
			t.Fatal("the Mac pause warning pointed at a hidden setting")
		}
		warning = n.text("mac_legacy_capture_paused")
	}
	if view.HasText(warning) != (runtime.GOOS == "darwin" || runtime.GOOS == "linux") {
		t.Fatal("history must explain source exclusions only on a desktop without owner identification")
	}
	n.preferences[sourceExclusionsSetting] = " \n  "
	n.syncNativeView()
	view.Frame()
	if view.HasText(warning) {
		t.Fatal("blank exclusion list left a stale pause warning")
	}
}

func TestMacCaptureRecoveryRequiresConfirmation(t *testing.T) {
	const list = "Example Editor"
	n := &nativeMain{session: t.Context(), preferences: map[string]string{"app.language": "en", sourceExclusionsSetting: list}}
	setHistoryInstance(&n.history, "mac-test")
	status := ui.NewSignal(nativeWindowStatus{connected: true, sourcePaused: true})
	n.presentation = &nativePresentation{status: status}
	v := ui.NewTester(func() { n.macCaptureRecovery(ui.Current()) }, 440, 360)
	if err := v.Click(n.text("mac_resume_capture")); err != nil || !v.HasText(n.text("mac_resume_capture_confirm")) {
		t.Fatalf("missing clear confirmation: %v %v", err, v.Texts())
	}
	if err := v.Click(n.text("common_cancel")); err != nil || v.HasText(n.text("mac_resume_capture_confirm")) {
		t.Fatalf("cancel did not dismiss the clear action: %v", err)
	}
	if n.preferences[sourceExclusionsSetting] != list || n.preferenceBusy(sourceExclusionsSetting) {
		t.Fatal("opening and cancelling recovery changed the previous exclusions")
	}
	status.Set(nativeWindowStatus{connected: true, macSourceRules: true, sourcePaused: true})
	v.Frame()
	if v.HasText(n.text("mac_resume_capture")) || !v.HasText(n.text("mac_legacy_rule_paused")) {
		t.Fatal("menu rules must be reviewed separately before offering to resume")
	}
	status.Set(nativeWindowStatus{connected: true})
	v.Frame()
	if len(v.Texts()) != 0 {
		t.Fatal("a clean profile showed legacy rule UI")
	}
}

func TestNativeCustomPrivacyPatternsUseAnInlineAutosaveDraft(t *testing.T) {
	n := nativeMain{session: context.Background(), preferences: map[string]string{"app.language": "en"}}
	setHistoryInstance(&n.history, "profile-a")
	view := ui.NewTester(func() { n.drawCustomPrivacyRules(ui.Current()) }, 390, 245)
	label := n.text("privacy_protection_custom_rules")
	if err := view.Click(label); err != nil {
		t.Fatal(err)
	}
	labelBounds, ok := view.Find(label)
	if !ok {
		t.Fatal("missing privacy rules disclosure")
	}
	view.ClickAt(ui.Point{X: labelBounds.X + 60, Y: labelBounds.Y + labelBounds.H + 40})
	before := time.Now()
	view.Type("example-[0-9]+")
	draft := &n.customPrivacyRules
	if !draft.Dirty || draft.Value != "example-[0-9]+" || !draft.Ready.After(before) {
		t.Fatalf("custom pattern did not request a delayed save: %+v", draft)
	}
	if view.HasText(n.text("common_save")) {
		t.Fatal("custom patterns should save without a separate button")
	}
}

func TestNativeClipboardMenuKeepsOnlyPrivacyAndTextProcessingInSubmenus(t *testing.T) {
	n := nativeMain{preferences: map[string]string{"app.language": "en"}}
	isBranch := func(action controls.ContextAction) bool { return len(action.Children) > 0 || action.ChildrenFor != nil }
	assertMenu := func(kind string, pinned bool, requiredRoot, requiredSubmenu []string) {
		t.Helper()
		actions := n.entryMenuActions(protocol.DesktopEntry{Id: 17, ContentType: kind, IsPinned: pinned, Tags: []string{}}, 0, ui.Rect{})
		var root, submenu []string
		for _, action := range actions {
			if isBranch(action) {
				submenu = append(submenu, action.Label)
			} else {
				root = append(root, action.Label)
			}
		}
		for _, label := range requiredRoot {
			if !slices.Contains(root, label) {
				t.Errorf("%s: %q must be a direct menu action, got %v", kind, label, root)
			}
		}
		if !slices.Equal(submenu, requiredSubmenu) {
			t.Errorf("%s: submenus = %v, want %v", kind, submenu, requiredSubmenu)
		}
	}
	privacy := n.text("privacy_management")
	assertMenu("text", false, []string{n.text("common_copy"), n.text("native_edit_tags"), n.text("native_qr_code"),
		n.text("delete", "Delete entry"), n.text("pin"), n.shareLabel()}, []string{n.text("native_transformations"), privacy})
	assertMenu("rich_text", true, []string{n.text("native_paste_formatted"), n.text("unpin")}, []string{n.text("native_transformations"), privacy})
	assertMenu("image", false, []string{n.text("native_ocr_recognize"), n.text("native_copy_base64")}, []string{privacy})
	entry := protocol.DesktopEntry{Id: 18, ContentType: "text"}
	protected := n.entryMenuActions(entry, 0, ui.Rect{})
	qr := slices.IndexFunc(protected, func(action controls.ContextAction) bool {
		return action.Label == n.text("native_qr_code")
	})
	if qr < 0 || !protected[qr].Disabled || isBranch(protected[qr]) {
		t.Fatalf("QR for an unrevealed entry must be a disabled root action: %v", protected)
	}
	transform := func(action controls.ContextAction) bool { return action.Label == n.text("native_transformations") }
	if slices.ContainsFunc(protected, transform) {
		t.Fatal("the menu exposed text processing before revealing the protected entry")
	}
	setHistoryInstance(&n.history, "reveal-fixture")
	seedProtectedBody(t, &n, entry, &nativeProtectedBody{})
	revealed := n.entryMenuActions(entry, 0, ui.Rect{})
	index := slices.IndexFunc(revealed, transform)
	if index < 0 || !revealed[index].Disabled || !isBranch(revealed[index]) {
		t.Fatalf("text processing must remain a submenu and require the window to be focused: %v", revealed)
	}
}

func TestNativeHistoryMenuPublishesQRDialogOnlyForCurrentVisibleEntry(t *testing.T) {
	n := nativeMain{
		session: t.Context(), library: &Library{owner: &client.Client{}},
		presentation: newNativePresentation(),
	}
	setHistoryInstance(&n.history, "fixture")
	row := protocol.DesktopEntry{Id: 17, ContentType: "text", Tags: []string{}}
	setHistoryRows(&n.history, []protocol.DesktopEntry{row})
	qrAction := func(entry protocol.DesktopEntry, generation uint64) controls.ContextAction {
		for _, action := range n.entryMenuActions(entry, generation, ui.Rect{}) {
			if action.Label == n.text("native_qr_code") {
				return action
			}
		}
		t.Fatal("the history menu did not expose the QR action")
		return controls.ContextAction{}
	}
	generation := n.history.Generation()
	concealed := row
	concealed.Tags = nil
	for _, action := range []controls.ContextAction{qrAction(concealed, generation), qrAction(row, generation+1)} {
		if !action.Disabled {
			t.Fatal("the QR action was enabled for a concealed entry or an obsolete history generation")
		}
		action.Run()
	}
	if n.qr != nil || n.presentation.dialogs.Peek().qr != nil {
		t.Fatal("a restricted QR action opened its dialog")
	}
	action := qrAction(row, generation)
	if action.Disabled {
		t.Fatal("the current visible entry does not allow QR preview")
	}
	action.Run()
	t.Cleanup(n.closeQR)
	if n.qr == nil || n.presentation.dialogs.Peek().qr != n.qr {
		t.Fatal("the history menu did not publish the QR dialog")
	}
}
