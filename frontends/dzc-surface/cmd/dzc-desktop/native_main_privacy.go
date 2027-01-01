package main

import (
	"context"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/privacyfeedback"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/privacyrules"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/privacytexts"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

func (n *nativeMain) drawPrivacySession(c *ui.Context) {
	ui.Column().Style(style.ColumnSpan(-1), style.Gap(8)).Children(func() {
		private := nativeSettingsValue(n, func() bool { return n.private })
		expires := nativeSettingsValue(n, func() int64 {
			if n.privateUntil == nil {
				return 0
			}
			return *n.privateUntil
		})
		n.privacyRules.privateActive = private
		label := n.text("privacy_session_title")
		n.settingsForm().ToggleField(c, patterns.FormRowOptions{}, private, label, n.settingsHelpLabel(label), n.text("privacy_session_hint"), func() bool {
			return n.session == nil || n.history.State().ServiceInstanceId == "" || n.mutating
		}).OnChange(func() {
			wanted := private.Get()
			private.Set(n.private)
			n.changePrivateSession(wanted)
			n.syncNativeView()
		})
		ui.DynamicOn(func() int64 {
			if !private.Get() {
				return 0
			}
			return expires.Get()
		}, func(expiry int64) {
			if expiry == 0 {
				return
			}
			layout := "2006/1/2 15:04:05"
			if n.language() == "en" {
				layout = "1/2/2006, 3:04:05 PM"
			}
			until := time.UnixMilli(expiry).Local().Format(layout)
			ui.Text(n.text("privacy_session_until") + " " + until).Key("privacy-session-expiry").
				Style(style.TextColor(c.Theme().TextMuted))
		})
		n.showShortcutRecorders(func() {
			const key = "app.privacy_session_hotkey"
			shortcut := n.text("privacy_session_hotkey")
			description := n.text("privacy_session_hotkey_hint")
			if platform.NativeWayland() {
				description = n.text("wayland_privacy_session_hotkey_hint")
			}
			n.shortcutSettingWithOptions(c, key, shortcut, "", patterns.ShortcutRowOptions{
				HelpLabel: n.settingsHelpLabel(shortcut), Description: description,
				ClearLabel: n.text("privacy_session_hotkey_clear"),
				OnClear:    func() { n.saveNativeShortcut(key, "") },
			})
		}, func() {
			hint := strings.Replace(n.text("wayland_privacy_session_launcher"), "{command}", "dezirclip-mygo --"+togglePrivacyActivation, 1)
			ui.Text(hint).Key("privacy-session-command").Style(style.TextColor(c.Theme().TextMuted))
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
		n.updateDialog(session, func() {
			current := n.history.State()
			accepted, err := n.privacySession.Finish(request, current, receipt, err)
			if !accepted {
				return
			}
			if err == nil {
				state = receipt.State
				if signal := n.privacyRules.privateActive; signal != nil {
					signal.Set(active)
				}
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
			n.syncNativeView()
		})
	}()
}

type nativePrivacyRules struct {
	privacyrules.Controller
	height        float32
	changed       *ui.Signal[uint64]
	confirmation  *ui.Signal[string]
	removing      *ui.Signal[bool]
	privateActive *ui.Signal[bool]
	focus         *ui.Signal[bool]
	texts         map[string]*nativePrivacyText
}

func (r *nativePrivacyRules) syncConfirmation() {
	if r.removing != nil {
		r.removing.Set(r.View().Removing)
	}
	if r.confirmation != nil {
		r.confirmation.Set(r.View().Confirmation)
	}
}

func (r *nativePrivacyRules) Retire() {
	r.Controller.Retire()
	r.syncConfirmation()
}

func (r *nativePrivacyRules) publish() {
	r.syncConfirmation()
	if r.changed != nil {
		r.changed.Set(r.changed.Peek() + 1)
	}
}

type nativePrivacyText struct {
	instance string
	value    *ui.Signal[string]
	failed   *ui.Signal[bool]
	field    *ui.TextAreaElement
}

type nativePrivacyDialog struct {
	open         *ui.Signal[bool]
	changed      *ui.Signal[uint64]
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

func (n *nativeMain) privacyText(draft *privacytexts.Draft, key string) *nativePrivacyText {
	draft.Sync(n.history.State().ServiceInstanceId, n.preferences[key])
	if n.privacyRules.texts == nil {
		n.privacyRules.texts = make(map[string]*nativePrivacyText)
	}
	binding := n.privacyRules.texts[key]
	if binding == nil || binding.instance != draft.Instance || binding.value.Peek() != draft.Value || binding.failed.Peek() != draft.Failed {
		binding = &nativePrivacyText{instance: draft.Instance, value: ui.NewSignal(draft.Value), failed: ui.NewSignal(draft.Failed)}
		n.privacyRules.texts[key] = binding
	}
	return binding
}

func (n *nativeMain) bindPrivacyText(key string, draft *privacytexts.Draft, binding *nativePrivacyText, field *ui.TextAreaElement, delay time.Duration) {
	binding.field = field
	editor := &settingsEditor{key: key, section: "privacy", node: field.Element, selection: field.TextSelection,
		selectText: func(start, end int) { field.SetTextSelection(start, end) }}
	n.settingsUI.bindEditor(ui.Current(), editor)
	ui.OnCleanup(func() {
		if binding.field == field {
			binding.field = nil
		}
	})
	current := func() bool {
		return !editor.retiring && n.privacyRules.texts[key] == binding && binding.field == field && binding.instance != "" &&
			draft.Instance == binding.instance && n.history.State().ServiceInstanceId == binding.instance
	}
	observe := func(focused bool) {
		if !current() {
			return
		}
		draft.Value = binding.value.Peek()
		schedule := draft.Observe(focused, field.Composing(), n.private, time.Now(), delay)
		binding.failed.Set(draft.Failed)
		if schedule {
			n.schedulePrivacyText(draft, field, current, delay)
		}
	}
	field.OnChange(func() {
		if n.mutating || n.session == nil {
			binding.value.Set(draft.Value)
			return
		}
		observe(field.Focused())
	})
	field.Element.OnFocus(func(focused bool) {
		observe(focused)
		if !focused && current() && !field.Composing() {
			n.savePrivacyTexts(false)
		}
	})
}

func (n *nativeMain) schedulePrivacyText(draft *privacytexts.Draft, field *ui.TextAreaElement, current func() bool, delay time.Duration) {
	window, session := n.window, n.session
	if window == nil || session == nil {
		return
	}
	if n.privacyTextTimer != nil {
		n.privacyTextTimer.Stop()
	}
	n.privacyTextTimer = time.AfterFunc(delay, func() {
		n.updateDialog(session, func() {
			if n.window != window || !current() {
				return
			}
			if field.Composing() {
				// A prior committed edit can be ready while a new IME composition is active.
				n.schedulePrivacyText(draft, field, current, delay)
				return
			}
			draft.Observe(field.Focused(), false, n.private, time.Now(), 0)
			n.savePrivacyTexts(false)
		})
	})
}

func sourceIdentityUnavailable() bool {
	return runtime.GOOS == "darwin" || platform.NativeWayland()
}

func (n *nativeMain) sourceCapturePaused() bool {
	return strings.TrimSpace(n.preferences[sourceExclusionsSetting]) != "" && sourceIdentityUnavailable()
}

func (n *nativeMain) drawSourceExclusions(c *ui.Context) {
	if runtime.GOOS == "darwin" {
		return
	}
	label := n.text("excluded_source_apps")
	hint := n.text("excluded_source_apps_hint") + "\n" + n.text("privacy_rules_legacy_exclusions_hint")
	if platform.NativeWayland() {
		hint = n.text("wayland_source_exclusion_hint")
	}
	draft := &n.sourceExclusions
	binding := n.privacyText(draft, sourceExclusionsSetting)
	disabled := n.session == nil || draft.Instance == "" || n.mutating
	n.settingsForm().Row(c, patterns.FormRowOptions{Stacked: true}).Key(sourceExclusionsSetting).
		Style(style.ColumnSpan(-1)).Children(func() {
		n.settingsForm().FieldLabel(c, label, n.settingsHelpLabel(label), hint)
		field := n.settingsForm().ResizableTextArea(c, binding.value, controls.FieldOptions{
			Label: label, Placeholder: n.text("excluded_source_apps_placeholder"), ReadOnly: disabled,
		}, patterns.FullWidthTextArea)
		n.bindPrivacyText(sourceExclusionsSetting, draft, binding, field, 0)
		n.drawPrivacyTextRetry(c, draft, binding, disabled)
		if platform.NativeWayland() {
			ui.Text(hint).Style(style.TextColor(c.Theme().TextMuted), style.Wrap(true))
		}
	})
}

func (n *nativeMain) drawPrivacyTextRetry(c *ui.Context, draft *privacytexts.Draft, binding *nativePrivacyText, disabled bool) {
	ui.Show(binding.failed, func() {
		ui.Column().Key("privacy-text-error").Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
			ui.Text(n.text("privacy_rules_save_failed")).Style(style.TextColor(c.Theme().Danger))
			n.mainInputs().Button(c, controls.CommandOptions{
				Label: n.text("common_retry"), Disabled: disabled || n.history.State().ServiceInstanceId != binding.instance,
			}).OnClick(func() {
				if !disabled && n.history.State().ServiceInstanceId == binding.instance && binding.instance == draft.Instance {
					draft.Retry(n.private)
					binding.failed.Set(false)
					n.savePrivacyTexts(false)
				}
			})
		})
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
	binding := n.privacyRules.texts[key]
	if !closing && binding != nil && binding.instance == instance && binding.field != nil && binding.field.Composing() {
		return
	}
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
		window.Update(func() {
			if window.IsDestroyed() || n.window != window {
				return
			}
			resetWasDisabled := n.showSettings && n.settingsResetUnavailable()
			current, saved := draft.Complete(write)
			if binding := n.privacyRules.texts[key]; current && binding != nil && binding.instance == draft.Instance {
				binding.failed.Set(draft.Failed)
			}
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
	actions := []nativePrivacyFeedbackAction{
		{"not_sensitive", n.text("privacy_feedback_not_sensitive"), n.text("privacy_feedback_unprotect_confirm")},
		{"exact_exception", n.text("privacy_feedback_exact_exception"), n.text("privacy_feedback_exact_confirm")},
		{"ignore_source", n.text("privacy_feedback_ignore_source"), n.text("privacy_feedback_ignore_confirm")},
		{"protect_source", n.text("privacy_feedback_protect_source"), n.text("privacy_feedback_protect_confirm")},
	}
	if runtime.GOOS == "darwin" {
		return actions[:1]
	}
	return actions
}

func (n *nativeMain) openPrivacyFeedback(row protocol.DesktopEntry, generation uint64, action nativePrivacyFeedbackAction) {
	if !n.canOpenHistoryDialog() || generation != n.history.Generation() || n.library == nil {
		return
	}
	confirmation := privacyfeedback.New(n.history.State(), row.Id, action.id)
	if confirmation == nil {
		return
	}
	n.focusForInteraction()
	n.resetPreviewSelection()
	n.notice = ""
	session, library := n.session, n.library
	ctx, cancel := context.WithTimeout(session, 4*time.Second)
	dialog := &nativePrivacyDialog{
		open: ui.NewSignal(true), changed: ui.NewSignal(uint64(0)),
		cancel: cancel, confirmation: confirmation, prompt: action.prompt,
	}
	n.privacyDialog = dialog
	go func() {
		defer cancel()
		decision, err := library.PolicyDecision(ctx, confirmation.DecisionRequest())
		n.updateDialog(session, func() {
			if n.privacyDialog != dialog {
				return
			}
			if !confirmation.FinishDecision(n.history.State(), decision, err) {
				n.closePrivacyDialog()
				return
			}
			dialog.changed.Set(dialog.changed.Get() + 1)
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
	if focus := n.privacyRules.focus; focus != nil {
		focus.Set(true)
	}
	for id, open := range n.settingsOpen {
		open.Set(id == "privacy")
	}
}

func (n *nativeMain) privacyDialogView(c *ui.Context, kit *patterns.Dialogs, dialog *nativePrivacyDialog) {
	confirmation := dialog.confirmation
	ui.DynamicOn(dialog.open.Get, func(open bool) {
		if n.privacyDialog != dialog {
			return
		}
		if !open {
			n.closePrivacyDialog()
			return
		}
		busy := func() bool {
			if n.presentation != nil {
				return n.presentation.chrome.Get().busy
			}
			return n.mutating
		}
		kit.DialogView(c, dialog.open, patterns.DialogViewOptions{Title: n.text("privacy_feedback_title"), Busy: busy}, func() {
			ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(func() float32 {
				return max(72, c.Size().Get().Height-146)
			})).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
					ui.DynamicOn(dialog.changed.Get, func(_ uint64) {
						switch {
						case confirmation.Loading():
							ui.Text(n.text("common_loading"))
						case confirmation.Failed():
							ui.Text(n.text("privacy_action_failed")).Style(style.TextColor(c.Theme().Danger))
						case dialog.prompt != "":
							decision := confirmation.Decision()
							switch decision.Reason {
							case "scan_incomplete":
								ui.Text(n.text("privacy_scan_incomplete")).Style(style.TextColor(c.Theme().TextMuted))
							case "suspected_sensitive":
								ui.Text(n.text("privacy_scan_suspected")).Style(style.TextColor(c.Theme().TextMuted))
							}
							source := ""
							if decision.SourceApp != nil {
								source = *decision.SourceApp
							}
							ui.Text(strings.ReplaceAll(dialog.prompt, "{source}", n.privacySource(source)))
						}
					})
				})
			})
		}, func() {
			ui.Row().Style(style.Gap(6), style.Wrap(true), style.Justify(style.End)).Children(func() {
				kit.Button(c, controls.CommandOptions{Label: n.text("common_cancel")}).Disabled(busy).OnClick(func() {
					if !busy() {
						dialog.open.Set(false)
					}
				})
				ui.Show(func() bool {
					dialog.changed.Get()
					return !confirmation.Loading() && !confirmation.Failed()
				}, func() {
					kit.Button(c, controls.CommandOptions{Label: n.text("common_confirm"), Primary: true}).Disabled(busy).
						OnClick(func() { n.commitPrivacyDialog(dialog) })
				})
			})
		})
	})
}

func (n *nativeMain) closePrivacyDialog() {
	if dialog := n.privacyDialog; dialog != nil {
		n.privacyDialog = nil
		if dialog.cancel != nil {
			dialog.cancel()
		}
		dialog.open.Set(false)
		n.syncNativeView()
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
	n.syncNativeView()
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
	n.privacyRules.publish()
	session, library := n.session, n.library
	go func() {
		ctx, cancel := context.WithTimeout(session, 4*time.Second)
		defer cancel()
		rules, err := library.PolicyRulesOwned(ctx, request.Params())
		n.updateDialog(session, func() {
			if n.privacyRules.FinishRead(request, n.privacyRuleScope(), rules, err) {
				n.privacyRules.publish()
			}
		})
	}()
}

func (n *nativeMain) drawPrivacyRules(c *ui.Context) {
	rules := &n.privacyRules
	rules.Sync(n.privacyRuleScope())
	if rules.changed == nil {
		rules.changed = ui.NewSignal(uint64(0))
		rules.confirmation = ui.NewSignal(rules.View().Confirmation)
		rules.removing = ui.NewSignal(false)
		rules.focus = ui.NewSignal(false)
	}
	if !rules.View().Started {
		session, scope := n.session, n.privacyRuleScope()
		c.Post(func() {
			if n.session == session && n.privacyRuleScope() == scope && n.settingsPaneVisible("privacy") && !rules.View().Started {
				n.loadPrivacyRules()
			}
		})
	}
	manager := ui.Column().Key("privacy-rule-manager").
		Style(style.ColumnSpan(-1), style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.MinHeight(func() float32 {
			rules.changed.Get()
			if view := rules.View(); !view.Started || view.Loading {
				return rules.height
			}
			return 0
		})).Role(ui.RoleGroup).Label(n.text("privacy_rules_manage")).Focusable().FocusRing(true)
	manager.Draw(func(_ *ui.Painter, bounds ui.Rect) {
		if view := rules.View(); view.Started && !view.Loading && bounds.H > 0 {
			rules.height = bounds.H
		}
	})
	scrollToRules := func() {
		n.focusPrivacyRules = false
		manager.ScrollIntoView(ui.ScrollIntoViewOptions{Align: style.Start})
	}
	if n.focusPrivacyRules {
		manager.AutoFocus()
		scrollToRules()
	}
	ui.Watch(rules.focus.Get, func(requested, _ bool) {
		if requested {
			manager.Focus()
			scrollToRules()
			rules.focus.Set(false)
		}
	})
	manager.Children(func() {
		type ruleLayout struct {
			revision uint64
			columns  int
		}
		ui.DynamicOn(func() ruleLayout {
			return ruleLayout{revision: rules.changed.Get(), columns: settingsColumns(c.Size().Get().Width)}
		}, func(layout ruleLayout) {
			n.drawPrivacyRuleList(c, layout.columns)
		})
	})
}

func (n *nativeMain) drawPrivacyRuleList(c *ui.Context, columns int) {
	form := n.settingsForm()
	rules := n.privacyRules.View()
	var count *int
	if rules.Started && !rules.Loading && !rules.Failed {
		total := len(rules.Rules)
		if runtime.GOOS == "darwin" && total == 0 && !rules.ActionFailed {
			return
		}
		count = &total
	}
	form.ListHeading(c, n.text("privacy_rules_title"), count)
	switch {
	case !rules.Started || rules.Loading:
		ui.Text(n.text("privacy_rules_loading")).Style(style.TextColor(c.Theme().TextMuted))
	case rules.Failed:
		ui.Text(n.text("privacy_rules_load_failed")).Style(style.TextColor(c.Theme().Danger))
		n.settingsForm().Action(c, n.text("privacy_retry"), nil, n.mutating).OnClick(n.loadPrivacyRules)
	case len(rules.Rules) == 0:
		if runtime.GOOS != "darwin" {
			ui.Text(n.text("privacy_rules_empty")).Style(style.TextColor(c.Theme().TextMuted))
		}
	default:
		cards := n.accordionForm(false).Form
		form.CardGrid(c, columns, func() {
			for _, rule := range rules.Rules {
				ui.Column().Key(rule.Id).Style(style.Width(style.Fill)).Children(func() {
					n.drawPrivacyRule(c, cards, rule)
				})
			}
		})
	}
	if rules.ActionFailed {
		ui.Text(n.text("privacy_rules_action_failed")).Style(style.TextColor(c.Theme().Danger))
		n.settingsForm().Action(c, n.text("privacy_retry"), nil, n.mutating).OnClick(n.loadPrivacyRules)
	}
}

func (n *nativeMain) drawPrivacyRule(c *ui.Context, form *patterns.Form, rule protocol.PolicyRuleValue) {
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
	} else if runtime.GOOS == "darwin" {
		scope, prompt = n.text("mac_legacy_rule_paused"), n.text("mac_legacy_rule_confirm")
	}
	authority := n.privacyRuleScope()
	confirm := func(id string) {
		if n.privacyRules.Confirm(authority, id) {
			n.privacyRules.confirmation.Set(n.privacyRules.View().Confirmation)
		}
	}
	// Keep the summary legible on clear canvases. Only mount the metadata
	// and confirmation controls for rows the user actually inspected.
	open := ui.NewSignal(false)
	ui.Watch(open.Get, func(now, previous bool) {
		if previous && !now && n.privacyRules.View().Confirmation == rule.Id {
			confirm("")
		}
	})
	form.Section(c, source+" · "+name, open, nil, func() {
		stamp := time.UnixMilli(rule.CreatedAtMs).Local().Format("2006-01-02 15:04")
		ui.Column().Style(style.Width(style.Fill), style.Gap(5)).Children(func() {
			ui.Text(scope).Style(style.TextColor(style.Palette.Text), style.Wrap(true))
			for _, line := range []string{
				n.text("privacy_rule_identifier") + " " + rule.Id[:min(8, len(rule.Id))],
				n.text("privacy_rule_created") + " " + stamp,
			} {
				ui.Text(line).Style(style.TextColor(style.Palette.TextMuted), style.Wrap(true))
			}
			n.settingsForm().InlineConfirmation(c, controls.InlineConfirmationOptions{
				Open: func() bool { return n.privacyRules.confirmation.Get() == rule.Id }, Label: n.text("privacy_rule_delete_title"),
				Prompt:       strings.ReplaceAll(prompt, "{source}", source),
				TriggerLabel: remove, OnRequest: func() { confirm(rule.Id) },
				DialogActionsOptions: controls.DialogActionsOptions{
					CancelLabel: n.text("cancel"), ConfirmLabel: remove, Busy: func() bool { return n.privacyRules.removing.Get() || n.mutating || n.privacyDialog != nil },
					OnCancel: func() { confirm("") }, OnConfirm: func() { n.removePrivacyRule(rule.Id) },
				},
			})
		})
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
	// Busy state is local to the confirmation. Publishing a new list here
	// would rebuild every card before the request has even left the UI.
	n.privacyRules.syncConfirmation()
	session, library := n.session, n.library
	go func() {
		ctx, cancel := context.WithTimeout(session, 8*time.Second)
		defer cancel()
		result, err := library.RemovePolicyRuleOwned(ctx, request.Params())
		n.updateDialog(session, func() {
			n.mutating = false
			accepted := n.privacyRules.FinishRemoval(request, n.privacyRuleScope(), err)
			n.privacyRules.syncConfirmation()
			if err != nil {
				if accepted {
					n.privacyRules.publish()
				}
				return
			}
			if accepted {
				n.notice = n.text("privacy_feedback_done")
			}
			if current := n.history.State(); current.ServiceInstanceId != result.State.ServiceInstanceId || current.PrivacyEpoch != result.State.PrivacyEpoch {
				n.refreshPrivacyPresentation(result.State)
			} else if accepted && n.settingsPaneVisible("privacy") {
				n.loadPrivacyRules()
			}
		})
	}()
}

func (n *nativeMain) drawPrivacyDetection(c *ui.Context) {
	n.drawSourceExclusions(c)
	detectionLabel := n.text("privacy_protection_kinds")
	open := ui.NewSignal(n.privacyKindsOpen)
	ui.Watch(open.Get, func(current, _ bool) { n.privacyKindsOpen = current })
	n.settingsForm().Disclosure(c, detectionLabel, open, func() {
		const key = "app.privacy_protection_kinds"
		readSelection := func() []string {
			raw := n.displayedSetting(key, "phone,idcard,email,secret,password")
			var kinds []string
			for _, id := range strings.Split(raw, ",") {
				if id = strings.TrimSpace(id); id != "" {
					kinds = append(kinds, id)
				}
			}
			return kinds
		}
		selected := readSelection()
		labels := []struct{ id, label string }{
			{"phone", n.text("privacy_kind_phone")},
			{"idcard", n.text("privacy_kind_idcard")},
			{"email", n.text("privacy_kind_email")},
			{"secret", n.text("privacy_kind_secret")},
			{"password", n.text("privacy_kind_password")},
		}
		options := make([]controls.SwitchOption, 0, len(labels))
		for _, kind := range labels {
			options = append(options, controls.SwitchOption{
				ID: kind.id, Label: kind.label, Checked: ui.NewSignal(slices.Contains(selected, kind.id)),
			})
		}
		ui.Column().Key("privacy-detection-options").Style(style.Width(style.Fill)).Children(func() {
			n.settingsForm().SwitchGroup(c, controls.SwitchGroupOptions{
				Label: detectionLabel, Options: options, Disabled: n.preferenceUnavailable(key),
				OnChange: func(value string, checked bool) {
					reconcile := func() {
						selected = readSelection()
						for _, option := range options {
							option.Checked.Set(slices.Contains(selected, option.ID))
						}
					}
					if n.library == nil || n.preferenceUnavailable(key) {
						reconcile()
						return
					}
					selected = slices.DeleteFunc(selected, func(id string) bool { return id == value })
					if checked {
						selected = append(selected, value)
					}
					encoded := strings.Join(selected, ",")
					session, library := n.session, n.library
					n.savePreference(key, encoded, 4*time.Second, func(ctx context.Context, epoch uint64) error {
						return library.SetSetting(ctx, key, encoded, epoch)
					}, func(error) { n.updateDialog(session, reconcile) })
				},
			})
		})
	})
	n.drawCustomPrivacyRules(c)
}

func (n *nativeMain) drawCustomPrivacyRules(c *ui.Context) {
	label := n.text("privacy_protection_custom_rules")
	row := ui.Column().Key(customPrivacySetting).
		Style(style.ColumnSpan(-1), style.Width(style.Fill), style.MinWidth(0), style.Gap(5))
	draft := &n.customPrivacyRules
	binding := n.privacyText(draft, customPrivacySetting)
	disabled := n.session == nil || draft.Instance == "" || n.mutating
	open := ui.NewSignal(n.privacyCustomOpen)
	ui.Watch(open.Get, func(current, _ bool) { n.privacyCustomOpen = current })
	row.Children(func() {
		n.settingsForm().Disclosure(c, label, open, func() {
			ui.Column().Key("privacy-pattern-editor").Style(style.Width(style.Fill), style.Gap(5)).Children(func() {
				field := n.settingsForm().ResizableTextArea(c, binding.value, controls.FieldOptions{
					Label: label, Placeholder: n.text("privacy_protection_custom_rules_placeholder"), ReadOnly: disabled,
				}, patterns.IndentedTextArea)
				if runtime.GOOS != "darwin" {
					field.Element.Tooltip(n.text("privacy_rules_custom_patterns_hint"))
				}
				n.bindPrivacyText(customPrivacySetting, draft, binding, field, privacyTextDelay)
				n.drawPrivacyTextRetry(c, draft, binding, disabled)
			})
		})
	})
}
