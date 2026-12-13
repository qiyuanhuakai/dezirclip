// Package ocr coordinates recognition and on-demand OCR previews for history.
package ocr

import (
	"context"
	"errors"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

var ErrUnsupported = errors.New("OCR engine unavailable")

type Source struct {
	ID, Timestamp int64
	Host          string
	Epoch         uint64
	Protected     bool
}

func ForRow(state protocol.RuntimeState, row protocol.DesktopEntry, reveal bool) Source {
	return Source{ID: row.Id, Timestamp: row.Timestamp, Host: state.ServiceInstanceId, Epoch: state.PrivacyEpoch, Protected: reveal}
}

func (s Source) params() protocol.ManualOcrParams {
	return protocol.ManualOcrParams{Id: s.ID, ServiceInstanceId: s.Host, ExpectedEpoch: s.Epoch, Reveal: s.Protected}
}

type Preview struct {
	Expanded, Loading, Failed bool
	Text                      string
}

type Reader func(context.Context, protocol.ManualOcrParams) (protocol.ManualOcrText, error)
type Writer func(context.Context, protocol.ManualOcrParams) error

type operation struct {
	source Source
	parent context.Context
	cancel context.CancelFunc
}

// Controller belongs to a serial executor. Ports run off that executor and
// post a completion for the caller to apply on it.
type Controller struct {
	reading, recognizing, copying *operation
	preview                       Preview
	failedSource                  Source
	failedStatus                  string
}

func (c *Controller) Status(source Source, stored string) string {
	if c.recognizing != nil && c.recognizing.source == source && c.recognizing.parent.Err() == nil {
		return "processing"
	}
	if c.failedSource == source && c.failedStatus != "" {
		return c.failedStatus
	}
	return stored
}

func (c *Controller) Recognizing() bool { return c.recognizing != nil }

func (c *Controller) Preview(source Source) Preview {
	if c.reading == nil || c.reading.source != source || c.reading.parent.Err() != nil {
		return Preview{}
	}
	return c.preview
}

func (c *Controller) PreviewSource() (Source, bool) {
	if c.reading == nil {
		return Source{}, false
	}
	return c.reading.source, true
}

func (c *Controller) Open(parent context.Context, source Source, read Reader, post func(func() bool)) bool {
	if !eligible(parent, source) || c.Preview(source).Expanded {
		return false
	}
	c.ClosePreview()
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	request := &operation{source: source, parent: parent, cancel: cancel}
	c.reading, c.preview = request, Preview{Expanded: true, Loading: true}
	go func() {
		defer cancel()
		result, err := read(ctx, source.params())
		if err == nil {
			err = ctx.Err()
		}
		post(func() bool {
			if c.reading != request || parent.Err() != nil {
				return false
			}
			failed := err != nil || result.Status != "done"
			c.preview = Preview{Expanded: true, Failed: failed}
			if !failed && result.Text != nil {
				c.preview.Text = *result.Text
			}
			return true
		})
	}()
	return true
}

func (c *Controller) ClosePreview() {
	if c.reading != nil {
		c.reading.cancel()
		c.reading, c.preview = nil, Preview{}
	}
}

func (c *Controller) Recognize(parent context.Context, source Source, recognize Writer, post func(func() bool)) bool {
	if !eligible(parent, source) || c.Recognizing() {
		return false
	}
	c.ClosePreview()
	c.failedSource, c.failedStatus = Source{}, ""
	ctx, cancel := context.WithTimeout(parent, 70*time.Second)
	request := &operation{source: source, parent: parent, cancel: cancel}
	c.recognizing = request
	go func() {
		defer cancel()
		err := recognize(ctx, source.params())
		post(func() bool {
			if c.recognizing != request {
				return false
			}
			c.recognizing = nil
			if err != nil && parent.Err() == nil {
				c.failedSource, c.failedStatus = source, "failed"
				if errors.Is(err, ErrUnsupported) {
					c.failedStatus = "unsupported"
				}
			}
			return true
		})
	}()
	return true
}

func (c *Controller) Copy(parent context.Context, source Source, copyText Writer, post func(func() bool, error)) bool {
	if !eligible(parent, source) || c.copying != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	request := &operation{source: source, parent: parent, cancel: cancel}
	c.copying = request
	go func() {
		defer cancel()
		err := copyText(ctx, source.params())
		post(func() bool {
			if c.copying != request {
				return false
			}
			c.copying = nil
			return true
		}, err)
	}()
	return true
}

func eligible(parent context.Context, source Source) bool {
	return parent != nil && parent.Err() == nil && source.ID != 0 && source.Host != ""
}

func (c *Controller) EntryChanged(id int64, removed bool) bool {
	changed := false
	if c.reading != nil && c.reading.source.ID == id {
		c.ClosePreview()
		changed = true
	}
	if c.failedSource.ID == id && c.failedStatus != "" {
		c.failedSource, c.failedStatus = Source{}, ""
		changed = true
	}
	if removed && c.recognizing != nil && c.recognizing.source.ID == id {
		c.recognizing.cancel()
		c.recognizing = nil
		return true
	}
	return changed
}

func (c *Controller) Reset() {
	c.ClosePreview()
	if c.recognizing != nil {
		c.recognizing.cancel()
	}
	if c.copying != nil {
		c.copying.cancel()
	}
	*c = Controller{}
}
