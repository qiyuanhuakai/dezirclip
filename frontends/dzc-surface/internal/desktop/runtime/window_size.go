package runtime

import (
	"context"
	"log"
	"time"
)

type WindowSize struct{ Width, Height int }

// SaveWindowSizes coalesces resize events off the UI thread and flushes the
// final size on close, before the next renderer can read its preferences.
func SaveWindowSizes(updates <-chan WindowSize, write func(context.Context, WindowSize) error) {
	var pending WindowSize
	var timer *time.Timer
	var tick <-chan time.Time
	save := func() {
		if pending.Width == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := write(ctx, pending); err != nil {
			log.Printf("Saving main window size: %v", err)
			return
		}
		pending = WindowSize{}
	}
	for {
		select {
		case size, open := <-updates:
			if !open {
				if timer != nil {
					timer.Stop()
				}
				save()
				return
			}
			pending = size
			if timer == nil {
				timer = time.NewTimer(250 * time.Millisecond)
			} else {
				timer.Reset(250 * time.Millisecond)
			}
			tick = timer.C
		case <-tick:
			tick = nil
			save()
		}
	}
}
