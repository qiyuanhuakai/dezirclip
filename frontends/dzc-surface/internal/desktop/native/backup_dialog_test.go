package native

import (
	"strings"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/backuprestore"
)

func TestBackupDialogDropsLatePreviewAndResetsReplacementConsent(t *testing.T) {
	sourceSHA256 := strings.Repeat("a", 64)
	text := func(key string, _ ...string) string { return key }
	form := NewBackupRestoreDialog()
	authority := backuprestore.Authority{HostInstanceID: "fixture", Epoch: 4}
	form.restore.SetMode("replace")
	form.SelectFile("first.json", authority, nil, text)
	request, ok := form.BeginInspection(authority)
	if !ok || request.Target().Path != "first.json" {
		t.Fatal("the selected import did not start inspection")
	}
	form.ClearPreview()
	form.ApplyInspection(request, authority, protocol.BackupInspection{SourceSha256: &sourceSHA256, Entries: []protocol.BackupPreviewRow{{Content: "private preview"}}}, nil, text)
	if len(form.preview) != 0 || form.CanSubmit() {
		t.Fatal("a late inspection restored the preview or bypassed replacement confirmation")
	}
	form.restore.SetConfirmed(true)
	if request, ready := form.Submission(authority, text); !ready || request.Path != "first.json" || request.Mode != "replace" {
		t.Fatal("confirmed replacement did not apply to the selected file")
	}
	form.SelectFile("second.json", authority, nil, text)
	request, ok = form.BeginInspection(authority)
	if !ok {
		t.Fatal("the replacement file did not start inspection")
	}
	form.ApplyInspection(request, authority, protocol.BackupInspection{SourceSha256: &sourceSHA256, Encrypted: true}, nil, text)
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
	sourceSHA256 := strings.Repeat("a", 64)
	text := func(key string, _ ...string) string { return key }
	form := NewBackupRestoreDialog()
	authority := backuprestore.Authority{HostInstanceID: "fixture", Epoch: 4}
	if !form.SelectFile("selected.json", authority, nil, text) {
		t.Fatal("selection did not stage an inspection")
	}
	form.ClearPreview()
	request, ok := form.BeginInspection(authority)
	if !ok || request.Target().Path != "selected.json" {
		t.Fatal("a chooser blur discarded the pending selection")
	}
	if _, ok := form.BeginInspection(authority); ok {
		t.Fatal("repeated focus started a second inspection")
	}
	form.ClearPreview()
	form.ApplyInspection(request, authority, protocol.BackupInspection{SourceSha256: &sourceSHA256, Entries: []protocol.BackupPreviewRow{{Content: "backup fixture"}}}, nil, text)
	if len(form.preview) != 0 {
		t.Fatal("inspection restored a preview after the window lost focus")
	}
	otherHost := backuprestore.Authority{HostInstanceID: "replacement", Epoch: authority.Epoch}
	if _, ok := form.BeginInspection(otherHost); ok {
		t.Fatal("a new Host inherited the concealed preview")
	}
	resumed, ok := form.BeginInspection(authority)
	if !ok || resumed.Target() != request.Target() {
		t.Fatal("refocusing did not reread the original selection")
	}
	form.ApplyInspection(request, authority, protocol.BackupInspection{
		SourceSha256: &sourceSHA256, Entries: []protocol.BackupPreviewRow{{Content: "late result"}},
	}, nil, text)
	if len(form.preview) != 0 {
		t.Fatal("a retired receipt altered the resumed preview")
	}
	form.ApplyInspection(resumed, authority, protocol.BackupInspection{
		SourceSha256: &sourceSHA256, Entries: []protocol.BackupPreviewRow{{Content: "backup fixture"}},
	}, nil, text)
	if len(form.preview) != 1 || form.preview[0].Content != "backup fixture" {
		t.Fatal("refocusing did not restore the matching preview")
	}
	if _, ok := form.BeginInspection(authority); ok {
		t.Fatal("a visible preview reread the backup")
	}
	form.ClearPreview()
	resumed, ok = form.BeginInspection(authority)
	if !ok {
		t.Fatal("second focus transition did not resume the preview")
	}
	changedSHA256 := strings.Repeat("b", 64)
	form.ApplyInspection(resumed, authority, protocol.BackupInspection{
		SourceSha256: &changedSHA256, Entries: []protocol.BackupPreviewRow{{Content: "changed backup"}},
	}, nil, text)
	if form.CanSubmit() || len(form.preview) != 0 || form.message != "native_backup_source_changed" {
		t.Fatal("refocusing accepted a backup that changed after inspection")
	}
}
