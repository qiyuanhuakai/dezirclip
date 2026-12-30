package release

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Run the dispatch boundary without GitHub, a signer, a tag or a network.
func TestReadOnlyReplayRequest(t *testing.T) {
	for _, tc := range []struct {
		mode, tag, id, attempt string
		accept                 bool
	}{
		{"replay-windows-arm64", "", "", "1", true},
		{"replay-windows-candidate", "v0.4.4", "52519931503", "1", true},
		{"replay-windows-arm64", "", "52519931503", "1", false},
		{"replay-windows-arm64", "v0.4.4", "", "1", false},
		{"replay-windows-arm64", "v0.4.4", "52519931503", "2", false},
		{"replay-windows-arm64", "v0.4.4", "51934303561", "1", false},
		{"verify-rehearsed-runtime", "", "42", "1", true},
		{"verify-rehearsed-runtime", "v0.4.4", "42", "1", false},
		{"resume-dual-draft", "v0.4.4", "52519931503", "1", false},
		{"sync-dual-channel", "", "", "1", false},
	} {
		out := filepath.Join(t.TempDir(), "out")
		cmd := exec.Command("bash", "scripts/ci/release-inputs.sh")
		cmd.Dir = "../../.."
		cmd.Env = []string{
			"PATH=" + os.Getenv("PATH"), "GITHUB_EVENT_NAME=workflow_dispatch", "GITHUB_OUTPUT=" + out,
			"GITHUB_REF_TYPE=branch", "GITHUB_REF_NAME=master", "DZC_RELEASE_MODE=" + tc.mode,
			"ORIGINAL_TAG=" + tc.tag, "ORIGINAL_RUN=" + tc.id, "ORIGINAL_ATTEMPT=" + tc.attempt,
		}
		msg, err := cmd.CombinedOutput()
		if (err == nil) != tc.accept {
			t.Fatalf("request %+v: %q %v", tc, msg, err)
		}
		if tc.accept {
			got, err := os.ReadFile(out)
			if err != nil || strings.TrimSpace(string(got)) != "source=false\nproducts=false\nreview=false" {
				t.Fatalf("unexpected producer request %+v: %s %v", tc, got, err)
			}
		}
	}
}
