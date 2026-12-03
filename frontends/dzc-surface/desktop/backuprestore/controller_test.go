package backuprestore

import (
	"errors"
	"strings"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func selectTestFile(t *testing.T, restore *Controller, target Target) {
	t.Helper()
	picker := restore.BeginSelection(target.Authority)
	if !restore.FinishSelection(picker, target.Authority, target.Path, nil) {
		t.Fatal("failed to choose the backup")
	}
}

func TestRestoreKeepsOriginalFileAndAuthority(t *testing.T) {
	authority := Authority{HostInstanceID: "original", Epoch: 3}
	target := Target{Path: "/backup.json", Authority: authority}
	var restore Controller
	selectTestFile(t, &restore, target)
	first, ok := restore.BeginInspection(authority)
	if !ok || first.Target() != target {
		t.Fatal("failed to start the first inspection")
	}
	restore.Retire()
	restore.SetMode("replace")
	selectTestFile(t, &restore, target)
	second, ok := restore.BeginInspection(authority)
	restore.FinishInspection(first, authority, protocol.BackupInspection{}, nil)
	if !ok || restore.Ready() {
		t.Fatal("reselecting the same path accepted a retired result")
	}
	otherHost := Authority{HostInstanceID: "replacement", Epoch: authority.Epoch}
	restore.FinishInspection(second, otherHost, protocol.BackupInspection{}, nil)
	if restore.Ready() || restore.Busy() {
		t.Fatal("inspection accepted a different Host at the same epoch")
	}
	selectTestFile(t, &restore, target)
	second, ok = restore.BeginInspection(authority)
	if !ok {
		t.Fatal("could not start a fresh inspection")
	}
	digest := strings.Repeat("a", 64)
	restore.FinishInspection(second, authority, protocol.BackupInspection{Encrypted: true, SourceSha256: &digest}, nil)
	if restore.BeginImport(authority) != nil {
		t.Fatal("replacement was accepted before confirmation")
	}
	restore.SetConfirmed(true)
	if restore.BeginImport(authority) != nil || !restore.PassphraseMissing() {
		t.Fatal("encrypted import did not require a passphrase")
	}
	restore.SetPassphrase("fixture phrase")
	request := restore.BeginImport(authority)
	if request == nil {
		t.Fatal("confirmed replacement did not start")
	}
	params := request.Params()
	if params.Path != target.Path || params.ServiceInstanceId != authority.HostInstanceID || params.ExpectedEpoch != authority.Epoch ||
		params.Mode != "replace" || params.Passphrase == nil || *params.Passphrase != "fixture phrase" ||
		params.ExpectedSourceSha256 == nil || *params.ExpectedSourceSha256 != digest {
		t.Fatal("confirmed request did not retain the selected source and authorization")
	}
	if restore.BeginImport(authority) != nil {
		t.Fatal("repeated import duplicated the request")
	}
	if restore.FinishImport(request, authority, errors.New("fixture failure")) || restore.Failure() != ImportFailed {
		t.Fatal("failed import did not retain its error")
	}
	restore.SetMode("merge")
	restore.SetMode("replace")
	if restore.CanSubmit() {
		t.Fatal("changing mode preserved replacement consent")
	}
	restore.SetConfirmed(true)
	request = restore.BeginImport(authority)
	if request == nil || restore.FinishImport(request, otherHost, nil) || restore.Passphrase() != "" || restore.Ready() {
		t.Fatal("a reply from a retired Host updated the form or retained its draft")
	}
}

func TestLegacyInspectionPermitsMergeOnly(t *testing.T) {
	var restore Controller
	authority := Authority{HostInstanceID: "original", Epoch: 3}
	selectTestFile(t, &restore, Target{Path: "/legacy.json", Authority: authority})
	request, ok := restore.BeginInspection(authority)
	if !ok {
		t.Fatal("legacy file could not be inspected")
	}
	restore.FinishInspection(request, authority, protocol.BackupInspection{
		Entries: []protocol.BackupPreviewRow{{Content: "fixture"}},
	}, nil)
	if !restore.CanSubmit() {
		t.Fatal("legacy merge was rejected")
	}
	restore.HidePreview()
	if _, ok := restore.BeginInspection(authority); ok {
		t.Fatal("legacy preview reopened without a verified source")
	}
	restore.SetMode("replace")
	restore.SetConfirmed(true)
	if restore.BeginImport(authority) != nil {
		t.Fatal("replacement lacks a verified source")
	}
}
