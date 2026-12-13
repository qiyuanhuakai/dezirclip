package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/qrpreview"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/native"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
)

func TestNativePortableQRUsesRecipeAndKeepsActionsInsideShortWindow(t *testing.T) {
	raw, err := presets.ReadRecipe("macos")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	light := doc["modes"].(map[string]any)["light"].(map[string]any)
	recipes := light["recipes"].(map[string]any)
	recipes["primaryButton"].(map[string]any)["default"].(map[string]any)["fill"] = "warning"
	warning := style.Hex(light["tokens"].(map[string]any)["warning"].(string))
	encoded, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	portable := json.RawMessage(encoded)
	catalog, err := json.Marshal([]protocol.DesktopThemePackage{{
		Format: "dezirclip-theme", Version: 2, Id: "qr-test", Name: "QR test", Base: "macos", Recipe: &portable,
	}})
	if err != nil {
		t.Fatal(err)
	}
	window := nativeMain{session: t.Context(), mode: "light", preferences: map[string]string{"app.language": "en"}}
	window.configureThemes("custom:qr-test", "", string(catalog))
	window.theme = "custom:qr-test"
	setHistoryInstance(&window.history, "fixture")
	form := native.NewQRDialog(qrpreview.New(t.Context(), protocol.DesktopEntryParams{Id: 17, ServiceInstanceId: "fixture"}))
	window.qr = form
	t.Cleanup(window.closeQR)
	posted := make(chan func(), 1)
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"><rect width="8" height="8"/></svg>`
	form.Load(func(context.Context, protocol.DesktopEntryParams) (protocol.DesktopQrPreview, error) {
		return protocol.DesktopQrPreview{
			Image:   "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg)),
			Summary: strings.Repeat("QR preview source\n", 6), ContentSha256: "loaded digest",
		}, nil
	}, func(apply func()) { posted <- apply })
	const width, height = 300, 206
	view := ui.NewTester(window.windowContent(), width, height)
	copyLabel, closeLabel := window.text("native_qr_copy_svg"), window.text("common_close")
	if button, ok := view.AccessByRole(ui.RoleButton, copyLabel); !ok || !button.Disabled {
		t.Fatalf("copy must stay disabled while the authorized preview is pending: %+v", button)
	}
	select {
	case apply := <-posted:
		apply()
	case <-time.After(3 * time.Second):
		t.Fatal("QR preview did not post its result")
	}
	view.Frame()
	view.MoveTo(ui.Point{X: 1, Y: 1})
	for _, label := range []string{copyLabel, closeLabel} {
		button, ok := view.AccessByRole(ui.RoleButton, label)
		bounds := button.Bounds
		if !ok || button.Disabled || button.Offscreen || bounds.X < 0 || bounds.Y < 0 ||
			bounds.X+bounds.W > width || bounds.Y+bounds.H > height {
			t.Fatalf("%s is not reachable below the scrollable preview: %+v", label, button)
		}
	}
	copyButton, _ := view.AccessByRole(ui.RoleButton, copyLabel)
	got := view.Image().RGBAAt(int(copyButton.Bounds.X+6), int(copyButton.Bounds.Center().Y))
	if want := (color.RGBA{R: warning.R, G: warning.G, B: warning.B, A: warning.A}); got != want {
		t.Fatalf("copy button fill = %v, want the portable primary button fill %v", got, want)
	}
	view.Key(0, ui.KeyTab)
	closeButton, _ := view.AccessByRole(ui.RoleButton, closeLabel)
	copyButton, _ = view.AccessByRole(ui.RoleButton, copyLabel)
	if !closeButton.Focused && !copyButton.Focused {
		t.Fatal("keyboard focus could not reach the QR dialog actions")
	}

	releaseCopy := make(chan struct{})
	if !form.Controller.Copy(func(ctx context.Context, request protocol.DesktopQrCopyParams) error {
		if request.Id != 17 || request.ServiceInstanceId != "fixture" || request.ContentSha256 != "loaded digest" {
			t.Errorf("copy escaped its authorized preview: %+v", request)
		}
		select {
		case <-releaseCopy:
			return qrpreview.ErrChanged
		case <-ctx.Done():
			return ctx.Err()
		}
	}, func(apply func()) { posted <- func() { apply(); form.Publish() } }) {
		t.Fatal("the loaded QR preview could not start a copy")
	}
	form.Publish()
	view.Frame()
	view.Key(0, ui.KeyEscape)
	if window.qr != form || !form.Open() {
		t.Fatal("Escape dismissed a busy QR dialog")
	}
	close(releaseCopy)
	select {
	case apply := <-posted:
		apply()
	case <-time.After(3 * time.Second):
		t.Fatal("copy did not report the stale preview")
	}
	view.Frame()
	closeButton, _ = view.AccessByRole(ui.RoleButton, closeLabel)
	copyButton, _ = view.AccessByRole(ui.RoleButton, copyLabel)
	if !copyButton.Disabled || closeButton.Disabled || closeButton.Offscreen ||
		closeButton.Bounds.Y+closeButton.Bounds.H > height || !view.HasText(window.text("native_qr_copy_failed")) {
		t.Fatalf("stale copy feedback made the short dialog unusable: copy=%+v, close=%+v", copyButton, closeButton)
	}
	view.Key(0, ui.KeyEscape)
	if window.qr != nil || form.Open() || form.Controller.State() != (qrpreview.Snapshot{}) {
		t.Fatal("Escape did not close the authorized preview and clear its content")
	}
}
