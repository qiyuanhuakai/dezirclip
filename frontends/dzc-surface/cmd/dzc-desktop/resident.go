package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/MoeForge/moego/json"
	"io"
	"log"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/screencapture"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/winv"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/buildinfo"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	desktopruntime "github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/runtime"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/surfaces/quickpaste"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/surfaces/screenshot"
)

// Parent and child use inherited pipes for window lifecycle, and authenticate
// separately to Rust.
func runResident(owner *client.Client, minimized bool, activation string, updateWindowPipe *os.File) error {
	var present func(string)
	diagnostics := newDesktopDiagnostics(owner, "resident")
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	relaunch := false
	relaunchCommand := "show"
	var profileNext *profileReplacement
	var mainChild *exec.Cmd
	var mainDone <-chan struct{}
	var update *mygoUpdateHandoff
	var updateLanguage nativeLanguage
	failUpdate := func(event string, err error) {
		if update == nil {
			return
		}
		diagnostics.record(event, 0, err)
		handoff := update
		update = nil
		handoff.abort()
		if handoff.reportFailure != nil {
			handoff.reportFailure(updateLanguage.text("updater_error_install"))
		}
	}
	defer func() {
		if profileNext != nil {
			profileNext.close()
		}
		if update != nil {
			update.abort()
		}
	}()
	mygo.App.WhenReady(func() {
		initializeSystemLanguage()
		mygo.App.OnWindowAllClosed(func() {})
		updateChecks := make(map[string]*nativeUpdateCheck)
		mainVisible := false
		refreshMemory := installMemoryPolicy(func() bool { return mainVisible })
		stopping, migrating, moved := false, false, false
		var pending *client.MoveRecovery
		recorder := &shortcutRecording{post: mygo.RunOnMain}
		registered := make(map[string]bool)
		mainKeys := residentMainShortcuts{registered: registered, unregister: unregisterMainShortcut}
		activationContext, cancelActivation := context.WithCancel(context.Background())
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) { cancelActivation() })
		mainKeys.read = func() (map[string]string, error) { return readMainShortcuts(activationContext, owner) }
		mainPressed := func(key string) {
			if !recorder.offer(key) {
				if present == nil {
					// The ready callback is still constructing the other panels.
					if activation == "" {
						activation = "show"
					}
					return
				}
				if runtime.GOOS == "windows" {
					// All main bindings share Win+V's wake semantics. An
					// activation received while hidden must remain a show
					// even if a slow Host probe or renderer delays delivery.
					present(mainShortcutIntent(mainVisible))
				} else {
					present("toggle")
				}
			}
		}
		if needsWinVRecovery() {
			mainKeys.recoveryShell = winVDesktopReady()
			mainKeys.startRecovery = func() (func(), error) {
				return startWinVRecovery(func() { mainPressed(winv.Binding) })
			}
		}
		mainKeys.register = func(key string) error {
			err := registerMainShortcut(key, func() { mainPressed(key) })
			if err != nil && runtime.GOOS == "windows" && key == winv.Binding {
				return winv.ErrClaim
			}
			return err
		}
		if runtime.GOOS == "windows" {
			mainKeys.post = func(apply func()) {
				if activationContext.Err() == nil {
					mygo.RunOnMain(func() {
						if activationContext.Err() == nil && !stopping && !migrating && !moved && pending == nil && !relaunch {
							apply()
						}
					})
				}
			}
		}
		// Bind the Windows main shortcut before probing screenshot support
		// and the other panels, which may need several independent Host calls.
		var startupSettings map[string]string
		if runtime.GOOS == "windows" {
			startupSettings = mainKeys.refresh()
		}
		panel := quickpaste.NewDesktopPanel(owner, placeWindowAtCursor)
		selector := screenshot.New(owner)
		selector.SetDiagnostic(func(event string, err error) { diagnostics.record(event, 0, err) })
		var tray residentTray
		var trayVisible bool
		var setTrayVisible func(bool) error
		pinnedCount := 0
		var pinnedStyle nativeSurfaceAppearance
		updatePinnedStyle := func(resolved nativeSurfaceAppearance) {
			pinnedStyle = resolved
			refreshPinnedAppearance(owner, resolved)
		}
		var commands io.WriteCloser
		var pendingFailure desktopActionFailure
		reportFailure := func(reason desktopActionFailure) {
			pendingFailure = reason
			if commands != nil && json.NewEncoder(commands).Encode(residentReply{ActionFailure: reason}) == nil {
				pendingFailure = 0
			}
		}
		if platform.NativeWayland() {
			selector.SetShortcutFailureListener(func() { reportFailure(captureShortcutFailure) })
			panel.SetInsertFailureListener(func() { reportFailure(pasteShortcutFailure) })
			platform.WatchShortcutBindings(func(bindings map[string]string) {
				if commands != nil {
					_ = json.NewEncoder(commands).Encode(residentReply{ShortcutBindings: &bindings})
				}
			})
		}
		publishRegionLayer := func(active bool) {
			if commands != nil {
				_ = json.NewEncoder(commands).Encode(residentReply{RegionLayer: &active})
			}
		}
		// Layer-shell does not guarantee the stacking order of two overlay
		// surfaces. Let history yield while either transient surface is live,
		// including when the renderer starts after the picker.
		var pickerLayer bool
		if platform.NativeWayland() {
			panel.SetLayerListener(func(active bool) {
				if pickerLayer != active {
					pickerLayer = active
					publishRegionLayer(active || selector.RegionLayerActive())
				}
			})
		}
		selector.SetRegionLayerListener(func(active bool) { publishRegionLayer(active || pickerLayer) })
		var updateStatus *residentUpdateStatus
		updateInProgress := func() bool {
			return updateStatus != nil && updateStatus.Progress.Phase != updateNotInstalling
		}
		publishUpdate := func(status residentUpdateStatus) {
			updateStatus = &status
			if commands != nil {
				_ = json.NewEncoder(commands).Encode(residentReply{UpdateStatus: updateStatus})
			}
		}
		mainPID := 0
		panel.SetShortcutRecorder(recorder.offer)
		selector.SetShortcutRecorder(recorder.offer)
		closing := false
		reopen := ""
		searchKeys := make(map[string]bool)
		var privacyKey string
		clearPrivacyShortcut := func() {
			if privacyKey != "" {
				unregisterMainShortcut(privacyKey)
				privacyKey = ""
			}
		}
		refreshPrivacyShortcut := func(settings map[string]string) {
			if !platform.NativeWayland() || settings == nil {
				return
			}
			key := typedShortcutChord(settings["app.privacy_session_hotkey"])
			if key == "MouseMiddle" {
				key = ""
			}
			if key == privacyKey {
				return
			}
			clearPrivacyShortcut()
			if key == "" {
				return
			}
			if err := registerMainShortcut(key, func() {
				if privacyKey == key && !recorder.offer(key) {
					present(togglePrivacyActivation)
				}
			}); err != nil {
				log.Printf("Privacy shortcut unavailable: %v", err)
			} else {
				privacyKey = key
			}
		}
		pasteKeys := map[string]map[string]bool{"app.sequential_hotkey": {}, "app.rich_paste_hotkey": {}}
		pasteBusy := false
		startPaste := func(rich bool) {
			if pasteBusy || stopping || migrating || moved || pending != nil || relaunch {
				return
			}
			var work func() error
			if platform.NativeWayland() {
				// AT-SPI target discovery can wait for a separate application.
				work = func() error {
					perform, err := application.PrepareShortcutPaste(owner, rich)
					if err != nil {
						return err
					}
					return perform()
				}
			} else {
				perform, err := application.PrepareShortcutPaste(owner, rich)
				if err != nil {
					log.Printf("Paste shortcut target unavailable: %v", err)
					reportFailure(pasteShortcutFailure)
					return
				}
				work = perform
			}
			pasteBusy = true
			go func() {
				err := work()
				if err != nil {
					log.Printf("Paste shortcut failed: %v", err)
				}
				mygo.RunOnMain(func() {
					pasteBusy = false
					if err != nil {
						reportFailure(pasteShortcutFailure)
					}
				})
			}()
		}
		// AppImages through 0.3.3 can keep these X11 grabs until the new
		// window is visible. Only a failed registration during that handoff
		// warrants a second look at the current settings.
		var retryUpdateKeys bool
		var updateKeyTimer *time.Timer
		registrationFailure := func(action string, err error) {
			if updateWindowPipe != nil && !platform.NativeWayland() {
				retryUpdateKeys = true
				return
			}
			if updateKeyTimer == nil {
				log.Printf("%s shortcut unavailable: %v", action, err)
			}
		}
		releaseKeys := func() {
			mainKeys.cancel()
			mainKeys.endRecovery()
			releaseResidentHotkeys(registered, searchKeys, pasteKeys, unregisterMainShortcut)
			clearPrivacyShortcut()
		}
		registerPaste := func(setting, key string) error {
			return registerMainShortcut(key, func() {
				if !recorder.offer(key) {
					startPaste(setting == "app.rich_paste_hotkey")
				}
			})
		}
		refreshPaste := func(settings map[string]string) {
			if settings == nil {
				return
			}
			for setting, fallback := range map[string]string{"app.sequential_hotkey": "Alt+V", "app.rich_paste_hotkey": "Ctrl+Shift+Z"} {
				if platform.NativeWayland() && setting == "app.rich_paste_hotkey" {
					continue
				}
				key, found := settings[setting]
				if !found {
					key = fallback
				}
				if platform.NativeWayland() && settings["app.sequential_mode"] != "true" {
					key = ""
				}
				if err := changeMainHotkeys(pasteKeys[setting], key, func(key string) error { return registerPaste(setting, key) }, unregisterMainShortcut, func() error { return nil }); err != nil {
					registrationFailure("Paste", err)
				}
			}
		}
		reachable := func() bool {
			return len(registered) > 0 || len(searchKeys) > 0 || (trayVisible && tray != nil && tray.Available())
		}
		updateDatabase, _ := owner.DesktopDatabase()
		checkingUpdates := make(map[string]bool)
		canQuitIdle := func() bool {
			return !stopping && !migrating && !moved && pending == nil && !relaunch && commands == nil &&
				pinnedCount == 0 && !updateInProgress() && len(checkingUpdates) == 0 &&
				!reachable() && !panel.HasShortcut() && !selector.HasShortcut()
		}
		checkUpdate := func(channel string, automatic bool) bool {
			if stopping || migrating || moved || pending != nil || relaunch || updateInProgress() || checkingUpdates[channel] {
				return false
			}
			checkingUpdates[channel] = true
			if !automatic && updateStatus != nil && updateStatus.Failure != "" {
				publishUpdate(residentUpdateStatus{})
			}
			go func() {
				ctx, cancel := context.WithTimeout(activationContext, 50*time.Second)
				defer cancel()
				check, err := checkResidentUpdate(ctx, updateDatabase, channel, automatic)
				mygo.RunOnMain(func() {
					delete(checkingUpdates, channel)
					if stopping {
						return
					}
					if err != nil {
						check = failedResidentUpdateCheck(channel, buildinfo.Version, err, time.Now())
					}
					if check != nil {
						updateChecks[channel] = check
					}
					reply := residentReply{UpdateCheck: check, UpdateChannel: channel}
					if automatic && check != nil {
						diagnostics.record("automatic-update-checked", 0, err)
					}
					if commands != nil {
						_ = json.NewEncoder(commands).Encode(reply)
					}
				})
			}()
			return true
		}
		var updateTimer *time.Timer
		var automaticChannel string
		var updateGeneration uint64
		var scheduleUpdate func(time.Duration)
		scheduleUpdate = func(delay time.Duration) {
			generation := updateGeneration
			updateTimer = time.AfterFunc(delay, func() {
				mygo.RunOnMain(func() {
					if stopping || generation != updateGeneration {
						return
					}
					checkUpdate(automaticChannel, true)
					scheduleUpdate(time.Hour)
				})
			})
		}
		configureAutomaticUpdate := func(settings map[string]string) {
			channel := ""
			if settings[protocol.SettingUpdateAutoCheck] == "true" {
				channel = nativeUpdateChannel(buildinfo.Version, settings[protocol.SettingUpdateChannel])
			}
			if channel == automaticChannel {
				return
			}
			automaticChannel = channel
			updateGeneration++
			if updateTimer != nil {
				updateTimer.Stop()
				updateTimer = nil
			}
			if channel != "" {
				scheduleUpdate(nativeUpdateStartupDelay)
			}
		}
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
			if updateTimer != nil {
				updateTimer.Stop()
			}
		})
		activating := false
		activationCommand := ""
		activationStarted := time.Time{}
		registerSearch := func(key string) error {
			return registerMainShortcut(key, func() {
				if !recorder.offer(key) {
					present("search")
				}
			})
		}
		refreshSearch := func(settings map[string]string) {
			if settings == nil {
				return
			}
			key, found := settings["app.search_hotkey"]
			if !found {
				key = "Alt+F"
			}
			if err := changeMainHotkeys(searchKeys, key, registerSearch, unregisterMainShortcut, func() error { return nil }); err != nil {
				registrationFailure("Search", err)
			}
		}
		recheckUpdateKeys := func() {
			if !retryUpdateKeys {
				return
			}
			retryUpdateKeys = false
			updateKeyTimer = time.AfterFunc(1500*time.Millisecond, func() {
				if activationContext.Err() != nil {
					return
				}
				mygo.RunOnMain(func() {
					updateKeyTimer = nil
					if stopping || migrating || moved || pending != nil || relaunch || activationContext.Err() != nil {
						return
					}
					settings := mainKeys.refresh()
					refreshSearch(settings)
					refreshPaste(settings)
				})
			})
		}
		reportProfileFailure := func(report func(error), err error) {
			if report != nil {
				report(err)
			} else {
				_, _ = mygo.Dialog.Message(mygo.MessageOptions{Title: "DezirClip", Message: "Data moved. Reopen DezirClip from the tray or its shortcut to retry.\n" + err.Error(), Buttons: []string{"OK"}})
			}
		}
		restartMovedProfile := func(report func(error)) {
			if profileNext == nil {
				next, err := startProfileReplacement(executable)
				if err != nil {
					reportProfileFailure(report, err)
					return
				}
				profileNext = next
			}
			relaunch, closing = true, true
			if report != nil {
				report(nil)
			}
			if commands == nil {
				mygo.App.Quit()
			} else {
				_, _ = io.WriteString(commands, "rebuild\n")
			}
		}
		reconnect := func(report func(error)) {
			migrating = true
			receipt := pending
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
				defer cancel()
				err := receipt.Reconnect(ctx)
				mygo.RunOnMain(func() {
					migrating = false
					if err != nil {
						reportProfileFailure(report, err)
						return
					}
					pending, moved = nil, true
					restartMovedProfile(report)
				})
			}()
		}
		presentReady := func(command string) {
			if stopping || migrating || moved {
				return
			}
			if pending != nil {
				reconnect(nil)
				return
			}
			switch command {
			case quickPasteActivation:
				activationStarted = time.Time{}
				panel.ShowDesktop()
				return
			case togglePrivacyActivation:
				activationStarted = time.Time{}
				go func() {
					ctx, cancel := context.WithTimeout(activationContext, 5*time.Second)
					defer cancel()
					var state protocol.PrivacyState
					if err := owner.DesktopCall(ctx, protocol.MethodPrivacyToggle, protocol.EmptyParams{}, "PrivacyState", &state); err != nil {
						log.Printf("Could not toggle the privacy session: %v", err)
						mygo.RunOnMain(func() { reportFailure(privacyShortcutFailure) })
					}
				}()
				return
			case screenshotActivation, regionScreenshotActivation:
				activationStarted = time.Time{}
				selector.TriggerShortcut(command == screenshotActivation)
				return
			}
			if commands != nil {
				if closing {
					if reopen != "settings" {
						reopen = command
					}
					return
				}
				if err := grantMainFocus(mainPID); err != nil {
					log.Printf("Main activation permission unavailable: %v", err)
				}
				if _, err := io.WriteString(commands, command+"\n"); err != nil {
					if reopen != "settings" {
						reopen = command
					}
					log.Printf("Main window unavailable: %v", err)
				}
				return
			}
			child := exec.Command(executable, mainLaunchArguments(owner.Hello().State.ServiceInstanceId, command)...)
			child.Stderr = os.Stderr
			input, err := child.StdinPipe()
			if err != nil {
				log.Print(err)
				return
			}
			events, err := child.StdoutPipe()
			if err != nil {
				input.Close()
				log.Print(err)
				return
			}
			if err := child.Start(); err != nil {
				input.Close()
				events.Close()
				log.Print(err)
				return
			}
			commands = input
			if pendingFailure != 0 {
				reportFailure(pendingFailure)
			}
			platform.PublishShortcutBindings()
			if selector.RegionLayerActive() || pickerLayer {
				publishRegionLayer(true)
			}
			mainChild = child
			done := make(chan struct{})
			mainDone = done
			mainPID = child.Process.Pid
			if err := grantMainFocus(mainPID); err != nil {
				log.Printf("New main activation permission unavailable: %v", err)
			}
			if command == "tray-show" {
				if _, err := io.WriteString(input, command+"\n"); err != nil {
					log.Printf("Main window unavailable: %v", err)
					reopen = command
				}
			}
			go func() {
				scanner := desktopruntime.NewResidentScanner(events)
				for scanner.Scan() {
					line := scanner.Text()
					if value, found := strings.CutPrefix(line, "tray-show:"); found {
						if request, err := strconv.ParseUint(value, 10, 64); err == nil && request > 0 {
							mygo.RunOnMain(func() { present(line) })
						}
						continue
					}
					if strings.HasPrefix(line, "{") {
						var request residentRequest
						if json.Unmarshal([]byte(line), &request) == nil && request.ID != 0 {
							mygo.RunOnMain(func() {
								reply := func(err error) {
									response := residentReply{ID: request.ID, Success: err == nil}
									if err != nil {
										response.Error = err.Error()
										if request.Operation == "recording" {
											log.Printf("Shortcut recording transition failed (enabled=%t): %v", !request.Disabled, err)
										}
									}
									_ = json.NewEncoder(input).Encode(response)
								}
								if stopping || migrating || commands != input || ((moved || pending != nil) && request.Operation != "relaunch-profile") {
									reply(fmt.Errorf("main window closed"))
									return
								}
								switch request.Operation {
								case "quit-wayland":
									if !platform.NativeWayland() || closing || relaunch || pasteBusy || updateInProgress() {
										reply(errors.New("desktop busy"))
										return
									}
									reply(nil)
									mygo.App.Quit()
								case "update-check":
									channel := request.UpdateChannel
									if channel != "stable" && channel != "preview" {
										reply(fmt.Errorf("update_invalid_endpoint"))
										break
									}
									if request.UpdateNow && (!checkingUpdates[channel] && !checkUpdate(channel, false)) {
										reply(errors.New("update_busy"))
										break
									}
									check := updateChecks[channel]
									if !check.ValidFor(channel, buildinfo.Version, time.Now()) {
										check = nil
									}
									response := residentReply{ID: request.ID, Success: true, UpdateChannel: channel,
										UpdateCheck: check, UpdateChecking: checkingUpdates[channel], UpdateStatus: updateStatus}
									_ = json.NewEncoder(input).Encode(response)
								case "install-update":
									if pasteBusy || closing || relaunch || updateInProgress() {
										reply(errors.New("update_busy"))
										break
									}
									target, support := mygoUpdateTarget()
									if target == "" {
										reply(errors.New("update_installation_unsupported"))
										break
									}
									version := request.UpdateVersion
									artifact, err := residentUpdateArtifact(updateChecks[request.UpdateChannel], request.UpdateChannel, version, request.UpdateArtifact)
									if err != nil {
										reply(err)
										break
									}
									delete(updateChecks, request.UpdateChannel)
									publishUpdate(residentUpdateStatus{Progress: nativeInstallProgress{Phase: updateDownloading, Total: -1}})
									reply(nil)
									go func() {
										install, err := downloadResidentUpdate(activationContext, artifact, version, target, support, func(progress nativeInstallProgress) {
											mygo.RunOnMain(func() {
												if !stopping && updateStatus.Progress.Phase == updateDownloading {
													publishUpdate(residentUpdateStatus{Progress: progress})
												}
											})
										})
										if activationContext.Err() != nil {
											if install.Path != "" {
												discardResidentUpdate(install.Path)
											}
											return
										}
										mygo.RunOnMain(func() {
											if err != nil {
												failure := errUpdateVerification
												if errors.Is(err, errUpdateInstall) {
													failure = errUpdateInstall
												}
												diagnostics.record("update-download-or-preflight-failed", 0, err)
												publishUpdate(residentUpdateStatus{Failure: failure.Error()})
												return
											}
											if stopping || migrating || moved || pending != nil || relaunch || pasteBusy {
												discardResidentUpdate(install.Path)
												publishUpdate(residentUpdateStatus{Failure: "update_busy"})
												return
											}
											publishUpdate(residentUpdateStatus{Progress: nativeInstallProgress{Phase: updateVerified}})
											handoff, err := prepareMyGoUpdate(install)
											if err != nil {
												diagnostics.record("update-handoff-failed", 0, err)
												discardResidentUpdate(install.Path)
												publishUpdate(residentUpdateStatus{Failure: "update_install_failed"})
												return
											}
											abort := handoff.abort
											handoff.abort = func() {
												abort()
												discardResidentUpdate(install.Path)
											}
											update = handoff
											publishUpdate(residentUpdateStatus{Progress: nativeInstallProgress{Phase: updateInstalling}})
											mygo.App.Quit()
										})
									}()
								case "restart-admin":
									if pasteBusy {
										reply(fmt.Errorf("PasteBusy"))
										break
									}
									database, err := owner.DesktopDatabase()
									if err != nil {
										reply(err)
										break
									}
									if err := recorder.stop(); err != nil {
										reply(err)
										break
									}
									migrating = true
									go func() {
										err := elevateDesktop(owner.Hello().State.ServiceInstanceId, database)
										mygo.RunOnMain(func() {
											migrating = false
											reply(err)
											if err == nil {
												mygo.App.Quit()
											}
										})
									}()
								case "reset-settings":
									log.Print("Settings reset requested by main window")
									if pasteBusy {
										reply(fmt.Errorf("PasteBusy"))
										break
									}
									if err := recorder.stop(); err != nil {
										reply(err)
										break
									}
									if err := resetSettings(owner, request.Epoch); err != nil {
										reply(err)
										break
									}
									// The Host's reset event refreshes the resident registrations.
									reply(nil)
								case "paste-hotkey":
									keys, ok := pasteKeys[request.Panel]
									if !ok {
										reply(fmt.Errorf("InvalidActionHotkey"))
										break
									}
									reply(changeMainHotkeys(keys, request.Hotkey, func(key string) error { return registerPaste(request.Panel, key) }, unregisterMainShortcut, func() error {
										return persistActionHotkey(owner, request.Panel, request.Hotkey, request.Epoch)
									}))
								case "search-hotkey":
									reply(changeMainHotkeys(searchKeys, request.Hotkey, registerSearch, unregisterMainShortcut, func() error {
										return persistActionHotkey(owner, "app.search_hotkey", request.Hotkey, request.Epoch)
									}))
								case "panel-hotkey":
									fallback := map[string]string{"app.quick_paste_hotkey": "Alt+C", "app.screenshot_hotkey": "Ctrl+Shift+A", "app.screenshot_full_hotkey": "Ctrl+Shift+F"}
									previous, ok := fallback[request.Panel]
									if !ok {
										reply(fmt.Errorf("InvalidPanelHotkey"))
										return
									}
									ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
									values, err := (&Library{owner}).reader().CurrentPreferenceValues(ctx)
									cancel()
									if err != nil {
										reply(err)
										return
									}
									if saved, found := values[request.Panel]; found {
										previous = saved
									}
									refresh := selector.Refresh
									if request.Panel == "app.quick_paste_hotkey" {
										refresh = panel.RefreshShortcut
									}
									reply(changeNativePanel(previous, request.Hotkey, func(value string) error {
										return persistPanelHotkey(owner, request.Panel, value, request.Epoch)
									}, refresh))
								case "win-v-status":
									if runtime.GOOS != "windows" || request.Instance != owner.Hello().State.ServiceInstanceId {
										reply(fmt.Errorf("MainShortcutHostChanged"))
										break
									}
									enabled, err := mainKeys.winVStatus(request.Disabled)
									if err != nil {
										reply(err)
										break
									}
									_ = json.NewEncoder(input).Encode(residentReply{ID: request.ID, Success: true, WinVEnabled: enabled, WinVRetryAfter: mainKeys.recoveryDelay})
								case "main-hotkeys":
									if len(request.Hotkey) > maxMainHotkeyBytes {
										reply(fmt.Errorf("InvalidShortcut"))
										break
									}
									instance := owner.Hello().State.ServiceInstanceId
									if request.Instance != "" && request.Instance != instance {
										reply(fmt.Errorf("MainShortcutHostChanged"))
										break
									}
									scope := protocol.LibraryStateParams{ServiceInstanceId: instance, ExpectedEpoch: request.Epoch}
									claims := mainHotkeyClaims(request.Hotkey, platform.NativeWayland())
									err := changeMainHotkeys(registered, strings.Join(claims, "\n"), mainKeys.register, mainKeys.release,
										func() error { return persistMainHotkeys(owner, request.Hotkey, scope) })
									if err == nil {
										mainKeys.cancel()
									}
									reply(err)
								case "test-hotkey":
									err := testNativeHotkey(request.Hotkey)
									if err != nil {
										log.Printf("Shortcut availability check failed: %v", err)
									}
									reply(err)
								case "move-profile":
									migrating = true
									go func() {
										receipt, err := client.MoveActiveProfile(context.Background(), request.Directory, request.Instance, request.Epoch)
										mygo.RunOnMain(func() {
											migrating = false
											pending = receipt
											moved = err == nil && pending == nil
											if commands == input {
												result := residentReply{ID: request.ID, Success: err == nil, Reconnect: pending != nil}
												if err != nil {
													result.Error = err.Error()
												}
												_ = json.NewEncoder(input).Encode(result)
											} else if moved {
												restartMovedProfile(nil)
											}
										})
									}()
								case "relaunch-profile":
									if pending != nil {
										reconnect(reply)
										return
									}
									if !moved {
										reply(fmt.Errorf("no completed profile move"))
										return
									}
									restartMovedProfile(reply)
								case "pin-preview":
									err := openPinnedPreview(owner, request.Preview, pinnedStyle, func() {
										pinnedCount--
										if canQuitIdle() {
											mygo.App.Quit()
										}
									})
									if err == nil {
										pinnedCount++
									}
									reply(err)
								case "capture":
									selector.Capture(request.Full, screencapture.Authority{Instance: request.Instance, Epoch: request.Epoch}, reply)
								case "show-quick-paste":
									panel.ShowDesktop()
									reply(nil)
								case "recording":
									if request.Disabled {
										reply(recorder.stop())
										return
									}
									reply(recorder.start(owner, request.Epoch, func(event recordingEvent) {
										if commands == input {
											_ = json.NewEncoder(input).Encode(event)
										}
									}))
								case "native-panel":
									key := ""
									switch request.Panel {
									case "quick-paste":
										key = "app.quick_paste_enabled"
									case "screenshot":
										key = "app.screenshot_enabled"
									default:
										reply(fmt.Errorf("invalid native panel"))
										return
									}
									ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
									library := &Library{owner}
									values, err := library.reader().CurrentPreferenceValues(ctx)
									if err == nil {
										refresh := panel.RefreshShortcut
										if request.Panel == "screenshot" {
											refresh = selector.Refresh
										}
										err = changeNativePanel(values[key] != "false", !request.Disabled, func(enabled bool) error {
											saveCtx, stop := context.WithTimeout(context.Background(), 2*time.Second)
											defer stop()
											return library.SetSetting(saveCtx, key, strconv.FormatBool(enabled), request.Epoch)
										}, refresh)
									}
									cancel()
									reply(err)
								case "tray":
									wasVisible := trayVisible
									if err := setTrayVisible(request.Visible); err != nil {
										reply(err)
										return
									}
									ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
									err := (&Library{owner}).SetSetting(ctx, "app.hide_tray_icon", strconv.FormatBool(!request.Visible), request.Epoch)
									cancel()
									if err != nil {
										if restoreErr := setTrayVisible(wasVisible); restoreErr != nil {
											log.Printf("Restoring tray: %v", restoreErr)
										}
									}
									reply(err)
								default:
									reply(fmt.Errorf("unknown resident request"))
								}
							})
						}
						continue
					}
					switch line {
					case "tray-hide":
						mygo.RunOnMain(func() {
							if strings.HasPrefix(activationCommand, "tray-show") {
								activationCommand = ""
								activationStarted = time.Time{}
							}
						})
					case "visible", "hidden":
						mygo.RunOnMain(func() {
							mainVisible = line == "visible"
							if mainVisible && updateWindowPipe != nil {
								_, _ = updateWindowPipe.WriteString(mygoUpdateWindowMarker)
								_ = updateWindowPipe.Close()
								updateWindowPipe = nil
								recheckUpdateKeys()
							}
							if mainVisible && !activationStarted.IsZero() {
								desktopTiming("activation to visible", activationStarted)
								activationStarted = time.Time{}
							}
							refreshMemory()
						})
					case "recording-cancel":
						mygo.RunOnMain(func() { recorder.abort() })
					case "closing":
						mygo.RunOnMain(func() { closing = true })
					case "focus":
						mygo.RunOnMain(func() {
							if !stopping && !migrating && !moved && pending == nil {
								panel.RefreshShortcut()
								selector.Refresh()
								settings := mainKeys.refresh()
								refreshSearch(settings)
								refreshPaste(settings)
								refreshPrivacyShortcut(settings)
							}
						})
					}
				}
				err := child.Wait()
				code := -1
				if child.ProcessState != nil {
					code = child.ProcessState.ExitCode()
				}
				diagnostics.childExited(child.Process.Pid, code, err)
				if err != nil {
					log.Printf("Main window exited: %v", err)
				}
				close(done)
				mygo.RunOnMain(func() {
					_ = recorder.stop()
					input.Close()
					commands = nil
					mainPID = 0
					mainVisible = false
					refreshMemory()
					closing = false
					if relaunch {
						mygo.App.Quit()
					} else if moved {
						restartMovedProfile(nil)
					} else if migrating || pending != nil {
						return
					} else if !stopping && reopen != "" {
						command := reopen
						reopen = ""
						present(command)
					} else if canQuitIdle() {
						mygo.App.Quit()
					}
				})
			}()
		}
		present = func(command string) {
			if command == sequentialPasteActivation {
				startPaste(false)
				return
			}
			if stopping || migrating || relaunch {
				return
			}
			if moved {
				restartMovedProfile(nil)
				return
			}
			if pending != nil {
				reconnect(nil)
				return
			}
			activationCommand = command
			if activating {
				return
			}
			activating = true
			activationStarted = time.Now()
			go func() {
				ctx, cancel := context.WithTimeout(activationContext, 30*time.Second)
				defer cancel()
				changed, err := owner.RecoverDesktopForPresentation(ctx)
				mygo.RunOnMain(func() {
					activating = false
					if activationContext.Err() != nil || stopping || migrating || moved || relaunch {
						return
					}
					if err != nil {
						diagnostics.record("activation-host-unavailable", 0, err)
						log.Printf("Desktop Host recovery failed: %v", err)
						if strings.HasPrefix(activationCommand, "tray-show") && commands != nil {
							_, _ = io.WriteString(commands, "tray-reset\n")
						}
						if activationCommand == "" {
							return
						}
						_, _ = mygo.Dialog.Message(mygo.MessageOptions{Title: "DezirClip", Message: "无法连接剪贴板服务，请稍后重试。\nClipboard Service is unavailable. Please try again.", Buttons: []string{"OK"}})
						return
					}
					if changed {
						relaunchCommand = recoveredActivation(activationCommand)
						log.Printf("Desktop Host changed, restoring %s", relaunchCommand)
						relaunch = true
						mygo.App.Quit()
						return
					}
					if activationCommand != "" {
						presentReady(activationCommand)
					}
				})
			}()
		}
		open := func() { present("show") }
		trayToggle := func() {
			if stopping || migrating || moved || relaunch {
				return
			}
			if commands == nil || closing {
				if activating && strings.HasPrefix(activationCommand, "tray-show") {
					activationCommand = ""
					activationStarted = time.Time{}
				} else {
					present("tray-show")
				}
				return
			}
			if _, err := io.WriteString(commands, "tray-toggle\n"); err != nil {
				log.Printf("Tray toggle unavailable: %v", err)
				open()
			}
		}
		if runtime.GOOS != "windows" {
			startupSettings = mainKeys.refresh()
		}
		updateLanguage = mainLanguage(startupSettings["app.language"])
		refreshAppearance := bindResidentAppearance(activationContext, owner, panel, startupSettings, updatePinnedStyle, configureAutomaticUpdate)
		refreshSearch(startupSettings)
		refreshPaste(startupSettings)
		refreshPrivacyShortcut(startupSettings)
		currentTrayIcon := trayIcon
		setTrayVisible = func(visible bool) error {
			if trayVisible == visible {
				return nil
			}
			if tray == nil {
				labels := updateLanguage.trayLabels()
				tray = newResidentTray(currentTrayIcon, []residentTrayAction{
					{label: labels[0], run: trayToggle},
					{label: labels[1], run: func() { present("settings") }},
					{label: labels[2], run: panel.ShowDesktop},
					{label: labels[3], run: mygo.App.Quit},
				})
			}
			if err := tray.SetVisible(visible); err != nil {
				return err
			}
			trayVisible = visible
			return nil
		}
		if err := setTrayVisible(startupSettings["app.hide_tray_icon"] != "true"); err != nil {
			log.Printf("Tray unavailable: %v", err)
		}
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
			if tray != nil {
				tray.Close()
			}
		})
		resetContext, stopResetWatch := context.WithCancel(context.Background())
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) { stopResetWatch() })
		var appearanceChanged func()
		if refreshAppearance != nil {
			appearanceChanged = func() {
				mygo.RunOnMain(func() {
					if resetContext.Err() == nil && !stopping && !migrating && !moved && pending == nil && !relaunch {
						refreshAppearance()
					}
				})
			}
		}
		refreshRuntimeSettings := func(reset bool) {
			mygo.RunOnMain(func() {
				if resetContext.Err() != nil || stopping || migrating || moved || pending != nil || relaunch {
					return
				}
				if reset {
					// A default chord might be owned by another action in the old
					// configuration. Release all old assignments before rebinding.
					panel.ClearShortcut()
					selector.ClearShortcuts()
					releaseKeys()
				}
				panel.RefreshShortcut()
				selector.Refresh()
				settings := mainKeys.refresh()
				refreshSearch(settings)
				refreshPaste(settings)
				refreshPrivacyShortcut(settings)
				if settings != nil {
					_ = setTrayVisible(settings["app.hide_tray_icon"] != "true")
				}
				if reset && refreshAppearance != nil {
					refreshAppearance()
				}
			})
		}
		refreshTrayPrivacy := func() {
			ctx, cancel := context.WithTimeout(resetContext, 2*time.Second)
			defer cancel()
			var state protocol.PrivacyState
			if err := owner.DesktopCall(ctx, protocol.MethodPrivacyGet, protocol.EmptyParams{}, "PrivacyState", &state); err != nil {
				return
			}
			icon := trayIcon
			if state.Active {
				icon = privacyTrayIcon
			}
			mygo.RunOnMain(func() {
				if resetContext.Err() != nil || stopping {
					return
				}
				if state.Active {
					selector.ClearFeedback()
				}
				currentTrayIcon = icon
				if tray != nil {
					_ = tray.SetIcon(icon)
				}
			})
		}
		go func() {
			refreshTrayPrivacy()
			watchSettingsReset(resetContext, owner, func() { refreshRuntimeSettings(true) },
				func() { refreshRuntimeSettings(false) }, appearanceChanged, refreshTrayPrivacy)
		}()
		mygo.App.OnBeforeQuit(func(event *mygo.QuitEvent) {
			log.Printf("Desktop quit requested (migrating=%t, relaunch=%t)", migrating, relaunch)
			if migrating {
				event.PreventDefault()
				return
			}
			_ = recorder.stop()
			stopping = true
			if updateKeyTimer != nil {
				updateKeyTimer.Stop()
			}
			unregisterMiddleShortcut()
			releaseKeys()
			if commands != nil {
				commands.Close()
			}
		})
		showOnLaunch := !minimized && (!silentStartEnabled(startupSettings) || platform.NativeWayland())
		if activation != "" {
			present(activation)
		} else if showOnLaunch || !reachable() {
			open()
		}
		refreshMemory()
	})
	// Register the resident's readiness callback before exposing it to launchers.
	releaseActivation, forwarded, err := setupResidentActivation(owner, minimized, activation, func(command string) { present(command) })
	if err != nil || forwarded {
		return err
	}
	defer releaseActivation()
	diagnostics.record("start", 0, nil)
	defer diagnostics.record("run-returned", 0, nil)
	stopObserving := observeServiceExit(owner)
	defer stopObserving()
	if err := mygo.App.Run(); err != nil {
		failUpdate("update-resident-quit-failed", err)
		return fmt.Errorf("native desktop: %w", err)
	}
	log.Print("Desktop native loop stopped; waiting for main process")
	if mainChild != nil {
		if err := waitDesktopExit(mainDone, mainChild.Process.Kill, 5*time.Second); err != nil {
			failUpdate("update-main-stop-failed", err)
			return err
		}
	}
	if profileNext != nil {
		releaseActivation()
		if err := grantMainFocus(profileNext.process.Pid); err != nil {
			log.Printf("Replacement desktop activation permission unavailable: %v", err)
		}
		return profileNext.commit()
	}
	if relaunch {
		releaseActivation()
		child := exec.Command(executable, "--"+relaunchCommand)
		child.Stderr = os.Stderr
		if err := child.Start(); err != nil {
			return err
		}
		if err := grantMainFocus(child.Process.Pid); err != nil {
			log.Printf("Replacement desktop activation permission unavailable: %v", err)
		}
		return child.Process.Release()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	log.Print("Desktop main process stopped; stopping authenticated Service")
	if err := owner.StopDesktopService(ctx); err != nil {
		failUpdate("update-service-stop-failed", err)
		return err
	}
	if update != nil {
		releaseActivation()
		if err := update.finish(); err != nil {
			failUpdate("update-install-handoff-failed", err)
			return err
		}
		update = nil
	}
	return nil
}
