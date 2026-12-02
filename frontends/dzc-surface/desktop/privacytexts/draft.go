package privacytexts

import (
	"context"
	"errors"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type Port interface {
	Status(context.Context) (protocol.ServiceStatus, error)
	SavePrivacyText(context.Context, protocol.CaptureSettingParams) error
}

type Draft struct {
	Instance  string
	Value     string
	Editing   bool
	Composing bool
	Dirty     bool
	Failed    bool
	Ready     time.Time

	private   bool
	observed  string
	saved     string
	expected  string
	committed string
	pending   *Write
	seen      bool
}

func (d *Draft) Sync(instance, saved string) {
	if instance != "" && instance != d.Instance {
		*d = Draft{Instance: instance, Value: saved, committed: saved, saved: saved, observed: saved}
	}
	if instance == "" {
		return
	}
	if d.observed != saved {
		d.observed, d.saved = saved, saved
	}
	if !d.Dirty && !d.Composing && d.pending == nil {
		d.Value, d.committed = d.saved, d.saved
	}
}

func (d *Draft) Observe(editing, composing, private bool, now time.Time, delay time.Duration) bool {
	d.seen = true
	d.Editing, d.Composing = editing || composing, composing
	if composing || d.Value == d.committed {
		return false
	}
	if !d.Dirty && d.pending == nil {
		d.expected, d.private = d.saved, private
	}
	d.committed = d.Value
	d.Dirty = d.pending != nil || d.committed != d.expected
	d.Failed = false
	d.Ready = time.Time{}
	if delay > 0 {
		d.Ready = now.Add(delay)
	}
	return d.Dirty && delay > 0
}

func (d *Draft) FinishFrame() {
	if !d.seen {
		d.finishEditing()
	}
	d.seen = false
}

func (d *Draft) finishEditing() {
	if d.Composing {
		d.Value = d.committed
	}
	d.Editing, d.Composing = false, false
}

func (d *Draft) Pending() bool {
	return d.pending != nil
}

func (d *Draft) Retry(private bool) {
	d.expected, d.private, d.Failed, d.Ready = d.saved, private, false, time.Now()
}

type Write struct {
	Instance    string
	Value       string
	key         string
	private     bool
	expected    string
	predecessor *Write
	done        chan struct{}
	err         error
}

func (d *Draft) Begin(key, instance string, now time.Time, closing bool) *Write {
	if closing {
		d.finishEditing()
	}
	if d.Instance == "" || instance != "" && instance != d.Instance || d.Failed || !d.Dirty {
		return nil
	}
	if d.pending != nil && (!closing || d.pending.Value == d.committed) {
		return nil
	}
	if !closing && (d.Composing || d.Editing && (d.Ready.IsZero() || now.Before(d.Ready))) {
		return nil
	}
	write := &Write{
		Instance: d.Instance, Value: d.committed, key: key, private: d.private,
		expected: d.expected, predecessor: d.pending, done: make(chan struct{}),
	}
	d.pending = write
	return write
}

func (w *Write) Done() <-chan struct{} { return w.done }

func (w *Write) Run(ctx context.Context, previous *Write, port Port) {
	defer close(w.done)
	if previous != nil {
		select {
		case <-previous.done:
		case <-ctx.Done():
			w.err = ctx.Err()
			return
		}
	}
	status, err := port.Status(ctx)
	if err == nil && (status.State.ServiceInstanceId != w.Instance || status.Privacy.Active != w.private) {
		err = errors.New("PrivacyEpochChanged")
	}
	if err != nil {
		w.err = err
		return
	}
	expected := w.expected
	if predecessor := w.predecessor; predecessor != nil {
		select {
		case <-predecessor.done:
			if predecessor.err == nil {
				expected = predecessor.Value
			}
		case <-ctx.Done():
			w.err = ctx.Err()
			return
		}
		w.predecessor = nil
	}
	w.err = port.SavePrivacyText(ctx, protocol.CaptureSettingParams{
		ServiceInstanceId: w.Instance, ExpectedEpoch: status.State.PrivacyEpoch, Key: w.key,
		Value: w.Value, ExpectedValue: &expected,
	})
}

func (d *Draft) Complete(write *Write) (current, saved bool) {
	if d.pending != write {
		return false, false
	}
	d.pending = nil
	if write.err != nil {
		d.Failed = true
		return true, false
	}
	d.saved, d.expected = write.Value, write.Value
	d.Dirty = d.committed != write.Value
	return true, true
}
