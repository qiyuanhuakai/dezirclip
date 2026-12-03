package main

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/profilemove"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

func (n *nativeMain) profileSettings(c *ui.Context) {
	profile := n.profile.View()
	ready := n.session != nil && n.history.State().ServiceInstanceId != ""
	if ready && profile.Directory == "" && !profile.Reading && !profile.ReadFailed {
		n.loadProfileSettings()
		profile = n.profile.View()
	}
	path := profileDisplayPath(profile.Directory)
	if profile.Reading {
		path = n.text("common_loading")
	} else if profile.ReadFailed {
		path = n.text("native_profile_read_failed")
	}
	kit := n.mainKit()
	kit.SettingsDataPath(c, n.text("data_path"), path, func() {
		if profile.RestartPending {
			if kit.SettingsDataAction(c, n.text("common_retry"), "", profile.Busy).Clicked() && n.profile.BeginRestart() {
				n.notice = n.text("processing")
				window, language := n.window, n.language()
				go n.restartProfile(window, language)
			}
			return
		}
		if profile.ReadFailed {
			if kit.SettingsDataAction(c, n.text("common_retry"), "", !ready || n.mutating).Clicked() {
				n.loadProfileSettings()
			}
		}
		disabled := !ready || n.mutating || profile.Directory == ""
		if kit.SettingsDataAction(c, n.text("change_app"), "", disabled || n.private).Clicked() {
			n.chooseProfileDirectory()
		}
		if kit.SettingsDataAction(c, n.text("open_folder"), "", disabled).Clicked() {
			n.openProfileDirectory()
		}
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
	session, window, language := n.session, n.window, n.language()
	endDialog := n.beginProfileDialog(window)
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
		})
	}
}

func (n *nativeMain) profileMessage(window *mygo.Window, language nativeLanguage, message string, kind mygo.MessageType) {
	if window.IsDestroyed() || !window.IsVisible() {
		return
	}
	endDialog := n.beginProfileDialog(window)
	defer endDialog()
	_, _ = mygo.Dialog.Message(mygo.MessageOptions{
		Parent: window, Title: language.text("notice"), Message: message, Type: kind,
		Buttons: []string{language.text("common_confirm", "OK")},
	})
}

func (n *nativeMain) beginProfileDialog(window *mygo.Window) func() {
	n.shell.dock.dialogs.Add(1)
	mygo.RunOnMain(func() { platform.SetHistoryBehindDialog(window, true) })
	return func() {
		mygo.RunOnMain(func() { platform.SetHistoryBehindDialog(window, false) })
		n.shell.dock.dialogs.Add(-1)
	}
}
