package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/png"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/nativetools"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/paint"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/themefile"
)

var sampleScenes = []string{"history", "search", "tags", "settings", "menu", "dialog", "quick", "ring", "single-ring", "preview"}

type sampleOptions struct {
	source, output, scene, mode, dock, language string
	width, height, timeMS                       int
	scale                                       float64
	compact, noBlur, reduceMotion, watch        bool
}

func parseSampleOptions(args []string) (o sampleOptions, err error) {
	f := flag.NewFlagSet("theme-preview", flag.ContinueOnError)
	f.StringVar(&o.source, "source", "", "absolute path")
	f.StringVar(&o.output, "output", "", "new output directory")
	f.StringVar(&o.scene, "scene", "history", "sample scene")
	f.StringVar(&o.mode, "mode", "light", "appearance")
	f.StringVar(&o.language, "language", "en", "sample language")
	f.StringVar(&o.dock, "dock", "none", "ring edge")
	f.IntVar(&o.width, "width", 640, "DIP")
	f.IntVar(&o.height, "height", 680, "DIP")
	f.IntVar(&o.timeMS, "time-ms", -1, "animation clock")
	f.Float64Var(&o.scale, "scale", 1, "renderer scale")
	f.BoolVar(&o.compact, "compact", false, "compact cards")
	f.BoolVar(&o.noBlur, "no-blur", false, "opaque backdrop")
	f.BoolVar(&o.reduceMotion, "reduce-motion", false, "stop animation")
	f.BoolVar(&o.watch, "watch", false, "watch source")
	if err = f.Parse(args); err != nil {
		return
	}
	if !slices.Contains([]string{"en", "zh", "tw"}, o.language) || f.NArg() != 0 || !filepath.IsAbs(o.source) || o.output != "" && (!filepath.IsAbs(o.output) || o.watch) ||
		o.output == "" && (o.scene == "all" || o.mode == "both") || o.scene != "all" && !slices.Contains(sampleScenes, o.scene) ||
		!slices.Contains([]string{"light", "dark", "both"}, o.mode) || !slices.Contains([]string{"none", "left", "right", "top"}, o.dock) ||
		o.width < 320 || o.width > 1600 || o.height < 320 || o.height > 1200 || !(o.scale >= .75 && o.scale <= 2) || o.timeMS < -1 || o.timeMS > 60000 {
		err = errors.New("invalid theme preview request")
	}
	return
}

type sampleTheme struct {
	entry   *protocol.DesktopThemePackage
	active  *nativeTheme
	elapsed int
}

// Inspect a single immutable snapshot so a live edit cannot mix its new
// document with artwork or a layout from the previous revision.
func (o sampleOptions) load(ctx context.Context) (*sampleTheme, error) {
	before, err := os.Lstat(o.source)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Size() <= 0 || before.Size() > themefile.MaxFile {
		return nil, errors.New("expected a non-empty regular theme file of at most 8 MiB")
	}
	f, err := os.Open(o.source)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	after, err := f.Stat()
	if err != nil || !after.Mode().IsRegular() || !os.SameFile(before, after) {
		return nil, errors.New("preview source changed")
	}
	data, err := io.ReadAll(io.LimitReader(f, themefile.MaxFile+1))
	if err != nil {
		return nil, err
	}
	entry, err := nativetools.InspectTheme(ctx, data)
	if err != nil {
		return nil, err
	}
	return o.compile(entry, data)
}

func (o sampleOptions) compile(entry *protocol.DesktopThemePackage, data []byte) (*sampleTheme, error) {
	sample := &sampleTheme{entry: entry}
	opts := paint.Options{ReduceMotion: func() bool { return o.reduceMotion }}
	if entry.Bundle != nil {
		b, err := bundleFor(entry)
		if err != nil {
			return nil, err
		}
		resources, err := b.read(data)
		if err != nil {
			return nil, err
		}
		opts.Resolve = resources.Resolve
	}
	// A shared phase freezes all synchronous layers without having to draw
	// thousands of intermediate frames. Independent clocks use MyGo's virtual
	// time so different animation lengths and repeat modes stay independent.
	if !o.reduceMotion && o.timeMS >= 0 {
		if phase, ok := samplePhase(entry, o.timeMS); ok {
			opts.Sample = func() (float32, bool) { return phase, true }
		} else {
			sample.elapsed = o.timeMS
		}
	}
	active, err := compileDesktopThemeWithOptions(entry, opts)
	if err != nil {
		return nil, err
	}
	sample.active = active
	return sample, nil
}

func samplePhase(entry *protocol.DesktopThemePackage, ms int) (float32, bool) {
	if entry.Native == nil {
		return 0, true
	}
	var native struct {
		Layers []struct {
			Paint struct {
				Animation *struct {
					DurationMS int
					Loop       bool
				}
			}
		}
	}
	if json.Unmarshal(*entry.Native, &native) != nil {
		return 0, false
	}
	var phase float32
	set := false
	for _, layer := range native.Layers {
		a := layer.Paint.Animation
		if a == nil || a.DurationMS <= 0 {
			continue
		}
		at := min(ms, a.DurationMS)
		if a.Loop && ms > a.DurationMS {
			at = ms % a.DurationMS
		}
		v := float32(at) / float32(a.DurationMS)
		if set && phase != v {
			return 0, false
		}
		phase, set = v, true
	}
	if !set {
		return min(1, float32(ms)/500), true
	}
	return phase, true
}

func runThemePreview(args []string) error {
	o, err := parseSampleOptions(args)
	if err != nil {
		return err
	}
	if o.output == "" {
		return openSampleViewer(o)
	}
	sample, err := o.load(context.Background())
	if err != nil {
		return err
	}
	return sample.export(o)
}

func (sample *sampleTheme) export(o sampleOptions) (err error) {
	if err = os.Mkdir(o.output, 0700); err != nil {
		return fmt.Errorf("choose a new preview folder: %w", err)
	}
	var created []string
	complete := false
	defer func() {
		if !complete {
			for _, file := range created {
				_ = os.Remove(file)
			}
			_ = os.Remove(o.output)
		}
	}()
	write := func(name string, encode func(io.Writer) error) error {
		file := filepath.Join(o.output, name)
		f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		created = append(created, file)
		return errors.Join(encode(f), f.Close())
	}
	scenes, modes := []string{o.scene}, []string{o.mode}
	if o.scene == "all" {
		scenes = sampleScenes
	}
	if o.mode == "both" {
		modes = []string{"light", "dark"}
	}
	var report []sampleFrame
	for _, o.mode = range modes {
		for _, o.scene = range scenes {
			frame, img, e := sample.render(o)
			if e != nil {
				return fmt.Errorf("%s %s: %w", o.mode, o.scene, e)
			}
			if err = write(frame.File, func(w io.Writer) error {
				return (&png.Encoder{CompressionLevel: png.BestSpeed, KeepColorType: true}).Encode(w, img)
			}); err != nil {
				return err
			}
			report = append(report, frame)
		}
	}
	if err = write("preview.json", func(w io.Writer) error { return json.NewEncoder(w).Encode(report) }); err != nil {
		return err
	}
	complete = true
	return nil
}
