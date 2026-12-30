package main

import (
	"context"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/model"
)

func TestQueueActionsUseSettingsAppearance(t *testing.T) {
	for _, theme := range model.BuiltinThemes() {
		for _, mode := range []string{"light", "dark"} {
			t.Run(theme.ID+"/"+mode, func(t *testing.T) {
				for _, failed := range []bool{false, true} {
					n := &nativeMain{theme: theme.ID, mode: mode, windows11: true,
						preferences: map[string]string{"app.language": "zh", "app.sequential_mode": "true"}}
					n.configureThemes(n.theme, "", "")
					n.presentation = newNativePresentation()
					n.settingsUI = &nativeSettingsView{bindings: make(map[uint64]func())}
					n.history.Reset(protocol.RuntimeState{ServiceInstanceId: "fixture", PrivacyEpoch: 1}, history.Filter{})
					n.queueCount.Bind(n.history.State())
					label := n.text("sequential_paste_clear_queue")
					var err error
					if failed {
						label, err = n.text("common_retry"), context.DeadlineExceeded
					}
					n.queueCount.FinishRead(n.queueCount.BeginRead(), protocol.QueueStatus{Count: 2, Revision: "two"}, err)
					n.syncNativeView()
					// Compare the actual row to a normal action painted by the same
					// recipe. Sample its padding so fonts and text shaping don't matter.
					render := func(reference bool) *ui.Tester {
						return ui.NewTester(func() {
							c := ui.Current()
							n.applyWindowTheme(c, n.preset().Tokens())
							ui.Column().Style(style.Width(450), style.Gap(8), style.Align(style.Start)).Children(func() {
								if reference {
									n.settingsForm().Action(c, label, nil, false)
								} else {
									n.sequentialSettings(c)
								}
							})
						}, 450, 254)
					}
					want, got := render(true), render(false)
					sample := func(view *ui.Tester, hover bool) (float32, float32, color.RGBA) {
						view.Advance(time.Second)
						r, ok := view.Find(label)
						if !ok {
							t.Fatalf("%s not visible: %v", label, view.Texts())
						}
						if hover {
							view.MoveTo(r.Center())
							view.Advance(time.Second)
						}
						return r.W, r.H, view.Image().RGBAAt(int(r.X+4), int(r.Center().Y))
					}
					for _, hover := range []bool{false, true} {
						w, h, p := sample(want, hover)
						x, y, q := sample(got, hover)
						if x != w || y != h || q != p {
							t.Fatalf("%s (hover=%v): size/paint %gx%g %v, want %gx%g %v", label, hover, x, y, q, w, h, p)
						}
					}
					for _, busy := range []bool{true, false} {
						n.mutating = busy
						n.syncSettingsView()
						got.Frame()
						if button, ok := got.AccessByRole(ui.RoleButton, label); !ok || button.Disabled != busy {
							t.Fatalf("%s: wrong availability when busy=%v", label, busy)
						}
					}
				}
			})
		}
	}
}
