package main

import (
	"context"

	"fyne.io/systray"
	"github.com/egoist/mygo"
)

type linuxResidentTray struct {
	close func()
}

// AppIndicator may route both buttons to its menu. A StatusNotifierItem
// advertising Activate lets the desktop panel route its primary action.
func newResidentTray(icon []byte, actions []residentTrayAction) residentTray {
	ctx, cancel := context.WithCancel(context.Background())
	systray.SetOnTapped(func() {
		mygo.RunOnMain(func() {
			if ctx.Err() == nil {
				actions[0].run()
			}
		})
	})
	systray.SetTitle("DezirClip")
	systray.SetTooltip("DezirClip")
	systray.SetIcon(icon)
	start, end := systray.RunWithExternalLoop(func() {
		for _, action := range actions {
			item := systray.AddMenuItem(action.label, "")
			go func() {
				for {
					select {
					case <-ctx.Done():
						return
					case <-item.ClickedCh:
						mygo.RunOnMain(func() {
							if ctx.Err() == nil {
								action.run()
							}
						})
					}
				}
			}()
		}
	}, nil)
	start()
	return &linuxResidentTray{close: func() {
		cancel()
		end()
	}}
}

func (*linuxResidentTray) SetVisible(visible bool) error {
	if visible {
		systray.Show()
	} else {
		systray.Hide()
	}
	return nil
}

func (*linuxResidentTray) SetIcon(icon []byte) error {
	systray.SetIcon(icon)
	return nil
}

func (*linuxResidentTray) Available() bool { return trayHostAvailable(nil) }
func (t *linuxResidentTray) Close()        { t.close() }
