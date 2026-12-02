package native

import (
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/entryedit"
)

func TestEntryEditorClearsNativeInputOnClose(t *testing.T) {
	controller := entryedit.NewEdit(t.Context(), protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 4},
		protocol.DesktopEntry{Id: -5, Timestamp: 42, ContentType: "text"}, true, entryedit.Ports{})
	form := NewEntryEditor(controller)
	form.draftReady = true
	form.draft = entryedit.Draft{Kind: "text", Text: "revealed draft", Confirmed: true}
	form.Close()
	if form.open || form.draftReady || form.draft != (entryedit.Draft{}) || controller.State().Phase != entryedit.Closed {
		t.Fatal("closed editor retained the native input or controller draft")
	}
}
