package native

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/entryedit"
)

func TestEntryEditorClearsNativeInputOnClose(t *testing.T) {
	controller := entryedit.NewEdit(t.Context(), protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 4},
		protocol.DesktopEntry{Id: -5, Timestamp: 42, ContentType: "text"}, true, entryedit.Ports{})
	form := NewEntryEditor(controller)
	content := ui.NewSignal("revealed draft")
	form.kind, form.content, form.confirmed = ui.NewSignal("text"), content, ui.NewSignal(true)
	form.Close()
	if form.Open() || form.kind != nil || form.content != nil || form.confirmed != nil ||
		content.Get() != "" || controller.State().Phase != entryedit.Closed {
		t.Fatal("closed editor retained the native input or controller draft")
	}
}
