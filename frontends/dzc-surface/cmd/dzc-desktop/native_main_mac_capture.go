package main

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
)

// A previous Mac build or an imported profile may contain policies which
// cannot be evaluated against the general pasteboard. Never clear them just
// because their creation controls are hidden.
func (n *nativeMain) checkMacSourceRules() {
	session, library, scope := n.session, n.library, n.privacyRuleScope()
	go func() {
		ctx, cancel := context.WithTimeout(session, 4*time.Second)
		defer cancel()
		rules, err := library.PolicyRulesOwned(ctx, protocol.DesktopPolicyParams{ServiceInstanceId: scope.Instance, ExpectedEpoch: scope.Epoch})
		paused := slices.ContainsFunc(rules, func(rule protocol.PolicyRuleValue) bool {
			return rule.Kind != "exact_exception"
		})
		n.updateIfChanged(session, func() bool {
			if scope != n.privacyRuleScope() {
				return false
			}
			if err != nil {
				n.notice = n.text("privacy_rules_load_failed")
				return true
			}
			changed := n.macSourceRules != paused
			n.macSourceRules = paused
			return changed
		})
	}()
}

func (n *nativeMain) macCaptureRecovery(c *ui.Context) {
	status := n.presentation.status
	ui.Show(func() bool { s := status.Get(); return !s.private && s.macSourceRules }, func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(4, 8), style.Gap(8)).Children(func() {
			ui.Text(n.text("mac_legacy_rule_paused")).Role(ui.RoleStatus).Style(style.Grow(1), style.Wrap(true))
			n.mainInputs().Button(c, controls.CommandOptions{Label: n.text("privacy_rules_manage")}).
				OnClick(n.viewAction(n.showPrivacyRuleManager))
		})
	})
	ui.Show(func() bool { s := status.Get(); return !s.private && !s.macSourceRules && s.sourcePaused }, func() {
		open := ui.NewSignal(false)
		var request protocol.CaptureSettingParams
		ui.Column().Style(style.Width(style.Fill), style.Padding(4, 8), style.Gap(4)).Children(func() {
			ui.Text(n.text("mac_legacy_capture_paused")).Role(ui.RoleStatus).Style(style.Wrap(true))
			n.settingsForm().InlineConfirmation(c, controls.InlineConfirmationOptions{
				Open: open.Get, Label: n.text("mac_resume_capture"), TriggerLabel: n.text("mac_resume_capture"),
				Prompt: n.text("mac_resume_capture_confirm"),
				OnRequest: func() {
					if n.preferenceUnavailable(sourceExclusionsSetting) {
						return
					}
					n.focusForInteraction()
					scope, previous := n.privacyRuleScope(), n.preferences[sourceExclusionsSetting]
					request = protocol.CaptureSettingParams{ServiceInstanceId: scope.Instance, ExpectedEpoch: scope.Epoch,
						Key: sourceExclusionsSetting, Value: "", ExpectedValue: &previous}
					open.Set(true)
				},
				DialogActionsOptions: controls.DialogActionsOptions{
					CancelLabel: n.text("common_cancel"), ConfirmLabel: n.text("mac_clear_and_resume"),
					Busy:     func() bool { s := status.Get(); return !s.connected || s.sourceSaving },
					OnCancel: func() { open.Set(false) },
					OnConfirm: n.viewAction(func() {
						if !open.Peek() {
							return
						}
						open.Set(false)
						n.resumeMacCapture(request)
					}),
				},
			})
		})
	})
}

func (n *nativeMain) resumeMacCapture(request protocol.CaptureSettingParams) {
	scope := n.privacyRuleScope()
	if n.library == nil || n.private || n.macSourceRules || n.preferenceUnavailable(sourceExclusionsSetting) ||
		request.ServiceInstanceId != scope.Instance || request.ExpectedEpoch != scope.Epoch ||
		request.Key != sourceExclusionsSetting || request.Value != "" || request.ExpectedValue == nil ||
		strings.TrimSpace(*request.ExpectedValue) == "" || n.preferences[sourceExclusionsSetting] != *request.ExpectedValue {
		return
	}
	library := n.library
	n.savePreference(request.Key, request.Value, privacyTextTimeout, func(ctx context.Context, _ uint64) error {
		return library.SavePrivacyText(ctx, request)
	}, nil)
}
