package native

import (
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestEntryEditorClearsProtectedDraftOnClose(t *testing.T) {
	editor := NewHistoryEditor(t.Context(), protocol.RuntimeState{ServiceInstanceId: "host", PrivacyEpoch: 4},
		protocol.DesktopEntry{Id: -5, Timestamp: 42, ContentType: "text"}, true)
	editor.loading = false
	editor.content = "revealed draft"
	if !editor.Protected() || editor.canSave(true) || !editor.canSave(false) {
		t.Fatal("the draft must require persistence confirmation during a private session")
	}
	editor.confirmed = true
	if !editor.canSave(true) {
		t.Fatal("confirmed private draft was not editable")
	}
	editor.Close()
	if editor.content != "" || editor.confirmed || editor.canSave(true) || editor.ctx.Err() == nil {
		t.Fatal("closed editor retained protected text, confirmation or authorization")
	}
}
