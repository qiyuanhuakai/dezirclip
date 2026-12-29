package acceptance

import (
	"bytes"
	"errors"
	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/png"
	"github.com/godbus/dbus/v5"
	"image"
	"image/color"
	"os"
	"sync/atomic"
	"time"
)

// Only the trusted portal is replaced. The desktop, selector, clipboard
// offer and subsequent reads go through the real resident and Host.
type screenshotPortal struct {
	server *testPortal
	count  atomic.Int32
}

func (s *screenshotPortal) Screenshot(sender dbus.Sender, _ string, opts options) (dbus.ObjectPath, *dbus.Error) {
	s.count.Add(1)
	if opts["interactive"].Value() != false {
		return "", &dbus.ErrMsgInvalidArg
	}
	return s.server.respond(sender, opts, options{"uri": dbus.MakeVariant("file:///fixture/capture.png")})
}

func screenshotPixel(x, y int) color.RGBA {
	return color.RGBA{uint8(x), uint8(y), uint8((x >> 8) + 8*(y>>8)), 255}
}
func writePortalFrame() error {
	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := range 720 {
		for x := range 1280 {
			img.SetRGBA(x, y, screenshotPixel(x, y))
		}
	}
	f, e := os.Create("/fixture/capture.png")
	if e != nil {
		return e
	}
	return errors.Join(png.Encode(f, img), f.Close())
}

type shotTrace struct{ ready, denied int }

func (t *layerTrace) captures() shotTrace {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.shots
}

func (v *waylandView) shotResult(rect image.Rectangle) bool {
	b, e := v.readOffer("image/png")
	if e != nil {
		return false
	}
	pic, e := png.Decode(bytes.NewReader(b))
	if e != nil || pic.Bounds().Size() != rect.Size() {
		return false
	}
	for _, pt := range []image.Point{{}, rect.Size().Div(2), rect.Size().Sub(image.Pt(1, 1))} {
		src := pt.Add(rect.Min)
		if color.RGBAModel.Convert(pic.At(pt.X, pt.Y)) != screenshotPixel(src.X, src.Y) {
			return false
		}
	}
	return true
}
func (v *waylandView) released(count int) bool {
	b, e := os.ReadFile("/fixture/profile/desktop-lifecycle-resident.log")
	if e != nil {
		return false
	}
	total := 0
	for line := range bytes.SplitSeq(b, []byte{'\n'}) {
		var item struct {
			Pid   int
			Event string
		}
		if json.Unmarshal(line, &item) == nil && item.Pid == v.resident.cmd.Process.Pid && item.Event == "screenshot-cleared" {
			total++
		}
	}
	return total == count
}
func (v *waylandView) captureLaunch(coldRegion bool) error {
	requests := &v.portal.shots.count
	checked := func(count int32, area image.Rectangle) error {
		if e := v.wait("portal capture and exact clipboard pixels", func() bool { return requests.Load() == count && v.shotResult(area) }); e != nil {
			return e
		}
		if v.has(decoy) {
			return errors.New("history shown by screenshot launcher")
		}
		return v.wait("capture release", func() bool { return v.released(int(count)) })
	}
	rect := image.Rect(180, 210, 420, 360)
	expected := int32(1)
	if !coldRegion {
		if e := checked(1, image.Rect(0, 0, 1280, 720)); e != nil {
			return e
		}
		if e := v.wait("feedback dismissed", func() bool { return len(v.mapped()) == 0 }); e != nil {
			return e
		}
		expected = 2
		rect = image.Rect(200, 220, 480, 385)
		if e := v.point(rect.Min); e != nil {
			return e
		}
		if e := v.launch("--screenshot-region"); e != nil {
			return e
		}
	}
	if e := v.wait("mapped region selector", func() bool {
		if requests.Load() != expected || v.captures().ready == 0 {
			return false
		}
		for _, l := range v.mapped() {
			if l.rect.Size() == image.Pt(1280, 720) {
				return true
			}
		}
		return false
	}); e != nil {
		return e
	}
	if e := v.drag(rect.Min, rect.Max); e != nil {
		return e
	}
	if e := checked(expected, rect); e != nil {
		return e
	}
	if coldRegion {
		return nil
	}
	v.c.db("set", "app.screenshot_enabled", "false")
	before := v.captures().denied
	if e := v.launch("--screenshot"); e != nil {
		return e
	}
	if e := v.wait("disabled action rejected", func() bool { return v.captures().denied > before }); e != nil {
		return e
	}
	time.Sleep(160 * time.Millisecond)
	if requests.Load() != expected || !v.shotResult(rect) || v.has(decoy) {
		return errors.New("disabled action invoked portal, changed clipboard or displayed history")
	}
	return nil
}
