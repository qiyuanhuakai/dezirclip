package runtime

import (
	"context"

	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/hosterrors"
)

// Event reads are cursor-based and have no clipboard side effects. An idle
// pipe can expire while Chromium throttles an occluded page during capture.
// Only that transport is replaced; protocol and privacy failures stay visible.
func readEventStream(ctx context.Context, read func(fresh bool) error) error {
	err := read(false)
	if err == nil || ctx.Err() != nil || !hosterrors.TransportFailure(err) {
		return err
	}
	return read(true)
}
