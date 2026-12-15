package main

import (
	"context"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/profilemove"
)

func (n *nativeMain) profileSettings(c *ui.Context) {
	ready := nativeSettingsValue(n, func() bool { return n.session != nil && n.history.State().ServiceInstanceId != "" })
	profile := nativeSettingsValue(n, n.profile.View)
	mutating := nativeSettingsValue(n, func() bool { return n.mutating })
	private := nativeSettingsValue(n, func() bool { return n.private })
	needsProfile := func() bool {
		state := profile.Get()
		return ready.Get() && state.Directory == "" && !state.Reading && !state.ReadFailed
	}
	ui.Watch(needsProfile, func(needed, _ bool) {
		if needed {
			n.loadProfileSettings()
		}
	})
	path := func() string {
		state := profile.Get()
		if state.Reading {
			return n.text("common_loading")
		}
		if state.ReadFailed {
			return n.text("native_profile_read_failed")
		}
		return profileDisplayPath(state.Directory)
	}
	formActions := n.settingsForm()
	if runtime.GOOS == "darwin" {
		n.platformHint("mac-profile", n.text("mac_profile_hint"))
	}
	formActions.Readout(c, n.text("data_path"), path, func() {
		ui.Show(func() bool { return profile.Get().RestartPending }, func() {
			formActions.Action(c, n.text("common_retry"), nil, false).
				Disabled(func() bool { return profile.Get().Busy }).OnClick(func() {
				if n.profile.BeginRestart() {
					n.notice = n.text("processing")
					n.syncNativeView()
					go n.restartProfile(n.window, n.language())
				}
			})
		}, func() {
			ui.Show(func() bool { return profile.Get().ReadFailed }, func() {
				formActions.Action(c, n.text("common_retry"), nil, false).
					Disabled(func() bool { return !ready.Get() || mutating.Get() }).OnClick(n.loadProfileSettings)
			})
			disabled := func() bool { return !ready.Get() || mutating.Get() || profile.Get().Directory == "" }
			// The signed Darwin launcher and the Keychain identity use the
			// same fixed profile. Opening that directory is supported.
			if runtime.GOOS != "darwin" {
				formActions.Action(c, n.text("change_app"), nil, false).
					Disabled(func() bool { return disabled() || private.Get() }).OnClick(n.chooseProfileDirectory)
			}
			formActions.Action(c, n.text("open_folder"), nil, false).
				Disabled(disabled).OnClick(n.openProfileDirectory)
		})
	})
}

func profileDisplayPath(path string) string {
	if len(path) > 8 && strings.EqualFold(path[:8], "\\\\?\\UNC\\") {
		return "\\\\" + path[8:]
	}
	if len(path) > 6 && strings.HasPrefix(path, "\\\\?\\") && path[5:7] == ":\\" {
		return path[4:]
	}
	return path
}

func (n *nativeMain) loadProfileSettings() {
	if n.session == nil {
		return
	}
	request := n.profile.BeginRead()
	if request == nil {
		return
	}
	n.syncNativeView()
	session := n.session
	go func() {
		ctx, cancel := context.WithTimeout(session, 5*time.Second)
		defer cancel()
		known, err := n.library.ProfileInfo(ctx)
		n.updateIfChanged(session, func() bool {
			return n.profile.FinishRead(request, known.DataDirectory, known.DatabaseSchemaVersion, err) &&
				(n.settingsPaneVisible("data") || n.settingsPaneVisible("about"))
		})
	}()
}

func (n *nativeMain) openProfileDirectory() {
	if n.session == nil || n.mutating {
		return
	}
	session := n.session
	n.mutating, n.notice = true, ""
	n.syncNativeView()
	go func() {
		ctx, cancel := context.WithTimeout(session, 5*time.Second)
		defer cancel()
		err := n.library.OpenDataFolder(ctx)
		n.update(session, func() {
			n.mutating = false
			if err != nil {
				n.notice = n.text("native_profile_open_failed")
			}
		})
	}()
}

func (n *nativeMain) chooseProfileDirectory() {
	if n.session == nil || n.mutating || n.private || n.window == nil {
		return
	}
	state := n.history.State()
	selection := n.profile.BeginSelection(profilemove.Authority{Instance: state.ServiceInstanceId, Epoch: state.PrivacyEpoch})
	if selection == nil {
		return
	}
	n.mutating, n.notice = true, ""
	n.syncNativeView()
	session, window, language := n.session, n.window, n.language()
	endDialog := n.shell.beginNativeDialog(window)
	go func() {
		title := language.text("change_data_path")
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: window, Title: title, Directory: true,
		})
		var directory string
		if err == nil && len(paths) != 0 && session.Err() == nil && !sameProfileDirectory(selection.CurrentDirectory, paths[0]) {
			message := strings.ReplaceAll(language.text("data_move_confirm"), "{path}", profileDisplayPath(paths[0]))
			result, confirmError := mygo.Dialog.Message(mygo.MessageOptions{
				Parent: window, Title: title, Message: message, Type: mygo.MessageWarning,
				Buttons:       []string{language.text("common_confirm"), language.text("common_cancel")},
				DefaultButton: 1, CancelButton: 1,
			})
			err = confirmError
			if err == nil && result.Button == 0 {
				directory = paths[0]
			}
		}
		endDialog()
		n.update(session, func() {
			n.mutating = false
			var authority profilemove.Authority
			if !n.private && n.settingsPaneVisible("data") {
				state := n.history.State()
				authority = profilemove.Authority{Instance: state.ServiceInstanceId, Epoch: state.PrivacyEpoch}
			}
			move := n.profile.FinishSelection(selection, directory, authority)
			if err != nil {
				n.notice = n.text("native_profile_picker_failed")
			}
			if move == nil {
				return
			}
			n.stopSession()
			n.notice = n.text("processing")
			go n.moveProfile(window, language, move)
		})
	}()
}

func sameProfileDirectory(current, selected string) bool {
	from, fromErr := os.Stat(current)
	to, toErr := os.Stat(selected)
	return fromErr == nil && toErr == nil && os.SameFile(from, to)
}

func (n *nativeMain) moveProfile(window *mygo.Window, language nativeLanguage, move *profilemove.Move) {
	// The move stops the old Service. Keep the resident request alive across that cutover.
	reconnect, err := n.shell.MoveProfile(context.Background(), move.Directory, move.Authority.Instance, move.Authority.Epoch)
	if err != nil {
		message := strings.ReplaceAll(language.text("data_move_failed"), "{e}", err.Error())
		n.profileMessage(window, language, message, mygo.MessageError)
		window.Update(func() {
			if n.profile.FinishMove(move, err) {
				n.prepare(n.resume)
				n.notice = message
				n.syncNativeView()
			}
		})
		return
	}
	message := language.text("data_move_success")
	if reconnect {
		message = language.text("data_move_reconnect")
	}
	window.Update(func() {
		if n.profile.FinishMove(move, nil) && n.profile.BeginRestart() {
			n.notice = message
			n.syncNativeView()
			go func() {
				n.profileMessage(window, language, message, mygo.MessageInfo)
				n.restartProfile(window, language)
			}()
		}
	})
}

func (n *nativeMain) restartProfile(window *mygo.Window, language nativeLanguage) {
	if err := n.shell.RelaunchProfile(context.Background()); err != nil {
		message := language.text("data_move_retry") + "\n" + err.Error()
		n.profileMessage(window, language, message, mygo.MessageWarning)
		window.Update(func() {
			n.profile.RestartFailed()
			n.notice = message
			n.syncNativeView()
		})
	}
}

func (n *nativeMain) profileMessage(window *mygo.Window, language nativeLanguage, message string, kind mygo.MessageType) {
	if window.IsDestroyed() || !window.IsVisible() {
		return
	}
	endDialog := n.shell.beginNativeDialog(window)
	defer endDialog()
	_, _ = mygo.Dialog.Message(mygo.MessageOptions{
		Parent: window, Title: language.text("notice"), Message: message, Type: kind,
		Buttons: []string{language.text("common_confirm", "OK")},
	})
}
