package native

import (
	"errors"
	"strings"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/backuprestore"
)

func chooseRestoreFile(t *testing.T, form *BackupDialog, authority backuprestore.Authority, path string) bool {
	t.Helper()
	selection, ok := form.BeginSelection(authority)
	return ok && form.FinishSelection(selection, path, authority, nil)
}

func TestBackupDialogDropsLatePreviewAndResetsReplacementConsent(t *testing.T) {
	sourceSHA256 := strings.Repeat("a", 64)
	form := NewBackupRestoreDialog()
	authority := backuprestore.Authority{HostInstanceID: "fixture", Epoch: 4}
	form.restore.SetMode("replace")
	if !chooseRestoreFile(t, form, authority, "first.json") {
		t.Fatal("could not choose the first backup")
	}
	request, ok := form.BeginInspection(authority)
	if !ok || request.Target().Path != "first.json" {
		t.Fatal("the selected import did not start inspection")
	}
	form.ClearPreview()
	form.FinishInspection(request, authority, protocol.BackupInspection{SourceSha256: &sourceSHA256, Entries: []protocol.BackupPreviewRow{{Content: "private preview"}}}, nil)
	if len(form.restore.Preview()) != 0 || len(form.preview.Get()) != 0 || form.CanSubmit() || form.canSubmit.Get() {
		t.Fatal("a late inspection restored the preview or bypassed replacement confirmation")
	}
	form.restore.SetConfirmed(true)
	submission, ready := form.Submission(authority)
	if !ready || submission.Import.Params().Path != "first.json" || submission.Import.Params().Mode != "replace" {
		t.Fatal("confirmed replacement did not apply to the selected file")
	}
	form.FinishImport(submission.Import, authority, errors.New("fixture write failure"))
	if !chooseRestoreFile(t, form, authority, "second.json") {
		t.Fatal("could not choose a second backup after the failed write")
	}
	request, ok = form.BeginInspection(authority)
	if !ok {
		t.Fatal("the replacement file did not start inspection")
	}
	form.FinishInspection(request, authority, protocol.BackupInspection{SourceSha256: &sourceSHA256, Encrypted: true}, nil)
	if form.CanSubmit() || form.canSubmit.Get() || form.confirmed.Get() || !form.Encrypted() || !form.presentation.Get().encrypted {
		t.Fatal("a new file inherited the previous file's confirmation or format")
	}
	form.restore.SetPassphrase("fixture secret")
	form.syncBindings()
	if form.passphrase.Get() != "fixture secret" {
		t.Fatal("encrypted input did not reflect the authorized controller value")
	}
	form.Close()
	if form.restore.Passphrase() != "" || form.passphrase.Get() != "" || form.CanSubmit() || form.canSubmit.Get() {
		t.Fatal("closed backup dialog retained a passphrase or could still submit")
	}
}

// A file chooser can return before its parent regains focus.
func TestBackupInspectionConsumesTheSelectedPathOnce(t *testing.T) {
	sourceSHA256 := strings.Repeat("a", 64)
	text := func(key string, _ ...string) string { return key }
	form := NewBackupRestoreDialog()
	authority := backuprestore.Authority{HostInstanceID: "fixture", Epoch: 4}
	if !chooseRestoreFile(t, form, authority, "selected.json") {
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
	form.FinishInspection(request, authority, protocol.BackupInspection{SourceSha256: &sourceSHA256, Entries: []protocol.BackupPreviewRow{{Content: "backup fixture"}}}, nil)
	if len(form.restore.Preview()) != 0 {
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
	form.FinishInspection(request, authority, protocol.BackupInspection{
		SourceSha256: &sourceSHA256, Entries: []protocol.BackupPreviewRow{{Content: "late result"}},
	}, nil)
	if len(form.restore.Preview()) != 0 {
		t.Fatal("a retired receipt altered the resumed preview")
	}
	form.FinishInspection(resumed, authority, protocol.BackupInspection{
		SourceSha256: &sourceSHA256, Entries: []protocol.BackupPreviewRow{{Content: "backup fixture"}},
	}, nil)
	if len(form.restore.Preview()) != 1 || form.restore.Preview()[0] != "backup fixture" ||
		len(form.preview.Get()) != 1 || form.preview.Get()[0] != "backup fixture" {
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
	form.FinishInspection(resumed, authority, protocol.BackupInspection{
		SourceSha256: &changedSHA256, Entries: []protocol.BackupPreviewRow{{Content: "changed backup"}},
	}, nil)
	if form.CanSubmit() || form.canSubmit.Get() || len(form.restore.Preview()) != 0 ||
		len(form.preview.Get()) != 0 || form.importMessage(text) != "native_backup_source_changed" {
		t.Fatal("refocusing accepted a backup that changed after inspection")
	}
}
