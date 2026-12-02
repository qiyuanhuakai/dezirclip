package privacytexts

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type settingsPort struct {
	instance string
	value    string
	epoch    uint64
	private  bool
	writes   int
}

func (p *settingsPort) Status(context.Context) (status protocol.ServiceStatus, err error) {
	status.State.ServiceInstanceId = p.instance
	status.State.PrivacyEpoch = p.epoch
	status.Privacy.Active = p.private
	return status, nil
}

func (p *settingsPort) SavePrivacyText(_ context.Context, params protocol.CaptureSettingParams) error {
	p.writes++
	if params.ServiceInstanceId != p.instance || params.ExpectedEpoch != p.epoch ||
		params.ExpectedValue == nil || *params.ExpectedValue != p.value {
		return errors.New("stale settings write")
	}
	p.epoch++
	p.value = params.Value
	return nil
}

func TestCloseQueuesLatestPrivacyTextAgainstPriorReceipt(t *testing.T) {
	const key = "app.excluded_source_apps"
	now := time.Now()
	port := &settingsPort{instance: "profile", value: "Editor A"}
	var draft Draft
	draft.Sync(port.instance, port.value)
	draft.Value = "Editor B"
	draft.Observe(false, false, false, now, 0)
	first := draft.Begin(key, port.instance, now, false)
	if first == nil {
		t.Fatal("first edit was not queued on blur")
	}
	draft.Value = "Editor A"
	draft.Observe(true, false, false, now, 0)
	last := draft.Begin(key, "", now, true)
	if last == nil {
		t.Fatal("close lost the last edit")
	}
	first.Run(context.Background(), nil, port)
	last.Run(context.Background(), first, port)
	if current, saved := draft.Complete(first); current || saved {
		t.Fatal("the earlier receipt is no longer current")
	}
	if current, saved := draft.Complete(last); !current || !saved || draft.Dirty || port.value != "Editor A" || port.epoch != 2 {
		t.Fatalf("close did not save the last edit: port=%+v draft=%+v", port, draft)
	}
}

func TestPrivacyDraftRetainsOriginalValueAndScope(t *testing.T) {
	const key = "app.privacy_protection_custom_rules"
	now := time.Now()
	port := &settingsPort{instance: "profile", value: "original"}
	var draft Draft
	draft.Sync(port.instance, port.value)
	draft.Value = "规则"
	draft.Observe(true, false, false, now, time.Second)
	draft.FinishFrame()
	draft.Value = "规则wei"
	draft.Observe(true, true, false, now, time.Second)
	draft.FinishFrame()
	if write := draft.Begin(key, port.instance, now.Add(time.Second), false); write != nil {
		t.Fatal("IME preedit must hold the timer save")
	}
	port.value = "changed by another window"
	draft.Sync(port.instance, port.value)
	write := draft.Begin(key, port.instance, now, true)
	if write == nil || write.Value != "规则" || draft.Value != "规则" || draft.Composing {
		t.Fatal("close must flush only the committed text")
	}
	write.Run(context.Background(), nil, port)
	if current, saved := draft.Complete(write); !current || saved || !draft.Failed {
		t.Fatal("the external preference change must survive")
	}
	draft.Retry(false)
	port.private = true
	retry := draft.Begin(key, port.instance, now, true)
	if retry == nil {
		t.Fatal("retry must queue the draft")
	}
	retry.Run(context.Background(), write, port)
	if retry.err == nil || port.writes != 1 {
		t.Fatal("privacy-mode change must block the write before sending it")
	}
	draft.Sync("replacement", "other rule")
	if current, _ := draft.Complete(retry); current || draft.Value != "other rule" {
		t.Fatal("replacement profile must not inherit any previous draft")
	}
}
