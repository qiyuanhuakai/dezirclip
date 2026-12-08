package main

import (
	"context"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

// All control state belongs to the UI thread. While one write is pending,
// subsequent slider movements replace the desired value for the next write.
type previewOpacityControl struct {
	value, committed int
	slider           *ui.Signal[float64]
	failure          *ui.Signal[bool]
	writing, failed  bool
	epoch, revision  uint64
	library          Library
	window           *mygo.Window
}

func (l *Library) previewOpacity(ctx context.Context) (int, error) {
	prefs, err := l.reader().CurrentPreferenceValues(ctx)
	if err != nil {
		return 0, err
	}
	return opacityPreference(prefs["app.preview_opacity"], prefs["app.surface_opacity"]), nil
}

func (o *previewOpacityControl) applyPreference(value int) bool {
	if o.writing {
		return false
	}
	o.revision++
	changed := o.value != value
	o.value, o.committed = value, value
	if o.slider != nil {
		o.slider.Set(float64(value))
	}
	return changed
}

func (o *previewOpacityControl) sliderValue() *ui.Signal[float64] {
	if o.slider == nil {
		o.slider = ui.NewSignal(float64(o.value))
	}
	return o.slider
}

func (o *previewOpacityControl) displayed() int { return int(o.sliderValue().Get()) }

func (o *previewOpacityControl) setFailure(failed bool) {
	o.failed = failed
	if o.failure != nil {
		o.failure.Set(failed)
	}
}

func (o *previewOpacityControl) reload() {
	if o.writing || o.window == nil {
		return
	}
	o.revision++
	version := o.revision
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		value, err := o.library.previewOpacity(ctx)
		mygo.RunOnMain(func() {
			if !o.window.IsDestroyed() && err == nil && version == o.revision {
				o.applyPreference(value)
			}
		})
	}()
}

func (o *previewOpacityControl) drawToolbar(c *ui.Context, a previewAppearance, options uikit.ViewerToolbarOptions) {
	if options.OpacityLabel != "" {
		options.Opacity = o.sliderValue()
		options.OnOpacityChange = func(value float64) {
			next := int(value)
			if o.value == next {
				return
			}
			o.value = next
			o.revision++
			o.setFailure(false)
			if !o.writing && o.window != nil {
				o.save()
			}
		}
	}
	a.drawToolbar(c, options)
	if o.failure == nil {
		o.failure = ui.NewSignal(o.failed)
	}
	ui.Show(o.failure, func() { ui.Text(a.Failed).Style(style.Wrap(true), style.TextColor(style.Palette.TextMuted)) })
}

func (a previewAppearance) drawToolbar(c *ui.Context, options uikit.ViewerToolbarOptions) {
	if a.toolbarKit == nil {
		a.kit().ViewerToolbar(c, options)
		return
	}
	portable := controls.ViewerToolbarOptions{
		Title: options.Title, DragLabel: options.DragLabel, OpacityLabel: options.OpacityLabel,
		Movable: options.Movable, Opacity: options.Opacity, OnOpacityChange: options.OnOpacityChange,
	}
	for _, action := range options.Actions {
		portable.Actions = append(portable.Actions, controls.ViewerToolbarAction(action))
	}
	if zoom := options.Zoom; zoom != nil {
		portable.Zoom = &controls.ViewerMagnification{
			Labels: controls.ViewerZoomLabels(zoom.Labels), Scale: zoom.Scale, Fit: zoom.Fit, Change: zoom.Change,
		}
	}
	a.toolbarKit.ViewerToolbar(c, portable)
}

func (o *previewOpacityControl) save() {
	value, epoch := o.value, o.epoch
	o.writing = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		err := o.library.SetSetting(ctx, "app.preview_opacity", strconv.Itoa(value), epoch)
		mygo.RunOnMain(func() {
			if o.window.IsDestroyed() {
				return
			}
			if o.epoch != epoch {
				o.writing = false
				o.reload()
				return
			}
			if err == nil {
				o.committed = value
			}
			if o.value != value {
				o.save()
				return
			}
			o.writing = false
			o.setFailure(err != nil)
			if err != nil {
				o.value = o.committed
				o.sliderValue().Set(float64(o.value))
			}
			o.reload()
		})
	}()
}
