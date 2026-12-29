package main

import (
	"context"
	"github.com/MoeForge/moego/json"
	"errors"
	"fmt"
	"image"
	"github.com/MoeForge/moego/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A viewer never mounts a live clipboard window. Events stop at its image,
// while real product components draw in a separate, short-lived renderer.
// This keeps both user input and the MyGo test clock out of the other tree.
type authorFrame struct {
	sampleFrame
	bitmap *ui.Bitmap
}

func (o sampleOptions) snapshot(ctx context.Context) (*authorFrame, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "dzc-sample-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	folder := filepath.Join(dir, "scene")
	args := []string{"--theme-preview", "--source", o.source, "--output", folder, "--mode", o.mode, "--scene", o.scene,
		"--width", strconv.Itoa(o.width), "--height", strconv.Itoa(o.height), "--scale", strconv.FormatFloat(o.scale, 'g', -1, 64), "--dock", o.dock, "--language", o.language}
	if o.timeMS >= 0 {
		args = append(args, "--time-ms", strconv.Itoa(o.timeMS))
	}
	if o.compact {
		args = append(args, "--compact")
	}
	if o.noBlur {
		args = append(args, "--no-blur")
	}
	if o.reduceMotion {
		args = append(args, "--reduce-motion")
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = dir
	if _, err = cmd.Output(); err != nil {
		if failed, ok := err.(*exec.ExitError); ok && len(failed.Stderr) > 0 {
			return nil, errors.New(strings.TrimSpace(string(failed.Stderr)))
		}
		return nil, err
	}
	report, err := os.ReadFile(filepath.Join(folder, "preview.json"))
	if err != nil {
		return nil, err
	}
	var frames []sampleFrame
	name := o.mode + "-" + o.scene + ".png"
	if json.Unmarshal(report, &frames) != nil || len(frames) != 1 || frames[0].File != name {
		return nil, errors.New("invalid preview report")
	}
	f, err := os.Open(filepath.Join(folder, name))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil, err
	}
	return newAuthorFrame(frames[0], img), nil
}

func newAuthorFrame(frame sampleFrame, img image.Image) *authorFrame {
	return &authorFrame{sampleFrame: frame, bitmap: ui.NewBitmap(img)}
}

func (f *authorFrame) inspect(x, y float32, box ui.Size) string {
	scale := min(box.Width/float32(f.Width), box.Height/float32(f.Height))
	if scale <= 0 {
		return ""
	}
	x = (x-box.Width*.5)/scale + float32(f.Width)*.5
	y = (y-box.Height*.5)/scale + float32(f.Height)*.5
	label := ""
	smallest := float32(f.Width*f.Height + 1)
	for _, entry := range f.Elements {
		b := entry.Bounds
		if x < b.X || x >= b.X+b.W || y < b.Y || y >= b.Y+b.H || b.W*b.H > smallest {
			continue
		}
		if entry.Role == "text" && label != "" {
			continue
		}
		label = fmt.Sprintf("%s   ·   %s   ·   %s   ·   %.0f × %.0f", entry.Name, entry.Role, strings.Join(entry.State, " + "), b.W, b.H)
		if entry.Role != "text" {
			smallest = b.W * b.H
		}
	}
	return label
}

type sampleViewer struct {
	o               sampleOptions
	frame           *ui.Signal[*authorFrame]
	note, selection *ui.Signal[string]
	serial          uint64
	cancel          context.CancelFunc
	ctx             context.Context
}

func (v *sampleViewer) refresh() {
	if v.cancel != nil {
		v.cancel()
	}
	v.serial++
	revision := v.serial
	opts := v.o
	ctx, cancel := context.WithCancel(v.ctx)
	v.cancel = cancel
	v.note.Set(mainLanguage(opts.language).text("author_rendering"))
	go func() {
		next, err := opts.snapshot(ctx)
		if ctx.Err() != nil {
			return
		}
		mygo.RunOnMain(func() {
			if ctx.Err() != nil || v.serial != revision {
				return
			}
			if err != nil {
				v.note.Set(mainLanguage(opts.language).text("author_retained") + "   ·   " + err.Error())
				return
			}
			v.frame.Set(next)
			v.selection.Set("")
			v.note.Set("")
		})
	}()
}

func (v *sampleViewer) watch(window *mygo.Window, previous os.FileInfo) {
	path := v.o.source
	ctx := v.ctx
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !window.IsVisible() {
				continue
			}
			now, _ := os.Lstat(path)
			if now == nil && previous == nil || now != nil && previous != nil && os.SameFile(now, previous) && now.Size() == previous.Size() && now.ModTime() == previous.ModTime() {
				continue
			}
			previous = now
			mygo.RunOnMain(func() {
				if ctx.Err() == nil {
					v.refresh()
				}
			})
		}
	}
}

func (v *sampleViewer) view() {
	language := mainLanguage(v.o.language)
	ui.Current().SetTheme(ui.LightTheme())
	ink, soft, selected := s.RGB(26, 46, 52), s.RGB(233, 239, 239), s.RGB(20, 98, 99)
	button := func(label string, on bool, click func()) {
		bg, fg := soft, ink
		if on {
			bg, fg = selected, s.RGB(255, 255, 255)
		}
		ui.ButtonBase().Label(label).Style(s.Background(bg), s.Height(32), s.PaddingX(7), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).
			OnClick(func() { click(); v.refresh() }).Children(func() { ui.Text(label).Style(s.TextColor(fg), s.FontSize(13)).PassThrough(true) })
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(14), s.Gap(9), s.Background(s.RGB(250, 252, 252))).Children(func() {
		ui.Dynamic(func() {
			current := v.frame.Get()
			v.note.Get()
			o := &v.o
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(5)).Children(func() {
				ui.Text(current.ID).Style(s.FontSize(16), s.TextColor(ink), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				button(language.text("author_light"), o.mode == "light", func() { o.mode = "light" })
				button(language.text("author_dark"), o.mode == "dark", func() { o.mode = "dark" })
				button(language.text("author_compact"), o.compact, func() { o.compact = !o.compact })
				button(language.text("author_solid"), o.noBlur, func() { o.noBlur = !o.noBlur })
				button(language.text("author_quiet"), o.reduceMotion, func() { o.reduceMotion = !o.reduceMotion })
				button(fmt.Sprintf("%d px", o.width), false, func() {
					if o.width >= 760 {
						o.width = 410
					} else {
						o.width = 1040
					}
				})
				button(fmt.Sprintf("%g×", o.scale), false, func() {
					if o.scale < 1.5 {
						o.scale = 1.5
					} else if o.scale < 2 {
						o.scale = 2
					} else {
						o.scale = 1
					}
				})
				button(language.text("author_reload"), false, func() {})
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				for i, label := range []string{language.text("author_history"), language.text("author_search"), language.text("author_tags"), language.text("settings"), language.text("author_menu"), language.text("author_dialog"), language.text("author_quick"), language.text("author_ring"), language.text("author_single"), language.text("author_preview")} {
					scene := sampleScenes[i]
					button(label, scene == o.scene, func() { o.scene = scene })
				}
				if o.scene == "ring" || o.scene == "single-ring" {
					edges := []string{"none", "left", "top", "right"}
					i := slices.Index(edges, o.dock)
					button([]string{language.text("author_full"), language.text("author_left"), language.text("author_top"), language.text("author_right")}[i], i > 0, func() { o.dock = edges[(i+1)%len(edges)] })
				}
			})
		})
		panel := ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Background(s.RGB(214, 224, 225)), s.Radius(12), s.Overflow(s.Clip))
		size := panel.Size()
		panel.OnPointer(func(p ui.PointerEvent) {
			if p.Kind == ui.PointerPress && p.Button == 0 {
				v.selection.Set(v.frame.Peek().inspect(p.X, p.Y, size.Peek()))
			}
		})
		panel.Children(func() {
			ui.Image(func() ui.ImageSource { return v.frame.Get().bitmap }).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill)).PassThrough(true)
		})
		ui.Text(func() string {
			now := v.frame.Get()
			info := language.text("author_synthetic")
			if now.Background {
				info += " · " + language.text("author_bg")
			}
			if v.o.watch {
				info += " · " + language.text("author_watch")
			}
			material := now.Material
			info += fmt.Sprintf("    %s → %s", material.Requested, material.Effective)
			if material.Reason != "" {
				info += " · " + material.Reason
			}
			return info
		}).Style(s.TextColor(ink), s.FontSize(13), s.SingleLine(true))
		ui.Text(func() string {
			if note := v.note.Get(); note != "" {
				return note
			}
			if selection := v.selection.Get(); selection != "" {
				return selection
			}
			return language.text("author_click")
		}).Style(s.TextColor(selected), s.FontSize(13), s.Wrap(true))
	})
}

func openSampleViewer(o sampleOptions) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	info, _ := os.Lstat(o.source)
	first, err := o.snapshot(ctx)
	if err != nil {
		return err
	}
	mygo.App.WhenReady(func() {
		v := &sampleViewer{ctx: ctx, o: o, frame: ui.NewSignal(first), note: ui.NewSignal(""), selection: ui.NewSignal("")}
		win := mygo.NewWindow(mygo.WindowOptions{Title: "DezirClip · " + mainLanguage(o.language).text("author_title"), Width: 970, Height: 790, MinWidth: 780, MinHeight: 470, Content: ui.View(v.view)})
		win.OnClosed(cancel)
		if o.watch {
			go v.watch(win, info)
		}
	})
	return mygo.App.Run()
}
