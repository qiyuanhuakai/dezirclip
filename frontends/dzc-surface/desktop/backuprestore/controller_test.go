package backuprestore

import (
	"strings"
	"testing"
)

func TestRestoreKeepsOriginalFileAndAuthority(t *testing.T) {
	authority := Authority{HostInstanceID: "original", Epoch: 3}
	target := Target{Path: "/backup.json", Authority: authority}
	var restore Controller
	restore.SetMode("replace")
	restore.Select(target)
	first, ok := restore.BeginInspection(authority)
	if !ok || first.Target() != target {
		t.Fatal("failed to start the first inspection")
	}
	restore.Select(target)
	second, ok := restore.BeginInspection(authority)
	if !ok || restore.ResolveInspection(first, authority, false, true, "") != InspectionRetired {
		t.Fatal("reselecting the same path accepted a retired result")
	}
	otherHost := Authority{HostInstanceID: "replacement", Epoch: authority.Epoch}
	if restore.ResolveInspection(second, otherHost, false, true, "") != InspectionRetired ||
		restore.ResolveInspection(second, authority, true, true, strings.Repeat("a", 64)) != InspectionAccepted {
		t.Fatal("inspection did not require its original Host")
	}
	if _, ok := restore.Submission(authority); ok {
		t.Fatal("replacement was accepted before confirmation")
	}
	restore.SetConfirmed(true)
	for _, changed := range []Authority{otherHost, {HostInstanceID: authority.HostInstanceID, Epoch: 4}} {
		if _, ok := restore.Submission(changed); ok {
			t.Fatal("replacement was accepted with a different authority")
		}
	}
	if request, ok := restore.Submission(authority); !ok || request.Target != target || !request.Encrypted || request.Mode != "replace" || request.SourceSHA256 != strings.Repeat("a", 64) {
		t.Fatalf("wrong confirmed request: %+v, accepted=%v", request, ok)
	}
	restore.SetMode("merge")
	restore.SetMode("replace")
	if restore.CanSubmit() {
		t.Fatal("changing mode preserved replacement consent")
	}
}

func TestLegacyInspectionPermitsMergeOnly(t *testing.T) {
	var restore Controller
	authority := Authority{HostInstanceID: "original", Epoch: 3}
	restore.Select(Target{Path: "/legacy.json", Authority: authority})
	request, ok := restore.BeginInspection(authority)
	if !ok || restore.ResolveInspection(request, authority, false, true, "") != InspectionAccepted {
		t.Fatal("legacy file could not be inspected")
	}
	if !restore.CanSubmit() {
		t.Fatal("legacy merge was rejected")
	}
	if _, ok := restore.BeginPreview(authority); ok {
		t.Fatal("legacy preview reopened without a verified source")
	}
	restore.SetMode("replace")
	restore.SetConfirmed(true)
	if _, ok := restore.Submission(authority); ok {
		t.Fatal("replacement lacks a verified source")
	}
}
