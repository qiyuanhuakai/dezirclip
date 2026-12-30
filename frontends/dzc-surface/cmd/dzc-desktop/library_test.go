package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/historyhost"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/tagbatch"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/tagedit"
	"image"
	"image/png"
	"maps"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/emojifavorites"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/privacyfeedback"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/privacyrules"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/privacysession"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/taglibrary"
)

//go:embed testdata/ocr-clipboard.png
var ocrFixture []byte

// Run the compiled test alongside a matching CLI and Service, with no OS clipboard capture.
func TestNativeLibraryWithService(t *testing.T) {
	version := os.Getenv("DZC_TEST_LIBRARY_VERSION")
	if version == "" {
		t.Skip("requires sibling CLI and Service")
	}
	profile := t.TempDir()
	iconExecutable := filepath.Join(os.Getenv("SystemRoot"), "explorer.exe")
	if runtime.GOOS == "linux" {
		data := t.TempDir()
		applications := filepath.Join(data, "applications")
		if err := os.MkdirAll(applications, 0700); err != nil {
			t.Fatal(err)
		}
		icon := filepath.Join(data, "fixture.png")
		if err := os.WriteFile(icon, ocrFixture, 0600); err != nil {
			t.Fatal(err)
		}
		iconExecutable = "/synthetic/dzc-source-icon-fixture"
		desktop := "[Desktop Entry]\nType=Application\nName=Source icon fixture\nExec=" + iconExecutable + "\nIcon=" + icon + "\n"
		if err := os.WriteFile(filepath.Join(applications, "dzc-source-icon-fixture.desktop"), []byte(desktop), 0600); err != nil {
			t.Fatal(err)
		}
		dirs := os.Getenv("XDG_DATA_DIRS")
		if dirs == "" {
			dirs = "/usr/local/share:/usr/share"
		}
		t.Setenv("XDG_DATA_DIRS", data+":"+dirs)
	}
	t.Setenv("DEZIRCLIP_DB_PATH", filepath.Join(profile, "clipboard.db"))
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cli := filepath.Join(filepath.Dir(executable), "dzc")
	if runtime.GOOS == "windows" {
		cli += ".exe"
	}
	if out, err := exec.Command(cli, "service", "start", "--no-capture", "--json").CombinedOutput(); err != nil {
		t.Fatalf("service start: %v %s", err, out)
	}
	t.Cleanup(func() {
		if out, err := exec.Command(cli, "service", "stop").CombinedOutput(); err != nil {
			t.Errorf("service stop: %v %s", err, out)
		}
	})
	ctx := context.Background()
	owner, err := client.OpenDesktop(ctx, version, false)
	if err != nil {
		t.Fatal(err)
	}
	owner.Close()
	library := Library{owner}
	newEventWatcher := func(t *testing.T) (*History, func()) {
		t.Helper()
		var conn *client.Client
		history := newHistory(owner, nil, func(ctx context.Context) (*client.Client, error) {
			var err error
			conn, err = owner.DesktopConnection(ctx)
			return conn, err
		})
		t.Cleanup(history.close)
		return history, func() {
			t.Helper()
			if conn == nil {
				t.Fatal("no authenticated event stream was opened")
			}
			conn.Close()
		}
	}
	t.Run("expired event stream reconnects to the same Host and cursor", func(t *testing.T) {
		history, disconnect := newEventWatcher(t)
		first, err := history.Changes(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		disconnect()
		next, err := history.Changes(ctx, &first.State.EventSequence)
		if err != nil || next.State.ServiceInstanceId != first.State.ServiceInstanceId || next.State.EventSequence < first.State.EventSequence {
			t.Fatalf("event stream failed to resume on original Host: %v", err)
		}
	})
	t.Run("target capture does not wait for event poll", func(t *testing.T) {
		dialing, release := make(chan struct{}), make(chan struct{})
		history := newHistory(owner, nil, func(ctx context.Context) (*client.Client, error) {
			close(dialing)
			<-release
			return owner.DesktopConnection(ctx)
		})
		defer history.close()
		poll := make(chan error, 1)
		go func() {
			_, err := history.Changes(ctx, nil)
			poll <- err
		}()
		<-dialing
		done := make(chan error, 1)
		go func() { done <- history.target.Capture(ctx) }()
		select {
		case err := <-done:
			var remote *client.RemoteError
			if err != nil && (!errors.As(err, &remote) || remote.Code != protocol.WireErrorCodeUnavailable) {
				t.Errorf("capture on a separate authenticated connection: %v", err)
			}
			close(release)
		case <-time.After(2 * time.Second):
			close(release)
			<-done
			t.Error("foreground capture waited for the unrelated event stream")
		}
		if err := <-poll; err != nil {
			t.Fatal(err)
		}
	})
	t.Run("resident recording restarts", func(t *testing.T) {
		callbacks := make(chan func(), 16)
		recorder := shortcutRecording{post: func(callback func()) { callbacks <- callback }}
		defer recorder.stop()
		status, err := library.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for round := 0; round < 4; round++ {
			var events []recordingEvent
			if err := recorder.start(owner, status.State.PrivacyEpoch, func(event recordingEvent) { events = append(events, event) }); err != nil {
				t.Fatalf("recording round %d: %v", round, err)
			}
			if !recorder.offer("Ctrl+Shift+V") {
				t.Fatal("active recorder did not consume shortcut")
			}
			// Let the subscription enter its native read before requesting graceful stop.
			time.Sleep(30 * time.Millisecond)
			if err := recorder.stop(); err != nil {
				t.Fatal(err)
			}
			if recorder.offer("Ctrl+Shift+V") {
				t.Fatal("stopped recorder still consumes shortcut")
			}
			if len(events) != 1 || events[0].Cancelled || events[0].Hotkey != "Ctrl+Shift+V" {
				t.Fatalf("explicit stop sent an unsolicited cancellation: %+v", events)
			}
		}
		var cancelled bool
		if err := recorder.start(owner, status.State.PrivacyEpoch, func(event recordingEvent) { cancelled = event.Cancelled }); err != nil {
			t.Fatal(err)
		}
		recorder.abort()
		if !cancelled || recorder.offer("Ctrl+Shift+V") {
			t.Fatal("external cancellation did not stop and notify the recorder")
		}
	})
	t.Run("recording connection ownership", func(t *testing.T) {
		first, err := owner.DesktopConnection(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer first.Close()
		second, err := owner.DesktopConnection(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer second.Close()
		request := protocol.RecordingParams{ServiceInstanceId: first.Hello().State.ServiceInstanceId, ExpectedEpoch: first.Hello().State.PrivacyEpoch, Enabled: true}
		var result protocol.OperationResult
		if err := first.Call(ctx, protocol.MethodDesktopHotkeyRecording, request, "OperationResult", &result); err != nil {
			t.Fatal(err)
		}
		if err := second.Call(ctx, protocol.MethodDesktopHotkeyRecording, request, "OperationResult", &result); err == nil {
			t.Fatal("second connection took over active recording")
		}
		first.Close()
		deadline := time.Now().Add(3 * time.Second)
		for {
			err = second.Call(ctx, protocol.MethodDesktopHotkeyRecording, request, "OperationResult", &result)
			if err == nil {
				break
			}
			var remote *client.RemoteError
			if !errors.As(err, &remote) || remote.Code != protocol.WireErrorCodeBusy || time.Now().After(deadline) {
				t.Fatal(err)
			}
			time.Sleep(10 * time.Millisecond)
		}
		request.Enabled = false
		request.ExpectedEpoch++
		if err := second.Call(ctx, protocol.MethodDesktopHotkeyRecording, request, "OperationResult", &result); err != nil {
			t.Fatalf("stale epoch prevented recording cleanup: %v", err)
		}
	})
	t.Run("privacy shortcut validation", func(t *testing.T) {
		if _, err := library.SetPrivacyHotkey(ctx, "not-a-key"); err == nil {
			t.Fatal("invalid privacy shortcut accepted")
		}
		if _, err := library.SetPrivacyHotkey(ctx, "Alt+C"); err == nil || err.Error() != "PrivacyHotkeyBusy" {
			t.Fatalf("reserved quick-paste shortcut was not rejected: %v", err)
		}
		if value, err := library.SetPrivacyHotkey(ctx, ""); err != nil || value != "" {
			t.Fatalf("clearing the privacy shortcut: %q %v", value, err)
		}
	})
	info, err := library.ProfileInfo(ctx)
	if err != nil || info.DatabaseSchemaVersion < 1 {
		t.Fatalf("profile info: %+v %v", info, err)
	}
	expectedDir, err := os.Stat(profile)
	if err != nil {
		t.Fatal(err)
	}
	actualDir, err := os.Stat(info.DataDirectory)
	if err != nil || !os.SameFile(expectedDir, actualDir) {
		t.Fatalf("wrong profile directory: %q %v", info.DataDirectory, err)
	}
	report, err := library.Platform(ctx)
	if err != nil || report.Read.Availability.Status == "" || report.AutoPaste.Availability.Status == "" {
		t.Fatalf("platform probe: %+v %v", report, err)
	}
	status, err := library.Status(ctx)
	if err != nil || status.CaptureOwner || status.Mode != protocol.HostModeService {
		t.Fatalf("isolated status: %+v %v", status, err)
	}
	instance, epoch := status.State.ServiceInstanceId, status.State.PrivacyEpoch
	t.Run("preferences during snapshot contention", func(t *testing.T) {
		// Small settings responses now travel inline and do not reserve a snapshot slot.
		path := filepath.Join(t.TempDir(), "snapshot-capacity.dezirtheme.json")
		body, err := json.Marshal(map[string]any{
			"format": "dezirclip-theme", "version": 1, "id": "snapshot-capacity-fixture",
			"name": "Snapshot capacity fixture", "base": "retro",
			"css": ":root.light-mode{--dc-accent:#156c44}/*" + strings.Repeat("a", 64*1024) + "*/",
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, body, 0600); err != nil {
			t.Fatal(err)
		}
		theme, err := library.ImportTheme(ctx, path, epoch)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := library.RemoveTheme(ctx, theme.Id, epoch); err != nil {
				t.Errorf("remove temporary snapshot fixture: %v", err)
			}
		})
		host, err := owner.DesktopConnection(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer host.Close()
		params := protocol.LibraryStateParams{ServiceInstanceId: instance, ExpectedEpoch: epoch}
		var held [4]protocol.BodySnapshot
		for i := range held {
			if err := host.Call(ctx, protocol.MethodDesktopSettingsPreferences, params, "BodySnapshot", &held[i]); err != nil {
				t.Fatal(err)
			}
			if held[i].InlineJson != nil {
				t.Fatal("snapshot contention requires a non-inline response")
			}
		}
		var excess protocol.BodySnapshot
		var busy *client.RemoteError
		err = host.Call(ctx, protocol.MethodDesktopSettingsPreferences, params, "BodySnapshot", &excess)
		if !errors.As(err, &busy) || busy.Code != protocol.WireErrorCodeBusy {
			t.Fatalf("expected Host snapshot capacity to be exhausted, got %v", err)
		}
		released := make(chan error, 1)
		go func() {
			time.Sleep(50 * time.Millisecond)
			for _, body := range held {
				var prefs protocol.DesktopPreferences
				if err := host.ReadSnapshot(ctx, body, "DesktopPreferences", &prefs); err != nil {
					released <- err
					return
				}
			}
			released <- nil
		}()
		prefs, err := library.Preferences(ctx)
		if releaseErr := <-released; releaseErr != nil {
			t.Fatal(releaseErr)
		}
		if err != nil || len(prefs) == 0 {
			t.Fatalf("settings did not recover when snapshot capacity became available: %v", err)
		}
	})
	t.Run("default application", func(t *testing.T) {
		var remote *client.RemoteError
		unlisted := filepath.Join(t.TempDir(), "unregistered-handler")
		err := library.SetSetting(ctx, "app.text", unlisted, epoch)
		if !errors.As(err, &remote) || remote.Code != protocol.WireErrorCodeInvalidRequest {
			t.Fatalf("unregistered application selection: %v", err)
		}
		if err := library.SetSetting(ctx, "app.text", iconExecutable, epoch); err != nil {
			t.Fatal(err)
		}
		checkSelection := func(want string) {
			t.Helper()
			raw, err := library.Preferences(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var preferences map[string]string
			if err := json.Unmarshal(raw, &preferences); err != nil {
				t.Fatal(err)
			}
			if value, ok := preferences["app.text"]; !ok || value != want {
				t.Fatalf("saved application = %q, want %q", value, want)
			}
		}
		checkSelection(iconExecutable)
		if err := library.SetSetting(ctx, "app.text", "", epoch); err != nil {
			t.Fatal(err)
		}
		checkSelection("")
	})
	t.Run("selected background", func(t *testing.T) {
		// Incompressible pixels exercise multiple protocol chunks and the renderer file-size check.
		picture := image.NewNRGBA(image.Rect(0, 0, 768, 768))
		rng := rand.New(rand.NewSource(17))
		if _, err := rng.Read(picture.Pix); err != nil {
			t.Fatal(err)
		}
		var original bytes.Buffer
		if err := png.Encode(&original, picture); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "selected.png")
		if err := os.WriteFile(path, original.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		size, err := (&DesktopShell{}).FileSize(path)
		if err != nil || size != int64(original.Len()) || size < 1<<20 {
			t.Fatalf("file size: %d %v", size, err)
		}
		if data, err := library.Background(ctx, epoch, path); err != nil || data != nil {
			t.Fatalf("unselected resource: %v", err)
		}
		if err := library.SetSetting(ctx, "app.custom_background", path, epoch); err != nil {
			t.Fatal(err)
		}
		if selected, err := library.BackgroundSelected(ctx, epoch, path); err != nil || !selected {
			t.Fatalf("selected background authorization: %v %v", selected, err)
		}
		if selected, err := library.BackgroundSelected(ctx, epoch, path+".other"); err != nil || selected {
			t.Fatalf("unselected background authorization: %v %v", selected, err)
		}
		data, err := library.Background(ctx, epoch, path)
		if err != nil || data == nil || *data != "data:image/png;base64,"+base64.StdEncoding.EncodeToString(original.Bytes()) {
			t.Fatalf("selected background did not roundtrip its pixels: %v", err)
		}
		if err := library.SetSetting(ctx, "app.custom_background_opacity", "38", epoch); err != nil {
			t.Fatal(err)
		}
		if err := library.SetSetting(ctx, "app.custom_background", "", epoch); err != nil {
			t.Fatal(err)
		}
		if data, err := library.Background(ctx, epoch, path); err != nil || data != nil {
			t.Fatalf("cleared background was exposed: %v", err)
		}
		if selected, err := library.BackgroundSelected(ctx, epoch, path); err != nil || selected {
			t.Fatalf("cleared background authorization: %v %v", selected, err)
		}
	})
	t.Run("managed favorites", func(t *testing.T) {
		// Windows may return the long path even when TEMP used an 8.3 alias.
		sameFile := func(actual, expected string) bool {
			left, leftErr := os.Stat(actual)
			right, rightErr := os.Stat(expected)
			return leftErr == nil && rightErr == nil && os.SameFile(left, right)
		}
		directory := filepath.Join(profile, "emoji_favorites")
		if err := os.Mkdir(directory, 0700); err != nil {
			t.Fatal(err)
		}
		sticker := filepath.Join(directory, "fav_1.png")
		outside := filepath.Join(profile, "private.png")
		for _, path := range []string{sticker, outside} {
			if err := os.WriteFile(path, ocrFixture, 0600); err != nil {
				t.Fatal(err)
			}
		}
		list, err := library.EmojiFavorites(ctx, epoch, nil)
		if err != nil || len(list.Paths) != 1 || !sameFile(list.Paths[0], sticker) {
			t.Fatalf("managed sticker catalogue: %v %v", list.Paths, err)
		}
		source := filepath.Join(t.TempDir(), "dropped.png")
		if err := os.WriteFile(source, ocrFixture, 0600); err != nil {
			t.Fatal(err)
		}
		imported, err := library.MutateFavorite(ctx, epoch, "import", source)
		if err != nil || !sameFile(filepath.Dir(imported), directory) {
			t.Fatalf("file drop: %q %v", imported, err)
		}
		dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(ocrFixture)
		duplicate, err := library.ImportFavoriteData(ctx, epoch, dataURL)
		if err != nil || duplicate != imported {
			t.Fatalf("browser drop: %q %v", duplicate, err)
		}
		if _, err := library.MutateFavorite(ctx, epoch+1, "remove", imported); err == nil {
			t.Fatal("stale deletion succeeded")
		}
		if _, err := library.MutateFavorite(ctx, epoch, "remove", outside); err == nil {
			t.Fatal("unmanaged deletion succeeded")
		}
		if _, err := library.MutateFavorite(ctx, epoch, "remove", imported); err != nil {
			t.Fatal(err)
		}
		refreshed, err := library.EmojiFavorites(ctx, epoch, nil)
		if err != nil || len(refreshed.Paths) != 1 || !sameFile(refreshed.Paths[0], sticker) {
			t.Fatalf("deleted favorite returned: %v %v", refreshed.Paths, err)
		}
		if _, err := os.Stat(imported); !os.IsNotExist(err) {
			t.Fatalf("favorite persisted: %v", err)
		}
		resource, err := library.EmojiFavorites(ctx, epoch, &sticker)
		if err != nil || resource.Preview == nil || !strings.HasPrefix(*resource.Preview, "data:image/png;base64,") {
			t.Fatalf("managed thumbnail: %v", err)
		}
		if _, err := library.EmojiFavorites(ctx, epoch, &outside); err == nil {
			t.Fatal("unmanaged image was exposed")
		}
		alternate := filepath.Join(t.TempDir(), "alternate.png")
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, image.NewNRGBA(image.Rect(0, 0, 8, 8))); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(alternate, encoded.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		port := emojiFavoritePort(&library)
		scope := emojifavorites.Scope{Instance: instance, Epoch: epoch}
		var stale emojifavorites.Controller
		staleChange, ok := stale.BeginChange(emojifavorites.Scope{Instance: "previous-host", Epoch: epoch}, "")
		if !ok {
			t.Fatal("stale fixture could not capture a change")
		}
		if _, err := staleChange.Run(ctx, port, "import", []string{source}); err == nil {
			t.Fatal("favorite import was rebound to a different Host")
		}
		var controller emojifavorites.Controller
		read, ok := controller.BeginRead(scope)
		if !ok || !controller.FinishRead(read, scope, refreshed.Paths, "", nil) {
			t.Fatal("favorites load did not publish")
		}
		change := func(action string, paths []string, saved string) ([]string, error) {
			t.Helper()
			request, ok := controller.BeginChange(scope, saved)
			if !ok {
				t.Fatal("favorites change did not start")
			}
			order, err := request.Run(ctx, port, action, paths)
			if !controller.FinishChange(request, scope, order) {
				t.Fatal("favorites change did not publish")
			}
			return order, err
		}
		first, err := change("import", []string{source}, "")
		if err != nil || len(first) != 2 || !sameFile(first[0], sticker) {
			t.Fatalf("first selection: %v %v", first, err)
		}
		second, err := change("import", []string{alternate, source}, "")
		if err != nil || len(second) != 3 || !sameFile(filepath.Dir(second[2]), filepath.Dir(first[1])) ||
			first[0] != second[0] || first[1] != second[1] {
			t.Fatalf("second selection changed the existing order: %v → %v %v", first, second, err)
		}
		settings, err := library.Preferences(ctx)
		var saved map[string]string
		var order []string
		if err != nil || json.Unmarshal(settings, &saved) != nil ||
			json.Unmarshal([]byte(saved["app.emoji_favorites"]), &order) != nil || !slices.Equal(order, second) {
			t.Fatalf("saved favorites order: %v, want %v, error %v", order, second, err)
		}
		remaining, err := change("remove", second[1:], saved["app.emoji_favorites"])
		if err != nil || len(remaining) != 1 || !sameFile(remaining[0], sticker) {
			t.Fatalf("remove selections: %v %v", remaining, err)
		}
	})
	watcher, disconnectWatcher := newEventWatcher(t)
	baseline, err := watcher.Changes(ctx, nil)
	if err != nil || baseline.State.ServiceInstanceId != instance || len(baseline.Events) != 0 {
		t.Fatalf("new desktop session event baseline: %+v %v", baseline, err)
	}
	t.Run("privacy protection preferences", func(t *testing.T) {
		for _, change := range []struct{ key, value string }{
			{"app.privacy_protection", "false"},
			{"app.privacy_protection_kinds", "phone,email"},
			{"app.privacy_protection_custom_rules", "backup example\napp credential"},
			{"app.privacy_protection", "true"},
		} {
			before := epoch
			if err := library.SetSetting(ctx, change.key, change.value, before); err != nil {
				t.Fatal(err)
			}
			updated, err := library.Status(ctx)
			if err != nil || updated.State.PrivacyEpoch <= before {
				t.Fatalf("policy change did not invalidate old reads: %+v %v", updated.State, err)
			}
			epoch = updated.State.PrivacyEpoch
			prefs, err := library.Preferences(ctx)
			var stored map[string]string
			if err != nil || json.Unmarshal(prefs, &stored) != nil || stored[change.key] != change.value {
				t.Fatalf("privacy setting %s did not persist: %v", change.key, err)
			}
			if _, err := library.PasteQueue(ctx, before); err == nil {
				t.Fatal("stale privacy state still authorized reads")
			}
		}
	})
	t.Run("privacy text draft receipts", func(t *testing.T) {
		const key = "app.privacy_protection_custom_rules"
		original := "backup example\napp credential"
		request := protocol.CaptureSettingParams{
			ServiceInstanceId: instance, ExpectedEpoch: epoch, Key: key,
			Value: original + "\nnew credential", ExpectedValue: &original,
		}
		if err := library.SavePrivacyText(ctx, request); err != nil {
			t.Fatal(err)
		}
		status, err := library.Status(ctx)
		if err != nil || status.State.PrivacyEpoch <= epoch {
			t.Fatalf("privacy policy did not advance: %+v %v", status.State, err)
		}
		epoch = status.State.PrivacyEpoch
		stale := request
		stale.ExpectedEpoch = epoch
		stale.Value = "must not overwrite"
		if err := library.SavePrivacyText(ctx, stale); err == nil {
			t.Fatal("accepted a stale draft with the latest epoch")
		}
		original = request.Value
		request.ExpectedEpoch, request.Value = epoch, "backup example\napp credential"
		if err := library.SavePrivacyText(ctx, request); err != nil {
			t.Fatal(err)
		}
		status, err = library.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		epoch = status.State.PrivacyEpoch
	})
	if err := library.SetWindowPinned(ctx, true, epoch); err != nil {
		t.Fatal(err)
	}
	if err := library.SetSetting(ctx, "app.capture_files", "false", epoch); err != nil {
		t.Fatal(err)
	}
	if err := library.SetSetting(ctx, "app.sequential_mode", "false", epoch); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"true", "false"} {
		if err := library.SetSetting(ctx, "app.move_to_top_after_paste", value, epoch); err != nil {
			t.Fatalf("save paste ordering %s: %v", value, err)
		}
	}
	if err := library.SetSetting(ctx, "app.move_to_top_after_paste", "invalid", epoch); err == nil {
		t.Fatal("accepted invalid paste ordering")
	}
	changes, err := watcher.Changes(ctx, &baseline.State.EventSequence)
	if err != nil || len(changes.Events) == 0 || changes.State.EventSequence <= baseline.State.EventSequence {
		t.Fatalf("missing settings changes after startup: %+v %v", changes, err)
	}
	viewSettings := map[string]string{
		"app.idle_destroy_enabled": "true", "app.idle_destroy_seconds": "5",
		"app.quick_paste_enabled": "false", "app.screenshot_enabled": "false",
		"app.theme": "retro", "app.color_mode": "dark", "app.language": "en", "app.compact_mode": "true",
		"app.clipboard_item_font_size": "18", "app.clipboard_tag_font_size": "8", "app.surface_opacity": "0", "app.preview_opacity": "100"}
	fonts, err := library.SystemFonts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, font := range fonts {
		key := "app.font_main"
		if font.IsMono {
			key = "app.font_mono"
		}
		if viewSettings[key] == "" && font.Family != "" {
			if _, err := os.Stat(font.Path); err != nil {
				t.Fatal(err)
			}
			viewSettings[key] = font.Family
		}
	}
	if viewSettings["app.font_main"] == "" || viewSettings["app.font_mono"] == "" {
		t.Fatal("system font picker is missing proportional or monospace families")
	}
	for key, value := range viewSettings {
		if err := library.SetSetting(ctx, key, value, epoch); err != nil {
			t.Fatalf("set %s: %v", key, err)
		}
	}
	if err := library.SetSetting(ctx, "app.theme", "custom:../outside", epoch); err == nil {
		t.Fatal("invalid custom theme identifier accepted")
	}
	for key, value := range map[string]string{"app.clipboard_item_font_size": "19", "app.clipboard_tag_font_size": "7", "app.surface_opacity": "101", "app.preview_opacity": "101", "app.idle_destroy_seconds": "3601", "app.idle_destroy_enabled": "invalid"} {
		if err := library.SetSetting(ctx, key, value, epoch); err == nil {
			t.Fatalf("accepted out-of-range %s", key)
		}
	}
	if err := library.SetSetting(ctx, "app.capture_files", "invalid", epoch); err == nil {
		t.Fatal("accepted invalid capture preference")
	}
	preferences, err := library.Preferences(ctx)
	var settings map[string]string
	if err != nil || json.Unmarshal(preferences, &settings) != nil || settings["app.capture_files"] != "false" ||
		settings["app.window_pinned"] != "true" || settings["app.sequential_mode"] != "false" || settings["app.move_to_top_after_paste"] != "false" {
		t.Fatalf("desktop preferences: %s %v", preferences, err)
	}
	preferenceState := protocol.RuntimeState{ServiceInstanceId: instance, PrivacyEpoch: epoch}
	values, err := library.reader().PreferenceValues(ctx, preferenceState)
	if err != nil || !maps.Equal(settings, values) {
		t.Fatalf("native and bridge preference snapshots differ: %v", err)
	}
	preferenceState.PrivacyEpoch++
	if values, err := library.reader().PreferenceValues(ctx, preferenceState); err == nil || values != nil {
		t.Fatal("native preferences accepted an unauthorized privacy epoch")
	}
	for key, value := range viewSettings {
		if settings[key] != value {
			t.Fatalf("read back %s = %q, want %q", key, settings[key], value)
		}
	}
	if err := library.SetSetting(ctx, "app.font_main", "", epoch); err != nil {
		t.Fatalf("restore theme default font: %v", err)
	}
	preferences, err = library.Preferences(ctx)
	if err != nil || json.Unmarshal(preferences, &settings) != nil || settings["app.font_main"] != "" {
		t.Fatal("cleared font override was not restored")
	}
	t.Run("archive round trip", func(t *testing.T) { verifyThemeArchives(t, cli, &library, epoch) })
	themeDir := t.TempDir()
	input := filepath.Join(themeDir, "fixture.dezirtheme.json")
	output := filepath.Join(themeDir, "saved.dezirtheme.json")
	themeData := `{"format":"dezirclip-theme","version":1,"id":"test-theme","name":"测试主题","base":"retro","css":":root.light-mode{--dc-accent:#156c44}"}`
	if err := os.WriteFile(input, []byte(themeData), 0600); err != nil {
		t.Fatal(err)
	}
	theme, err := library.ImportTheme(ctx, input, epoch)
	if err != nil || theme.Id != "test-theme" || theme.Name != "测试主题" {
		t.Fatalf("theme import: %+v %v", theme, err)
	}
	if _, err := library.ImportTheme(ctx, input, epoch); err == nil {
		t.Fatal("duplicate theme import succeeded")
	}
	if err := library.ExportTheme(ctx, theme.Id, output, epoch); err != nil {
		t.Fatal(err)
	}
	exported, err := os.ReadFile(output)
	var savedTheme protocol.DesktopThemePackage
	if err != nil || json.Unmarshal(exported, &savedTheme) != nil || savedTheme.Css != theme.Css || savedTheme.Name != theme.Name {
		t.Fatalf("theme export changed the theme: %v", err)
	}
	if err := library.SetSetting(ctx, "app.theme", "custom:"+theme.Id, epoch); err != nil {
		t.Fatal(err)
	}
	if err := library.RemoveTheme(ctx, theme.Id, epoch); err != nil {
		t.Fatal(err)
	}
	preferences, err = library.Preferences(ctx)
	if err != nil || json.Unmarshal(preferences, &settings) != nil || settings["app.theme"] != "mica" || settings["app.custom_themes"] != "[]" {
		t.Fatalf("active theme removal did not restore mica: %v", err)
	}
	file := filepath.Join(profile, "backup.json")
	const backup = `{"version":"dezirclip-export-v2","exported_at":1,"entries":[{"id":1,"content_type":"text","content":"bridge-marker","source_app":"fixture","created_at":1,"updated_at":1,"tags":["fixture"]}]}`
	iconPath, err := json.Marshal(iconExecutable)
	if err != nil {
		t.Fatal(err)
	}
	backupWithIcon := strings.Replace(backup, `"source_app":"fixture"`, `"source_app":"fixture","source_app_path":`+string(iconPath), 1)
	if err := os.WriteFile(file, []byte(backupWithIcon), 0600); err != nil {
		t.Fatal(err)
	}
	preview, err := library.PreviewBackup(ctx, epoch, file)
	if err != nil || len(preview) != 1 || preview[0].Content != "bridge-marker" {
		t.Fatalf("backup preview: %+v %v", preview, err)
	}
	imported, err := library.ImportBackup(ctx, protocol.BackupImportParams{ServiceInstanceId: instance, ExpectedEpoch: epoch, Path: file, Mode: "merge", Passphrase: nil})
	if err != nil || imported.Imported != 1 || imported.Mode != "merge" {
		t.Fatalf("import: %+v %v", imported, err)
	}
	originalBackup, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	collision := filepath.Join(t.TempDir(), "colliding-merge.json")
	changedBackup := bytes.ReplaceAll(originalBackup, []byte("bridge-marker"), []byte("colliding archive note"))
	if bytes.Equal(changedBackup, originalBackup) {
		t.Fatal("backup collision fixture did not change its content")
	}
	if err := os.WriteFile(collision, changedBackup, 0600); err != nil {
		t.Fatal(err)
	}
	imported, err = library.ImportBackup(ctx, protocol.BackupImportParams{ServiceInstanceId: instance, ExpectedEpoch: epoch, Path: collision, Mode: "merge", Passphrase: nil})
	if err != nil || imported.Imported != 0 || imported.Skipped != 1 || imported.Mode != "merge" {
		t.Fatalf("merge did not report its occupied ID: %+v %v", imported, err)
	}
	plain := filepath.Join(t.TempDir(), "plaintext-with-encrypted-extension.dzc")
	exportedBackup, err := library.ExportBackup(ctx, epoch, plain, "json", nil)
	if err != nil || exportedBackup.Count != 1 || exportedBackup.Encrypted {
		t.Fatalf("JSON export: %+v %v", exportedBackup, err)
	}
	inspection, err := library.InspectBackup(ctx, protocol.BackupPreviewParams{ServiceInstanceId: instance, ExpectedEpoch: epoch, Path: plain})
	if err != nil || inspection.Encrypted || len(inspection.Entries) != 1 || inspection.Entries[0].Content != "bridge-marker" {
		t.Fatalf("exported JSON inspection: %+v %v", inspection, err)
	}
	plainBytes, err := os.ReadFile(plain)
	if err != nil || inspection.SourceSha256 == nil || *inspection.SourceSha256 != fmt.Sprintf("%x", sha256.Sum256(plainBytes)) {
		t.Fatalf("JSON inspection did not bind the preview bytes: %+v %v", inspection.SourceSha256, err)
	}
	var legacy protocol.BackupInspection
	if err := owner.DesktopCall(ctx, protocol.MethodDesktopBackupInspect,
		protocol.BackupPreviewParams{ServiceInstanceId: instance, ExpectedEpoch: epoch, Path: plain}, "BackupInspection", &legacy); err != nil ||
		legacy.SourceSha256 != nil || len(legacy.Entries) != 1 {
		t.Fatalf("legacy inspection response changed: %+v %v", legacy, err)
	}
	// Rewrite the same file with another valid, equally sized JSON backup.
	plainInfo, err := os.Stat(plain)
	if err != nil {
		t.Fatal(err)
	}
	modified := bytes.ReplaceAll(plainBytes, []byte("bridge-marker"), []byte("forged-marker"))
	if len(modified) != len(plainBytes) || bytes.Equal(modified, plainBytes) {
		t.Fatal("replacement fixture did not change the backup at the same size")
	}
	if err := os.WriteFile(plain, modified, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(plain, plainInfo.ModTime(), plainInfo.ModTime()); err != nil {
		t.Fatal(err)
	}
	rewrittenInfo, err := os.Stat(plain)
	if err != nil || rewrittenInfo.Size() != plainInfo.Size() || !rewrittenInfo.ModTime().Equal(plainInfo.ModTime()) {
		t.Fatalf("rewritten backup did not retain its size and modification time: %v", err)
	}
	_, changedErr := library.ImportBackup(ctx, protocol.BackupImportParams{
		ServiceInstanceId: instance, ExpectedEpoch: epoch, Path: plain, Mode: "replace",
		ExpectedSourceSha256: inspection.SourceSha256,
	})
	var sourceError *client.RemoteError
	if !errors.As(changedErr, &sourceError) || sourceError.Code != protocol.WireErrorCodeBackupSourceChanged {
		t.Fatalf("rewritten backup did not report a source change: %v", changedErr)
	}
	if page, _, err := library.reader().HistoryPage(ctx, protocol.DesktopPageParams{Limit: 10}, protocol.RuntimeState{ServiceInstanceId: instance, PrivacyEpoch: epoch}); err != nil || len(page) != 1 || page[0].Preview != "bridge-marker" {
		t.Fatalf("changed backup altered existing history: %+v %v", page, err)
	}
	encrypted := filepath.Join(t.TempDir(), "encrypted-with-plain-extension.json")
	password, wrong := "mygo backup test passphrase", "incorrect backup test passphrase"
	exportedBackup, err = library.ExportBackup(ctx, epoch, encrypted, "encrypted", &password)
	if err != nil || !exportedBackup.Encrypted || exportedBackup.Count != 1 {
		t.Fatalf("encrypted export: %+v %v", exportedBackup, err)
	}
	inspection, err = library.InspectBackup(ctx, protocol.BackupPreviewParams{ServiceInstanceId: instance, ExpectedEpoch: epoch, Path: encrypted})
	if err != nil || !inspection.Encrypted || len(inspection.Entries) != 0 {
		t.Fatalf("encrypted backup inspection: %+v %v", inspection, err)
	}
	if _, err := library.PreviewBackup(ctx, epoch, encrypted); err == nil {
		t.Fatal("legacy JSON preview accepted an encrypted backup")
	}
	if _, err := library.InspectBackup(ctx, protocol.BackupPreviewParams{ServiceInstanceId: instance, ExpectedEpoch: epoch + 1, Path: encrypted}); err == nil {
		t.Fatal("backup inspection ignored the private-session epoch")
	}
	original, err := os.ReadFile(encrypted)
	if err != nil || inspection.SourceSha256 == nil || *inspection.SourceSha256 != fmt.Sprintf("%x", sha256.Sum256(original)) {
		t.Fatalf("encrypted inspection did not bind the file bytes: %+v %v", inspection.SourceSha256, err)
	}
	if _, err := library.ImportBackup(ctx, protocol.BackupImportParams{ServiceInstanceId: instance, ExpectedEpoch: epoch, Path: encrypted, Mode: "replace", Passphrase: &wrong, ExpectedSourceSha256: inspection.SourceSha256}); err == nil {
		t.Fatal("wrong backup passphrase accepted")
	}
	if page, _, err := library.reader().HistoryPage(ctx, protocol.DesktopPageParams{Limit: 10}, protocol.RuntimeState{ServiceInstanceId: instance, PrivacyEpoch: epoch}); err != nil || len(page) != 1 {
		t.Fatalf("failed replacement changed history: %d %v", len(page), err)
	}
	restore := protocol.BackupImportParams{ServiceInstanceId: instance, ExpectedEpoch: epoch, Path: encrypted, Mode: "replace", Passphrase: &password, ExpectedSourceSha256: inspection.SourceSha256}
	wrongBackupHost := restore
	wrongBackupHost.ServiceInstanceId = "replaced-host"
	if _, err := library.ImportBackup(ctx, wrongBackupHost); err == nil {
		t.Fatal("backup replacement was accepted by a different Host")
	}
	imported, err = library.ImportBackup(ctx, restore)
	if err != nil || imported.Imported != 1 || imported.Mode != "replace" {
		t.Fatalf("encrypted restore: %+v %v", imported, err)
	}
	t.Log("verified backup fingerprints, legacy inspection, and rejection of rewritten bytes before replacement")
	query := "bridge-marker"
	search := protocol.DesktopPageParams{Query: &query, Limit: 40}
	rows, pageScope, err := library.reader().HistoryPage(ctx, search, protocol.RuntimeState{ServiceInstanceId: instance, PrivacyEpoch: epoch})
	if err != nil || len(rows) != 1 || pageScope.ServiceInstanceId != instance {
		t.Fatalf("search: %+v %v", rows, err)
	}
	if err := library.SetPasteQueue(ctx, epoch, []int64{rows[0].Id}); err != nil {
		t.Fatal(err)
	}
	if queue, err := library.PasteQueue(ctx, epoch); err != nil || len(queue) != 1 || queue[0] != rows[0].Id {
		t.Fatalf("queue order: %v %v", queue, err)
	}
	t.Run("owned queue clear", func(t *testing.T) {
		access := protocol.LibraryStateParams{ServiceInstanceId: instance, ExpectedEpoch: epoch}
		seen, err := library.PasteQueueStatusOwned(ctx, access)
		if err != nil || seen.Count != 1 {
			t.Fatalf("queue status: %+v %v", seen, err)
		}
		clear := protocol.QueueReplaceParams{ServiceInstanceId: instance, ExpectedEpoch: epoch,
			ExpectedRevision: &seen.Revision, Ids: []int64{}}
		if err := library.SetPasteQueue(ctx, epoch, []int64{rows[0].Id, rows[0].Id}); err != nil {
			t.Fatal(err)
		}
		err = library.ClearPasteQueueOwned(ctx, clear)
		var remote *client.RemoteError
		if !errors.As(err, &remote) || remote.Code != protocol.WireErrorCodeHistoryRevisionChanged {
			t.Fatalf("stale queue clear did not report a revision conflict: %v", err)
		}
		current, err := library.PasteQueueStatusOwned(ctx, access)
		if err != nil || current.Count != 2 || current.Revision == seen.Revision {
			t.Fatalf("conflict changed the newer queue: %+v %v", current, err)
		}
		clear.ExpectedRevision = &current.Revision
		replacement := clear
		replacement.ServiceInstanceId = "replacement-host"
		if err := library.ClearPasteQueueOwned(ctx, replacement); err == nil {
			t.Fatal("clear was accepted for a different Host with the same epoch")
		}
		staleEpoch := clear
		staleEpoch.ExpectedEpoch++
		if err := library.ClearPasteQueueOwned(ctx, staleEpoch); err == nil {
			t.Fatal("clear was accepted with the wrong epoch")
		}
		if err := library.ClearPasteQueueOwned(ctx, clear); err != nil {
			t.Fatal(err)
		}
		if queue, err := library.PasteQueue(ctx, epoch); err != nil || len(queue) != 0 {
			t.Fatalf("owned queue clear: %v %v", queue, err)
		}
	})
	page, pageTagScope, err := library.reader().TagPage(ctx, protocol.DesktopTagPageParams{ServiceInstanceId: instance, Tag: "fixture", SortBy: "time", Limit: 40, ExpectedEpoch: epoch})
	if err != nil || pageTagScope.ServiceInstanceId != instance || pageTagScope.PrivacyEpoch != epoch || page.Total != 1 || len(page.Items) != 1 || page.Items[0].Id != rows[0].Id {
		t.Fatalf("tag page: %+v %v", page, err)
	}
	t.Run("native history and tags retain the authenticated page scope", func(t *testing.T) {
		ownerState, err := library.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		read := historyhost.BindReader(library.reader())
		for _, filter := range []history.Filter{{Query: query}, {Tag: "fixture", Sort: "time"}} {
			var model history.Model
			model.Reset(ownerState.State, filter)
			request := model.Request()
			native, err := read(ctx, request)
			if err != nil || len(native.Rows) != 1 || native.Rows[0].Id != rows[0].Id || native.More ||
				native.State.ServiceInstanceId != instance || native.State.PrivacyEpoch != epoch {
				t.Fatalf("native query %v differs from the initial row identity or scope: %+v %v", filter, native.State, err)
			}
			other := ownerState.State
			other.ServiceInstanceId = "other-original-host"
			model.Reset(other, filter)
			request = model.Request()
			if native, err := read(ctx, request); err == nil || err.Error() != "ClipboardHostInstanceChanged" || len(native.Rows) != 0 {
				t.Fatalf("native query used another host: %d %v", len(native.Rows), err)
			}
		}
		if page.NextOffset != nil || page.HasMore {
			t.Fatal("unexpected continuation in single-entry tag page")
		}
		empty, emptyScope, err := library.reader().TagPage(ctx, protocol.DesktopTagPageParams{
			ServiceInstanceId: instance, Tag: "fixture", SortBy: "time", Offset: 1, Limit: 40, ExpectedEpoch: epoch,
		})
		if err != nil || emptyScope != pageTagScope || len(empty.Items) != 0 || empty.NextOffset != nil || empty.HasMore {
			t.Fatalf("empty native tag page: %+v %+v %v", empty, emptyScope, err)
		}
	})
	params := protocol.DesktopEntryParams{Id: rows[0].Id, ExpectedEpoch: epoch, ServiceInstanceId: instance}
	icon, err := library.SourceIcon(ctx, params)
	if err != nil || icon == nil || !strings.HasPrefix(*icon, "data:image/png;base64,") {
		t.Fatalf("source icon missing: %v", err)
	}
	iconPNG, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(*icon, "data:image/png;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := png.DecodeConfig(bytes.NewReader(iconPNG)); err != nil {
		t.Fatalf("invalid source icon PNG: %v", err)
	}
	if runtime.GOOS == "linux" && !bytes.Equal(iconPNG, ocrFixture) {
		t.Fatal("source icon differs from installed application icon")
	}
	action := "ignore_source"
	presentation := protocol.RuntimeState{ServiceInstanceId: instance, PrivacyEpoch: epoch}
	feedback := privacyfeedback.New(presentation, params.Id, action)
	decision, err := library.PolicyDecision(ctx, feedback.DecisionRequest())
	if err != nil || decision.Reason == "" || decision.SourceApp == nil ||
		!feedback.FinishDecision(presentation, decision, err) || feedback.Failed() {
		t.Fatalf("policy decision: %+v %v", decision, err)
	}
	policy, ok := feedback.Confirm(presentation)
	if !ok {
		t.Fatal("could not confirm the decision")
	}
	wrongDecision := policy
	otherToken := strings.Repeat("0", 64)
	wrongDecision.FeedbackToken = &otherToken
	var feedbackError *client.RemoteError
	if _, err := library.PolicyFeedback(ctx, wrongDecision); !errors.As(err, &feedbackError) ||
		feedbackError.Code != protocol.WireErrorCodeHistoryRevisionChanged {
		t.Fatalf("policy accepted a different decision token: %v", err)
	}
	changed, err := library.PolicyFeedback(ctx, policy)
	if err != nil || changed.State.PrivacyEpoch <= epoch {
		t.Fatalf("policy feedback: %+v %v", changed, err)
	}
	if _, err := library.PolicyRules(ctx, epoch); err == nil {
		t.Fatal("stale policy rules read succeeded")
	}
	var ruleManager privacyrules.Controller
	policyScope := privacyrules.Scope{Instance: instance, Epoch: changed.State.PrivacyEpoch}
	read, ok := ruleManager.BeginRead(policyScope)
	if !ok {
		t.Fatal("could not open the policy manager")
	}
	rules, err := library.PolicyRulesOwned(ctx, read.Params())
	if err != nil || len(rules) != 1 || rules[0].Kind != action {
		t.Fatalf("policy rules: %+v %v", rules, err)
	}
	if !ruleManager.FinishRead(read, policyScope, rules, nil) || !ruleManager.Confirm(policyScope, rules[0].Id) {
		t.Fatal("could not confirm removal from the authorized list")
	}
	remove, ok := ruleManager.BeginRemoval(policyScope, rules[0].Id)
	if !ok {
		t.Fatal("could not prepare the removal")
	}
	wrongHost := remove.Params()
	wrongHost.ServiceInstanceId = "previous-host"
	if _, err := library.RemovePolicyRuleOwned(ctx, wrongHost); err == nil {
		t.Fatal("another Host's confirmation removed the rule")
	}
	removed, err := library.RemovePolicyRuleOwned(ctx, remove.Params())
	if err != nil || removed.State.PrivacyEpoch <= changed.State.PrivacyEpoch {
		t.Fatalf("remove policy rule: %+v %v", removed, err)
	}
	if !ruleManager.FinishRemoval(remove, policyScope, nil) || ruleManager.View().Started {
		t.Fatal("a successful removal did not invalidate the original list")
	}
	epoch = removed.State.PrivacyEpoch
	params.ExpectedEpoch = epoch
	if rules, err := library.PolicyRules(ctx, epoch); err != nil || len(rules) != 0 {
		t.Fatalf("removed policy still listed: %+v %v", rules, err)
	}
	catalog, err := library.ToolCatalog(ctx)
	if err != nil || len(catalog.Transforms) == 0 || len(catalog.ContentKinds) == 0 {
		t.Fatalf("tool catalog: %+v %v", catalog, err)
	}
	kinds, err := library.Classify(ctx, "user@example.com")
	if err != nil || len(kinds) != 1 || kinds[0] != "email" {
		t.Fatalf("classify: %v %v", kinds, err)
	}
	transformed, err := library.Transform(ctx, protocol.ToolTransformParams{Kind: "to_uppercase", Text: "café ß 你好"})
	if err != nil || transformed != "CAFÉ SS 你好" {
		t.Fatalf("transform: %q %v", transformed, err)
	}
	for format, marker := range map[string]string{"svg": "<svg", "png": "data:image/png;base64,iVBOR"} {
		qr, err := library.QR(ctx, protocol.ToolQrParams{Format: format, Content: query})
		if err != nil || !strings.Contains(qr, marker) {
			t.Fatalf("QR %s: %v", format, err)
		}
	}
	qr, err := library.reader().HistoryQR(ctx, params)
	if err != nil || qr.ContentSha256 == "" || !strings.Contains(qr.Summary, query) || previewSourceImage(qr.Image) == nil {
		t.Fatalf("desktop QR preview did not bind a decodable image to the selected entry: %v", err)
	}
	staleQR := params
	staleQR.ExpectedEpoch--
	if qr, err := library.reader().HistoryQR(ctx, staleQR); err == nil || qr.Image != "" {
		t.Fatal("stale privacy epoch returned a QR preview")
	}
	t.Log("verified authenticated native QR decoding and stale-epoch rejection")
	engine, err := library.OcrEngine(ctx)
	if err != nil || engine.EngineName == "" {
		t.Fatalf("OCR engine: %+v %v", engine, err)
	}
	ocr := protocol.ManualOcrParams{Id: params.Id, ExpectedEpoch: epoch, ServiceInstanceId: instance}
	ocrStatus, err := library.OcrText(ctx, false, ocr)
	if err != nil || ocrStatus.Status != "pending" || ocrStatus.Text != nil {
		t.Fatalf("OCR status: %+v %v", ocrStatus, err)
	}
	if _, err := library.OcrText(ctx, true, ocr); err == nil {
		t.Fatal("recognized a non-image history entry")
	}
	t.Run("recognize PNG and read stored text", func(t *testing.T) {
		body := "data:image/png;base64," + base64.StdEncoding.EncodeToString(ocrFixture)
		id, err := library.AddManual(ctx, body, protocol.ManualEntryParams{ExpectedEpoch: epoch, ContentType: "image", Tags: []string{}})
		if err != nil {
			t.Fatal(err)
		}
		t.Run("concurrent thumbnails and reveals survive snapshot contention", func(t *testing.T) {
			host, err := owner.DesktopConnection(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer host.Close()
			var held [4]protocol.BodySnapshot
			for i := range held {
				if err := host.Call(ctx, protocol.MethodDesktopSettingsPreferences,
					protocol.LibraryStateParams{ServiceInstanceId: instance, ExpectedEpoch: epoch}, "BodySnapshot", &held[i]); err != nil {
					t.Fatal(err)
				}
			}
			var workers sync.WaitGroup
			for i := range 24 {
				workers.Go(func() {
					request := protocol.DesktopEntryParams{Id: id, ServiceInstanceId: instance, ExpectedEpoch: epoch, Reveal: i%2 == 0}
					if i%2 != 0 {
						dimension := uint32(384)
						request.ThumbnailDimension = &dimension
					}
					entry, _, err := library.reader().Entry(ctx, request)
					if err != nil || !strings.HasPrefix(entry.Content, "data:image/png;base64,") {
						t.Errorf("read %d lost an available image: %v", i, err)
					}
				})
			}
			time.Sleep(80 * time.Millisecond)
			for _, body := range held {
				var prefs protocol.DesktopPreferences
				if err := host.ReadSnapshot(ctx, body, "DesktopPreferences", &prefs); err != nil {
					t.Error(err)
				}
			}
			workers.Wait()
		})
		image := protocol.ManualOcrParams{ServiceInstanceId: instance, ExpectedEpoch: epoch, Id: id}
		result, err := library.OcrText(ctx, true, image)
		if !engine.Available {
			var remote *client.RemoteError
			if os.Getenv("DZC_TEST_REQUIRE_OCR") == "1" || !errors.As(err, &remote) || remote.Code != protocol.WireErrorCodeUnsupportedCapability {
				t.Fatalf("OCR engine unavailable: %s, recognition error: %v", engine.EngineName, err)
			}
			t.Logf("%s is unavailable; verified explicit refusal", engine.EngineName)
			return
		}
		if err != nil || result.Status != "done" || result.Text == nil {
			t.Fatalf("real %s recognition: %+v %v", engine.EngineName, result, err)
		}
		if strings.Join(strings.Fields(*result.Text), " ") != "DESKTOP TEST" {
			t.Fatalf("%s recognized the fixture as %q", engine.EngineName, *result.Text)
		}
		stored, err := library.OcrText(ctx, false, image)
		if err != nil || stored.Status != "done" || stored.Text == nil || *stored.Text != *result.Text {
			t.Fatalf("stored OCR differs: %+v %v", stored, err)
		}
		t.Logf("verified %s recognized the fixture pixels and persisted the full text", engine.EngineName)
	})
	paste := protocol.DesktopCopyParams{Id: rows[0].Id, ExpectedEpoch: epoch, ServiceInstanceId: instance, Paste: true}
	// Retire the real events socket and reconnect before the user's first click.
	var remote *client.RemoteError
	if err := watcher.target.Capture(ctx); err != nil && (!errors.As(err, &remote) || remote.Code != protocol.WireErrorCodeUnavailable) {
		t.Fatal(err)
	}
	disconnectWatcher()
	resumed, err := watcher.Changes(ctx, &changes.State.EventSequence)
	if err != nil || !watcher.target.NeedsCapture() || resumed.State.ServiceInstanceId != instance || resumed.State.EventSequence < changes.State.EventSequence {
		t.Fatalf("subscription recovery failed or retained the paste target: %v", err)
	}
	if outcome, err := watcher.CopyEntry(ctx, paste); err != nil || outcome != "target_required" {
		t.Fatalf("first paste after reconnect: %q %v", outcome, err)
	}
	fresh, err := owner.DesktopConnection(ctx)
	if err != nil {
		t.Fatal(err)
	}
	err = fresh.PasteWindowSelection(ctx, paste)
	fresh.Close()
	if !errors.As(err, &remote) || remote.Code != protocol.WireErrorCodeNotFound {
		t.Fatalf("paste without this connection's foreground target: %v", err)
	}
	tagCatalog := new(taglibrary.Catalog)
	catalogState := protocol.RuntimeState{ServiceInstanceId: instance, PrivacyEpoch: epoch}
	tagContext, tagRead := tagCatalog.Begin(ctx, catalogState)
	counts, err := library.reader().TagCounts(tagContext, tagRead.Scope())
	if err != nil || !tagCatalog.Complete(tagRead, catalogState, taglibrary.NewSnapshot(counts), err) ||
		tagCatalog.Snapshot().Count("fixture") != 1 {
		t.Fatalf("tag counts: %v %v", counts, err)
	}
	staleCatalog := tagRead.Scope()
	staleCatalog.ServiceInstanceId = "retired-tag-host"
	if _, err := library.reader().TagCounts(ctx, staleCatalog); err == nil {
		t.Fatal("the tag directory accepted a retired Host")
	}
	summary, summaryScope, err := library.reader().Summary(ctx, params)
	if err != nil || summary.Id != rows[0].Id || summaryScope.ServiceInstanceId != instance {
		t.Fatalf("summary: %+v %v", summary, err)
	}
	entry, entryScope, err := library.reader().Entry(ctx, params)
	if err != nil || entry.Content != query || entryScope.ServiceInstanceId != instance || entryScope.PrivacyEpoch != epoch {
		t.Fatalf("Native entry content and state: %v %v", entryScope, err)
	}
	stale := params
	stale.ServiceInstanceId = "other-instance"
	if _, _, err := library.reader().Entry(ctx, stale); err == nil {
		t.Fatal("accepted another Host instance")
	}
	tagAuthority := protocol.RuntimeState{ServiceInstanceId: instance, PrivacyEpoch: epoch}
	tagScope := protocol.LibraryStateParams{ServiceInstanceId: instance, ExpectedEpoch: epoch}
	otherTagScope := tagScope
	otherTagScope.ServiceInstanceId = "other-instance"
	if err := library.EditTag(ctx, "create", "wrong-profile", "", otherTagScope); !errors.Is(err, client.ErrProtocol) {
		t.Fatalf("tag creation through a replacement Host: %v", err)
	}
	applyCatalog := func(action tagedit.Action, selected, value string) {
		t.Helper()
		form := tagedit.NewCatalogForm(tagAuthority, action, selected)
		form.Value = value
		request, _ := form.Begin(tagAuthority, selected, nil)
		if request == nil {
			t.Fatalf("tag form rejected %s", action)
		}
		err := library.EditTag(ctx, string(request.Action), request.Name, request.NewName, request.Scope)
		if !form.Finish(request, tagAuthority, selected, err) {
			t.Fatalf("tag write %s: %v", action, err)
		}
	}
	applyCatalog(tagedit.Create, "", "extra")
	pinned := true
	mutation := protocol.DesktopMutationParams{Id: params.Id, ServiceInstanceId: instance, ExpectedEpoch: epoch, Action: "pin", Pinned: &pinned}
	if id, err := library.MutateEntry(ctx, mutation); err != nil || id != params.Id {
		t.Fatalf("pin: %d %v", id, err)
	}
	if err := library.ReorderPins(ctx, [][2]int64{{params.Id, 6}}, epoch); err != nil {
		t.Fatal(err)
	}
	tagReader := library.reader()
	rowBeforeTags, _, err := tagReader.Summary(ctx, params)
	if err != nil {
		t.Fatal(err)
	}
	entryTags := tagedit.NewEntryForm(tagAuthority, rowBeforeTags)
	for _, name := range rowBeforeTags.Tags {
		entryTags.Remove(name)
	}
	entryTags.Name = "extra"
	entryChange, _ := entryTags.Begin(tagAuthority)
	if entryChange == nil {
		t.Fatal("entry tag form rejected the real summary")
	}
	err = entryChange.Apply(ctx, tagReader.Summary, library.MutateEntry)
	if !entryTags.Finish(entryChange, tagAuthority, err) {
		t.Fatalf("edit tags on the real entry: %v", err)
	}
	applyCatalog(tagedit.Rename, "extra", "renamed")
	entry, _, err = library.reader().Entry(ctx, params)
	if err != nil || !entry.IsPinned || entry.PinnedOrder != 6 || len(entry.Tags) != 1 || entry.Tags[0] != "renamed" {
		t.Fatalf("stored row metadata: %+v %v", entry, err)
	}
	// Clearing history must preserve pinned or tagged rows.
	if err := library.ClearHistory(ctx, epoch); err != nil {
		t.Fatal(err)
	}
	var batch tagbatch.Controller
	batchScope := tagbatch.Scope{Tag: "renamed", Instance: instance, Epoch: epoch, Generation: 1}
	batch.SetEnabled(true, batchScope.Generation)
	if !batch.Toggle(params.Id) {
		t.Fatal("the controller could not select the tagged row")
	}
	confirmation := batch.Prepare(batchScope, 1)
	request, ok := batch.Dispatch(confirmation, batchScope)
	if !ok {
		t.Fatal("the current confirmation was rejected")
	}
	staleBatch := request
	staleBatch.ServiceInstanceId = "replaced-host"
	if _, err := library.DeleteTagEntries(ctx, staleBatch); err == nil {
		t.Fatal("the Service accepted a deletion bound to another Host")
	}
	deleted, err := library.DeleteTagEntries(ctx, request)
	if err != nil || deleted != 1 {
		t.Fatalf("delete selected tag entry: %d %v", deleted, err)
	}
	if rows, _, err := library.reader().HistoryPage(ctx, search, protocol.RuntimeState{ServiceInstanceId: instance, PrivacyEpoch: epoch}); err != nil || rows == nil || len(rows) != 0 {
		t.Fatalf("deleted row remained searchable: %+v %v", rows, err)
	}
	applyCatalog(tagedit.Remove, "renamed", "")
	manual := protocol.ManualEntryParams{ContentType: "text", Tags: []string{"manual"}, ExpectedEpoch: epoch, ServiceInstanceId: instance}
	body := strings.Repeat("文字🎋 ", 24000)
	id, err := library.AddManual(ctx, body, manual)
	if err != nil {
		t.Fatal(err)
	}
	manualTarget := protocol.DesktopEntryParams{Id: id, ServiceInstanceId: instance, ExpectedEpoch: epoch}
	manualRow, _, err := library.reader().Entry(ctx, manualTarget)
	if err != nil || manualRow.Content != body || manualRow.SourceApp != "Manual" || len(manualRow.Tags) != 1 || manualRow.Tags[0] != "manual" {
		t.Fatalf("chunked manual entry not stored intact: id=%d error=%v", id, err)
	}
	reader := library.reader()
	if content, _, err := reader.LoadEntryEdit(ctx, manualTarget, manualRow.Timestamp+1, manualRow.ContentType); err == nil || content != "" {
		t.Fatal("the editor loaded content for a changed row")
	}
	content, edit, err := reader.LoadEntryEdit(ctx, manualTarget, manualRow.Timestamp, manualRow.ContentType)
	if err != nil || content != body {
		t.Fatalf("the native editor could not load the original content: %v", err)
	}
	const editedBody = "editor fixture changed in another window"
	if err := reader.SaveEntryEdit(ctx, edit, editedBody, false); err != nil {
		t.Fatalf("the first editor could not save: %v", err)
	}
	if err := reader.SaveEntryEdit(ctx, edit, "stale editor draft", false); !errors.As(err, &remote) || remote.Code != protocol.WireErrorCodeHistoryRevisionChanged {
		t.Fatalf("a stale editor did not receive a conflict: %v", err)
	}
	manualRow, _, err = library.reader().Entry(ctx, manualTarget)
	if err != nil || manualRow.Content != editedBody {
		t.Fatalf("the first edit did not survive the stale write: %v", err)
	}
	_, beforePrivacy, err := reader.LoadEntryEdit(ctx, manualTarget, manualRow.Timestamp, manualRow.ContentType)
	if err != nil {
		t.Fatal(err)
	}
	inFlight, err := owner.DesktopConnection(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer inFlight.Close()
	var begun protocol.CaptureBeginResult
	if err := inFlight.Call(ctx, protocol.MethodDesktopHistoryManualBegin, manual, "CaptureBeginResult", &begun); err != nil || begun.CaptureId == nil {
		t.Fatalf("begin manual entry: %v", err)
	}
	var sessionChange privacysession.Controller
	originalSession := protocol.RuntimeState{ServiceInstanceId: instance, PrivacyEpoch: epoch}
	switchOn := sessionChange.Begin(originalSession, true)
	after, err := library.SetPrivacyOwned(ctx, switchOn.Params())
	if err != nil || !after.Privacy.Active || after.State.PrivacyEpoch == epoch {
		t.Fatalf("set privacy: %+v %v", after, err)
	}
	if accepted, err := sessionChange.Finish(switchOn, originalSession, after, nil); !accepted || err != nil {
		t.Fatalf("the original session did not accept the receipt: %v", err)
	}
	oldSwitch := protocol.DesktopPrivacySetParams{ServiceInstanceId: instance, ExpectedEpoch: epoch, Active: false}
	if _, err := library.SetPrivacyOwned(ctx, oldSwitch); !errors.As(err, &remote) || remote.Code != protocol.WireErrorCodePrivacyEpochChanged {
		t.Fatalf("the old session disabled the current one: %v", err)
	}
	if _, _, err := library.reader().Entry(ctx, params); err == nil {
		t.Fatal("accepted stale epoch")
	}
	if _, _, err := library.reader().HistoryPage(ctx, search, protocol.RuntimeState{ServiceInstanceId: instance, PrivacyEpoch: epoch}); err == nil {
		t.Fatal("accepted stale search")
	}
	if err := library.EditTag(ctx, "create", "stale", "", tagScope); !errors.As(err, &remote) || remote.Code != protocol.WireErrorCodePrivacyEpochChanged {
		t.Fatalf("stale metadata edit: %v", err)
	}
	var saved protocol.DesktopMutationResult
	if err := inFlight.Call(ctx, protocol.MethodDesktopHistoryManualFinish, protocol.ManualEntryFinish{CaptureId: *begun.CaptureId}, "DesktopMutationResult", &saved); err == nil {
		t.Fatal("manual upload survived a privacy transition")
	}
	manual.ExpectedEpoch = after.State.PrivacyEpoch
	if _, err := library.AddManual(ctx, "private manual note", manual); !errors.As(err, &remote) || remote.Code != protocol.WireErrorCodeManualPersistenceConfirmationRequired {
		t.Fatalf("private save without confirmation: %v", err)
	}
	if err := reader.SaveEntryEdit(ctx, beforePrivacy, "write under a retired epoch", true); !errors.As(err, &remote) || remote.Code != protocol.WireErrorCodePrivacyEpochChanged {
		t.Fatalf("an editor from a previous privacy epoch was able to save: %v", err)
	}
	manualTarget.ExpectedEpoch = after.State.PrivacyEpoch
	_, privateEdit, err := reader.LoadEntryEdit(ctx, manualTarget, manualRow.Timestamp, manualRow.ContentType)
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.SaveEntryEdit(ctx, privateEdit, "private edit", false); !errors.As(err, &remote) || remote.Code != protocol.WireErrorCodeManualPersistenceConfirmationRequired {
		t.Fatalf("the private editor did not require explicit persistence confirmation: %v", err)
	}
	if err := reader.SaveEntryEdit(ctx, privateEdit, "confirmed private edit", true); err != nil {
		t.Fatalf("confirmed private edit: %v", err)
	}
	scope := protocol.LibraryStateParams{ServiceInstanceId: "other-service", ExpectedEpoch: after.State.PrivacyEpoch}
	if err := reader.AddEntryText(ctx, scope, "text", "entry for a retired service", "", true); !errors.Is(err, client.ErrProtocol) {
		t.Fatalf("manual editor accepted the wrong service instance: %v", err)
	}
	t.Log("verified native editor conflicts, epoch binding and persistence confirmation")
	manual.ConfirmPersistence = true
	if id, err := library.AddManual(ctx, "confirmed manual note", manual); err != nil || id <= 0 {
		t.Fatalf("confirmed manual note: %d %v", id, err)
	}
	switchOff := sessionChange.Begin(after.State, false)
	ended, err := library.SetPrivacyOwned(ctx, switchOff.Params())
	if accepted, finishErr := sessionChange.Finish(switchOff, after.State, ended, err); !accepted || finishErr != nil || ended.Privacy.Active {
		t.Fatalf("the current session could not disable privacy: %v", finishErr)
	}
}
