package screenshot

import (
	"context"
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestRetainedSelectionUsesLiveBoundsAndCancelsOnEscape(t *testing.T) {
	var selector Selector
	request := selector.selections.Begin(false, false)
	if !selector.selections.Present(request) {
		t.Fatal("region selection could not be presented")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var callbacks []error
	shot := &selection{
		request: request,
		ctx:     ctx,
		cancel:  cancel,
		bitmap:  ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 2, 2))),
		started: time.Now(),
		ready:   func(err error) { callbacks = append(callbacks, err) },
	}
	selector.session = shot

	view := ui.NewTester(func() { selector.draw(shot) }, 160, 100)
	view.Resize(240, 160)
	beforeDrag := view.Image().RGBAAt(5, 5)
	start := ui.Point{X: 20, Y: 20}
	end := ui.Point{X: 200, Y: 110}
	view.Press(start, 0)
	view.MoveTo(end)
	if !shot.dragging || shot.start != start || shot.end != end {
		t.Fatalf("drag = %v, %v to %v", shot.dragging, shot.start, shot.end)
	}
	if afterDrag := view.Image().RGBAAt(5, 5); afterDrag == beforeDrag {
		t.Fatal("drag did not repaint the shaded selection overlay")
	}

	view.Key(0, ui.KeyEscape)
	view.Key(0, ui.KeyEscape)
	if selector.session != nil || selector.selections.Current(request) || ctx.Err() != context.Canceled {
		t.Fatal("Escape did not retire the region selection")
	}
	if len(callbacks) != 1 || callbacks[0] != context.Canceled {
		t.Fatalf("cancellation callbacks = %v", callbacks)
	}
}
