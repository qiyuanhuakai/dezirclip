package native

import (
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestBackupDialogDropsLatePreviewAndResetsReplacementConsent(t *testing.T) {
	text := func(key string, _ ...string) string { return key }
	form := NewBackupDialog(true)
	form.mode = "replace"
	if !form.SelectFile("first.json", nil, text) || form.BeginInspection() != "first.json" {
		t.Fatal("the selected import did not start inspection")
	}
	form.ClearPreview()
	form.ApplyInspection(protocol.BackupInspection{Entries: []protocol.BackupPreviewRow{{Content: "private preview"}}}, nil, text)
	if len(form.preview) != 0 || form.CanSubmit() {
		t.Fatal("a late inspection restored the preview or bypassed replacement confirmation")
	}
	form.replaceConfirmed = true
	if request, ready := form.Submission(text); !ready || request.Path != "first.json" || request.Mode != "replace" {
		t.Fatal("confirmed replacement did not apply to the selected file")
	}
	form.SelectFile("second.json", nil, text)
	form.BeginInspection()
	form.ApplyInspection(protocol.BackupInspection{Encrypted: true}, nil, text)
	if form.CanSubmit() || !form.Encrypted() {
		t.Fatal("a new file inherited the previous file's confirmation or format")
	}
	form.passphrase = "fixture secret"
	form.Close()
	if form.passphrase != "" || form.CanSubmit() {
		t.Fatal("closed backup dialog retained a passphrase or could still submit")
	}
}

// A file chooser can return before its parent regains focus.
func TestBackupInspectionConsumesTheSelectedPathOnce(t *testing.T) {
	text := func(key string, _ ...string) string { return key }
	form := NewBackupDialog(true)
	if !form.SelectFile("selected.json", nil, text) {
		t.Fatal("selection did not stage an inspection")
	}
	form.ClearPreview()
	if path := form.BeginInspection(); path != "selected.json" {
		t.Fatalf("a chooser blur discarded the pending selection: %q", path)
	}
	if path := form.BeginInspection(); path != "" {
		t.Fatalf("repeated focus started a second inspection: %q", path)
	}
	form.ClearPreview()
	form.ApplyInspection(protocol.BackupInspection{Entries: []protocol.BackupPreviewRow{{Content: "backup fixture"}}}, nil, text)
	if len(form.preview) != 0 {
		t.Fatal("inspection restored a preview after the window lost focus")
	}
}
