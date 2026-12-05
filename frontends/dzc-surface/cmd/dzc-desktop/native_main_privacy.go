package main

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/privacyfeedback"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/privacyrules"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/privacytexts"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func (n *nativeMain) drawPrivacySession(c *ui.Context, kit uikit.Kit) {
	ui.Column(c).ColumnSpan(-1).Gap(8).Children(func() {
		private := n.private
		ready := n.session != nil && n.history.State().ServiceInstanceId != ""
		label := n.text("privacy_session_title")
		if kit.SettingsToggleField(c.Key("privacy-session"), &private, label, n.settingsHelpLabel(label),
			n.text("privacy_session_hint"), !ready || n.mutating) {
			n.changePrivateSession(private)
		}
		if private && n.privateUntil != nil {
			layout := "2006/1/2 15:04:05"
			if n.language() == "en" {
				layout = "1/2/2006, 3:04:05 PM"
			}
			until := time.UnixMilli(*n.privateUntil).Local().Format(layout)
			ui.Text(c.Key("privacy-session-expiry"), n.text("privacy_session_until")+" "+until).
				TextColor(c.Theme().TextMuted).Wrap().Transition(nativeSettingReveal)
		}
		if !n.shortcutRecorderSupported() {
			hint := strings.Replace(n.text("wayland_privacy_session_launcher"), "{command}", "dezirclip-mygo --"+togglePrivacyActivation, 1)
			ui.Text(c.Key("privacy-session-command"), hint).TextColor(c.Theme().TextMuted).Wrap()
			return
		}
		const key = "app.privacy_session_hotkey"
		shortcut := n.text("privacy_session_hotkey")
		description := n.text("privacy_session_hotkey_hint")
		if platform.NativeWayland() {
			description = n.text("wayland_privacy_session_hotkey_hint")
		}
		n.shortcutSettingWithOptions(c, key, shortcut, "", uikit.HotkeyRowOptions{
			HelpLabel: n.settingsHelpLabel(shortcut), Description: description,
			ClearLabel: n.text("privacy_session_hotkey_clear"),
			OnClear:    func() { n.saveNativeShortcut(key, "") },
		})
	})
}

func (n *nativeMain) changePrivateSession(active bool) {
	if n.session == nil || n.library == nil || n.mutating {
		return
	}
	request := n.privacySession.Begin(n.history.State(), active)
	if request == nil {
		return
	}
	n.resetPreviewSelection()
	n.history.Clear()
	n.clearBackground()
	n.history.CancelPending()
	n.history.StartLoading()
	n.mutating, n.notice = true, ""
	session, library := n.session, n.library
	go func() {
		ctx, cancel := context.WithTimeout(session, 4*time.Second)
		defer cancel()
		receipt, err := library.SetPrivacyOwned(ctx, request.Params())
		var state protocol.RuntimeState
		if err != nil && session.Err() == nil {
			// The change may have raced an expiry or shortcut. Re-read
			// the authority before re-enabling the original presentation.
			latest, latestErr := library.Status(ctx)
			if latestErr == nil {
				state = latest.State
			}
		}
		n.update(session, func() {
			current := n.history.State()
			accepted, err := n.privacySession.Finish(request, current, receipt, err)
			if !accepted {
				return
			}
			if err == nil {
				state = receipt.State
			}
			n.mutating = false
			if state.ServiceInstanceId == current.ServiceInstanceId && state.PrivacyEpoch > current.PrivacyEpoch {
				n.refreshPrivacyPresentation(state)
				return
			}
			if err != nil {
				n.notice = n.text("privacy_action_failed", "Could not change the private session.")
			}
			n.loadBackground()
			n.loadPage()
		})
	}()
}

type nativePrivacyRules struct {
	privacyrules.Controller
	height float32
}

type nativePrivacyDialog struct {
	open         bool
	cancel       context.CancelFunc
	confirmation *privacyfeedback.Confirmation
	prompt       string
}

type nativePrivacyFeedbackAction struct {
	id, label, prompt string
}

const (
	sourceExclusionsSetting = "app.excluded_source_apps"
	customPrivacySetting    = "app.privacy_protection_custom_rules"
	privacyTextDelay        = 250 * time.Millisecond
	privacyTextTimeout      = 4 * time.Second
)

func (n *nativeMain) privacyText(draft *privacytexts.Draft, key string) {
	draft.Sync(n.history.State().ServiceInstanceId, n.preferences[key])
}

func (n *nativeMain) observePrivacyText(draft *privacytexts.Draft, field ui.Element, delay time.Duration) {
	if !draft.Observe(field.Focused(), field.Composing(), n.private, time.Now(), delay) {
		return
	}
	if window := n.window; window != nil {
		if n.privacyTextTimer != nil {
			n.privacyTextTimer.Stop()
		}
		n.privacyTextTimer = time.AfterFunc(delay, func() {
			mygo.RunOnMain(func() {
				if !window.IsDestroyed() {
					n.savePrivacyTexts(false)
				}
			})
		})
	}
}

func (n *nativeMain) drawSourceExclusions(c *ui.Context, kit uikit.Kit) {
	label := n.text("excluded_source_apps")
	hint := n.text("excluded_source_apps_hint") + "\n" + n.text("privacy_rules_legacy_exclusions_hint")
	draft := &n.sourceExclusions
	n.privacyText(draft, sourceExclusionsSetting)
	disabled := n.session == nil || draft.Instance == "" || n.mutating
	kit.SettingsField(c.Key(sourceExclusionsSetting), uikit.SettingsFieldOptions{Stacked: true}).
		ColumnSpan(-1).Children(func() {
		kit.SettingsFieldLabel(c, label, n.settingsHelpLabel(label), hint)
		field := kit.SettingsResizableTextArea(c, &draft.Value, controls.FieldOptions{
			Label: label, Placeholder: n.text("excluded_source_apps_placeholder"), ReadOnly: disabled,
		}, uikit.FullWidthTextArea)
		n.observePrivacyText(draft, field, 0)
		n.drawPrivacyTextRetry(c, kit, draft, disabled)
	})
}

func (n *nativeMain) drawPrivacyTextRetry(c *ui.Context, kit uikit.Kit, draft *privacytexts.Draft, disabled bool) {
	if !draft.Failed {
		return
	}
	ui.Column(c.Key("privacy-text-error")).FillWidth().Gap(6).Transition(nativeSettingReveal).Children(func() {
		ui.Text(c, n.text("privacy_rules_save_failed")).Wrap().TextColor(c.Theme().Danger)
		if kit.Button(c, uikit.ButtonOptions{Label: n.text("common_retry"), Disabled: disabled || n.history.State().ServiceInstanceId != draft.Instance}).Clicked() {
			draft.Retry(n.private)
		}
	})
}

func (n *nativeMain) savePrivacyTexts(closing bool) {
	instance := n.history.State().ServiceInstanceId
	if n.library == nil || n.window == nil || n.profile.Locked() ||
		!closing && (n.session == nil || instance == "" || n.mutating) {
		return
	}
	n.savePrivacyText(&n.sourceExclusions, sourceExclusionsSetting, instance, closing)
	n.savePrivacyText(&n.customPrivacyRules, customPrivacySetting, instance, closing)
}

func (n *nativeMain) savePrivacyText(draft *privacytexts.Draft, key, instance string, closing bool) {
	write := draft.Begin(key, instance, time.Now(), closing)
	if write == nil {
		return
	}
	previous := n.privacyTextWrite
	n.privacyTextWrite = write
	window, library := n.window, n.library
	ctx, cancel := context.WithTimeout(context.Background(), privacyTextTimeout)
	go func() {
		defer cancel()
		write.Run(ctx, previous, library)
		mygo.RunOnMain(func() {
			if window.IsDestroyed() {
				return
			}
			resetWasDisabled := n.showSettings && n.settingsResetUnavailable()
			current, saved := draft.Complete(write)
			if !current {
				return
			}
			if host := n.history.State().ServiceInstanceId; saved && (host == "" || host == write.Instance) {
				n.applySavedSetting(key, write.Value)
			}
			if n.preferenceVisible(key) || resetWasDisabled != (n.showSettings && n.settingsResetUnavailable()) {
				window.Invalidate()
			}
		})
	}()
}

func (n *nativeMain) waitForPrivacyTexts() {
	if n.privacyTextTimer != nil {
		n.privacyTextTimer.Stop()
	}
	if pending := n.privacyTextWrite; pending != nil {
		timer := time.NewTimer(privacyTextTimeout)
		defer timer.Stop()
		select {
		case <-pending.Done():
		case <-timer.C:
		}
	}
}

func (n *nativeMain) privacyFeedbackActions() []nativePrivacyFeedbackAction {
	return []nativePrivacyFeedbackAction{
		{"not_sensitive", n.text("privacy_feedback_not_sensitive"), n.text("privacy_feedback_unprotect_confirm")},
		{"exact_exception", n.text("privacy_feedback_exact_exception"), n.text("privacy_feedback_exact_confirm")},
		{"ignore_source", n.text("privacy_feedback_ignore_source"), n.text("privacy_feedback_ignore_confirm")},
		{"protect_source", n.text("privacy_feedback_protect_source"), n.text("privacy_feedback_protect_confirm")},
	}
}

func (n *nativeMain) openPrivacyFeedback(row protocol.DesktopEntry, generation uint64, action nativePrivacyFeedbackAction) {
	if !n.canOpenHistoryDialog() || generation != n.history.Generation() || n.library == nil {
		return
	}
	confirmation := privacyfeedback.New(n.history.State(), row.Id, action.id)
	if confirmation == nil {
		return
	}
	n.resetPreviewSelection()
	n.notice = ""
	session, library := n.session, n.library
	ctx, cancel := context.WithTimeout(session, 4*time.Second)
	dialog := &nativePrivacyDialog{
		open: true, cancel: cancel, confirmation: confirmation, prompt: action.prompt,
	}
	n.privacyDialog = dialog
	go func() {
		defer cancel()
		decision, err := library.PolicyDecision(ctx, confirmation.DecisionRequest())
		n.update(session, func() {
			if n.privacyDialog != dialog {
				return
			}
			if !confirmation.FinishDecision(n.history.State(), decision, err) {
				n.closePrivacyDialog()
			}
		})
	}()
}

func (n *nativeMain) privacySource(source string) string {
	if source = strings.TrimSpace(source); source != "" {
		return source
	}
	return n.text("privacy_source_unknown")
}

func (n *nativeMain) showPrivacyRuleManager() {
	n.closePrivacyDialog()
	n.openSettings()
	n.settingsSection = "privacy"
	n.focusPrivacyRules = true
	for id, open := range n.settingsOpen {
		*open = id == "privacy"
	}
}

func (n *nativeMain) privacyDialogView(c *ui.Context, kit uikit.Kit, dialog *nativePrivacyDialog) {
	confirmation := dialog.confirmation
	decision := confirmation.Decision()
	var hint string
	switch decision.Reason {
	case "scan_incomplete":
		hint = n.text("privacy_scan_incomplete")
	case "suspected_sensitive":
		hint = n.text("privacy_scan_suspected")
	}
	source := ""
	if decision.SourceApp != nil {
		source = *decision.SourceApp
	}
	kit.DialogView(c, &dialog.open, uikit.DialogViewOptions{Title: n.text("privacy_feedback_title"), Busy: n.mutating}, func() {
		_, height := c.Size()
		ui.Scroll(c).FillWidth().MaxHeight(max(72, height-146)).Children(func() {
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				switch {
				case confirmation.Loading():
					ui.Text(c, n.text("common_loading")).Wrap()
				case confirmation.Failed():
					ui.Text(c, n.text("privacy_action_failed")).TextColor(c.Theme().Danger).Wrap()
				case dialog.prompt != "":
					if hint != "" {
						ui.Text(c, hint).TextColor(c.Theme().TextMuted).Wrap()
					}
					ui.Text(c, strings.ReplaceAll(dialog.prompt, "{source}", n.privacySource(source))).Wrap()
				}
			})
		})
	}, func() {
		ui.Row(c).Gap(6).Wrap().Justify(ui.End).Children(func() {
			if n.mainKit().Button(c, uikit.ButtonOptions{Label: n.text("common_cancel")}).Clicked() {
				dialog.open = false
			}
			if !confirmation.Loading() && !confirmation.Failed() && n.mainKit().Button(c, uikit.ButtonOptions{
				Label: n.text("common_confirm"), Primary: true, Disabled: n.mutating,
			}).Clicked() {
				n.commitPrivacyDialog(dialog)
			}
		})
	})
	if !dialog.open && n.privacyDialog == dialog {
		n.closePrivacyDialog()
	}
}

func (n *nativeMain) closePrivacyDialog() {
	if dialog := n.privacyDialog; dialog != nil {
		if dialog.cancel != nil {
			dialog.cancel()
		}
		n.privacyDialog = nil
	}
}

func (n *nativeMain) commitPrivacyDialog(dialog *nativePrivacyDialog) {
	if n.session == nil || n.privacyDialog != dialog || n.mutating {
		return
	}
	params, ok := dialog.confirmation.Confirm(n.history.State())
	if !ok {
		return
	}
	n.closePrivacyDialog()
	n.resetPreviewSelection()
	n.mutating, n.notice = true, ""
	session, library := n.session, n.library
	go func() {
		ctx, cancel := context.WithTimeout(session, 8*time.Second)
		defer cancel()
		result, err := library.PolicyFeedback(ctx, params)
		n.update(session, func() {
			n.mutating = false
			if err != nil {
				n.notice = n.text("privacy_rules_action_failed")
				return
			}
			n.refreshPrivacyPresentation(result.State)
			n.notice = n.text("privacy_feedback_done")
		})
	}()
}

func (n *nativeMain) privacyRuleScope() privacyrules.Scope {
	state := n.history.State()
	return privacyrules.Scope{Instance: state.ServiceInstanceId, Epoch: state.PrivacyEpoch}
}

func (n *nativeMain) loadPrivacyRules() {
	if n.session == nil || n.library == nil {
		return
	}
	request, ok := n.privacyRules.BeginRead(n.privacyRuleScope())
	if !ok {
		return
	}
	session, library := n.session, n.library
	go func() {
		ctx, cancel := context.WithTimeout(session, 4*time.Second)
		defer cancel()
		rules, err := library.PolicyRulesOwned(ctx, request.Params())
		n.updateIfChanged(session, func() bool {
			return n.privacyRules.FinishRead(request, n.privacyRuleScope(), rules, err) && n.settingsPaneVisible("privacy")
		})
	}()
}

func (n *nativeMain) drawPrivacyRules(c *ui.Context) {
	manager := ui.Column(c.Key("privacy-rule-manager")).ColumnSpan(-1).FillWidth().MinWidth(0).
		Gap(8).Role(ui.RoleGroup).Label(n.text("privacy_rules_manage")).Focusable().FocusRing(true)
	rules := &n.privacyRules
	rules.Sync(n.privacyRuleScope())
	if view := rules.View(); !view.Started || view.Loading {
		// Keep the current scroll range while the new epoch authorizes the list.
		manager.MinHeight(rules.height)
	} else if bounds := manager.LayoutBounds(); bounds.H > 0 {
		rules.height = bounds.H
	}
	if n.focusPrivacyRules {
		manager.Focus()
		scroll := &n.settingsScroll
		if width, _ := c.Size(); width < nativeSplitWidth {
			scroll = &n.settingsStackScroll
		}
		box, viewport := manager.LayoutBounds(), scroll.Bounds(c)
		if box.H > 0 && viewport.H > 0 {
			scroll.ScrollTo(scroll.X, max(0, scroll.Y+box.Y-viewport.Y-8), ui.Animation{})
			n.focusPrivacyRules = false
		} else {
			manager.ScrollIntoView()
		}
		c.Invalidate()
	}
	manager.Children(func() { n.drawPrivacyRuleList(c) })
}

func (n *nativeMain) drawPrivacyRuleList(c *ui.Context) {
	kit := n.mainKit()
	if !n.privacyRules.View().Started {
		n.loadPrivacyRules()
	}
	rules := n.privacyRules.View()
	var count *int
	if rules.Started && !rules.Loading && !rules.Failed {
		total := len(rules.Rules)
		count = &total
	}
	kit.SettingsListHeading(c, n.text("privacy_rules_title"), count)
	switch {
	case !rules.Started || rules.Loading:
		ui.Text(c, n.text("privacy_rules_loading")).TextColor(c.Theme().TextMuted).Wrap()
	case rules.Failed:
		ui.Text(c, n.text("privacy_rules_load_failed")).TextColor(c.Theme().Danger).Wrap()
		if kit.SettingsDataAction(c, n.text("privacy_retry"), "", n.mutating).Clicked() {
			n.loadPrivacyRules()
		}
	case len(rules.Rules) == 0:
		ui.Text(c, n.text("privacy_rules_empty")).TextColor(c.Theme().TextMuted).Wrap()
	default:
		width, _ := c.Size()
		columns := 1
		if width >= 1000 {
			columns = 3
		} else if width >= 700 {
			columns = 2
		}
		kit.SettingsCardGrid(c, columns, func() {
			for _, rule := range rules.Rules {
				ui.Column(c.Key(rule.Id)).FillWidth().Transition(nativePanelEnter).Children(func() {
					n.drawPrivacyRule(c, kit, rule)
				})
			}
		})
	}
	if rules.ActionFailed {
		ui.Text(c, n.text("privacy_rules_action_failed")).TextColor(c.Theme().Danger).Wrap()
		if kit.SettingsDataAction(c, n.text("privacy_retry"), "", n.mutating).Clicked() {
			n.loadPrivacyRules()
		}
	}
}

func (n *nativeMain) drawPrivacyRule(c *ui.Context, kit uikit.Kit, rule protocol.PolicyRuleValue) {
	var name, scope string
	switch rule.Kind {
	case "exact_exception":
		name, scope = n.text("privacy_rule_exact_exception"), n.text("privacy_rule_scope_exact_exception")
	case "ignore_source":
		name, scope = n.text("privacy_rule_ignore_source"), n.text("privacy_rule_scope_ignore_source")
	case "protect_source":
		name, scope = n.text("privacy_rule_protect_source"), n.text("privacy_rule_scope_protect_source")
	default:
		return
	}
	source := n.text("privacy_source_unknown")
	if rule.SourceApp != nil {
		source = n.privacySource(*rule.SourceApp)
	}
	remove, prompt := n.text("privacy_rule_remove"), n.text("privacy_rule_delete_source_confirm")
	if rule.Kind == "exact_exception" {
		remove, prompt = n.text("privacy_rule_revoke_exception"), n.text("privacy_rule_delete_exact_confirm")
	}
	stamp := time.UnixMilli(rule.CreatedAtMs).Local().Format("2006-01-02 15:04")
	authority := n.privacyRuleScope()
	confirm := func(id string) {
		if n.privacyRules.Confirm(authority, id) {
			c.Invalidate()
		}
	}
	kit.SettingsInformationCard(c, uikit.SettingsInformationCardOptions{
		Title: name, Detail: source, Description: scope,
		Metadata: []string{
			n.text("privacy_rule_identifier") + " " + rule.Id[:min(8, len(rule.Id))],
			n.text("privacy_rule_created") + " " + stamp,
		},
		Actions: func() {
			kit.SettingsInlineConfirmation(c, controls.InlineConfirmationOptions{
				Open: n.privacyRules.View().Confirmation == rule.Id, Label: n.text("privacy_rule_delete_title"),
				Prompt:       strings.ReplaceAll(prompt, "{source}", source),
				TriggerLabel: remove, OnRequest: func() { confirm(rule.Id) },
				DialogActionsOptions: controls.DialogActionsOptions{
					CancelLabel: n.text("cancel"), ConfirmLabel: remove, Busy: n.mutating || n.privacyDialog != nil,
					OnCancel: func() { confirm("") }, OnConfirm: func() { n.removePrivacyRule(rule.Id) },
				},
			})
		},
	})
}

func (n *nativeMain) removePrivacyRule(id string) {
	if n.session == nil || n.library == nil || n.mutating {
		return
	}
	request, ok := n.privacyRules.BeginRemoval(n.privacyRuleScope(), id)
	if !ok {
		return
	}
	n.mutating = true
	session, library := n.session, n.library
	go func() {
		ctx, cancel := context.WithTimeout(session, 8*time.Second)
		defer cancel()
		result, err := library.RemovePolicyRuleOwned(ctx, request.Params())
		n.update(session, func() {
			n.mutating = false
			accepted := n.privacyRules.FinishRemoval(request, n.privacyRuleScope(), err)
			if err == nil {
				n.refreshPrivacyPresentation(result.State)
				if accepted {
					n.notice = n.text("privacy_feedback_done")
				}
			}
		})
	}()
}

func (n *nativeMain) drawPrivacyDetection(c *ui.Context, kit uikit.Kit) {
	n.drawSourceExclusions(c, kit)
	detectionLabel := n.text("privacy_protection_kinds")
	kit.SettingsDisclosure(c.Key("privacy-detection-kinds"), detectionLabel, &n.privacyKindsOpen, func() {
		const key = "app.privacy_protection_kinds"
		raw := n.displayedSetting(key, "phone,idcard,email,secret,password")
		var selected []string
		for _, id := range strings.Split(raw, ",") {
			if id = strings.TrimSpace(id); id != "" {
				selected = append(selected, id)
			}
		}
		labels := []struct{ id, label string }{
			{"phone", n.text("privacy_kind_phone")},
			{"idcard", n.text("privacy_kind_idcard")},
			{"email", n.text("privacy_kind_email")},
			{"secret", n.text("privacy_kind_secret")},
			{"password", n.text("privacy_kind_password")},
		}
		options := make([]controls.SwitchOption, 0, len(labels))
		for _, kind := range labels {
			options = append(options, controls.SwitchOption{ID: kind.id, Label: kind.label, Checked: slices.Contains(selected, kind.id)})
		}
		ui.Column(c.Key("privacy-detection-options")).FillWidth().Transition(nativeSettingReveal).Children(func() {
			kit.SettingsSwitchGroup(c, controls.SwitchGroupOptions{
				Label: detectionLabel, Options: options, Disabled: n.preferenceUnavailable(key),
				OnChange: func(value string, checked bool) {
					next := slices.DeleteFunc(slices.Clone(selected), func(id string) bool { return id == value })
					if checked {
						next = append(next, value)
					}
					n.saveSetting(key, strings.Join(next, ","))
				},
			})
		})
	})
	n.drawCustomPrivacyRules(c, kit)
}

func (n *nativeMain) drawCustomPrivacyRules(c *ui.Context, kit uikit.Kit) {
	label := n.text("privacy_protection_custom_rules")
	row := ui.Column(c.Key(customPrivacySetting)).ColumnSpan(-1).FillWidth().MinWidth(0).Gap(5)
	draft := &n.customPrivacyRules
	n.privacyText(draft, customPrivacySetting)
	disabled := n.session == nil || draft.Instance == "" || n.mutating
	row.Children(func() {
		kit.SettingsDisclosure(c, label, &n.privacyCustomOpen, func() {
			ui.Column(c.Key("privacy-pattern-editor")).FillWidth().Gap(5).Transition(nativePanelEnter).Children(func() {
				field := kit.SettingsResizableTextArea(c, &draft.Value, controls.FieldOptions{
					Label: label, Placeholder: n.text("privacy_protection_custom_rules_placeholder"), ReadOnly: disabled,
				}, uikit.IndentedTextArea).Tooltip(n.text("privacy_rules_custom_patterns_hint"))
				n.observePrivacyText(draft, field, privacyTextDelay)
				n.drawPrivacyTextRetry(c, kit, draft, disabled)
			})
		})
	})
}
