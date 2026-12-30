package release

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type mockRoute func(*http.Request) (*http.Response, error)

func (f mockRoute) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDraftReadAfterCreate(t *testing.T) {
	p := Plan{Tag: "v9.9.9-rc.1", Source: strings.Repeat("a", 40), Channel: "native-preview"}
	root := t.TempDir()
	dir := filepath.Join(root, "docs", "releases")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, p.Tag+".md"), []byte("notes"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name           string
		stale          int
		lost, conflict bool
		wantErr        string
		wantReads      int
	}{
		{name: "visible immediately", wantReads: 1},
		{name: "delayed listing", stale: 2, wantReads: 3},
		{name: "lost response and delayed listing", stale: 1, lost: true, wantReads: 2},
		{name: "not visible within budget", stale: 100, wantErr: "still absent", wantReads: 6},
		{name: "ambiguous draft", conflict: true, wantErr: "ambiguous release", wantReads: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				g := newGithub(t.Context(), true)
				g.token = "stub"
				writes, reads := 0, 0
				row := fmt.Sprintf("{\"id\":7,\"tag_name\":%q,\"draft\":true,\"prerelease\":true,\"body\":\"notes\"}", p.Tag)
				g.client.Transport = mockRoute(func(req *http.Request) (*http.Response, error) {
					var body string
					switch req.Method + " " + strings.TrimPrefix(req.URL.String(), apiRoot) {
					case "GET git/ref/tags/" + p.Tag:
						body = fmt.Sprintf("{\"object\":{\"type\":\"commit\",\"sha\":%q}}", p.Source)
					case "POST releases":
						writes++
						if tc.lost {
							return nil, io.ErrUnexpectedEOF
						}
						body = row
					case "GET releases?per_page=100&page=1":
						body = "[]"
						if writes > 0 {
							reads++
							if reads > tc.stale {
								body = "[" + row + "]"
							}
							if tc.conflict {
								body = "[" + row + "," + row + "]"
							}
						}
					case "GET releases/7":
						body = row
					case "GET releases/7/assets?per_page=100&page=1":
						body = "[]"
					default:
						t.Fatalf("unexpected request %s %s", req.Method, req.URL.Path)
					}
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
				})
				start := time.Now()
				got, err := p.draft(root, g, true)
				elapsed := time.Since(start)
				if writes != 1 || reads != tc.wantReads || elapsed > 8*time.Second || (elapsed > 0) != (tc.stale > 0) {
					t.Fatalf("POSTs=%d, reads=%d, visibility wait=%v", writes, reads, elapsed)
				}
				if tc.wantErr != "" {
					if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
						t.Fatalf("expected %q, got %v", tc.wantErr, err)
					}
				} else if err != nil || got.ID != 7 {
					t.Fatalf("draft=%d, err=%v", got.ID, err)
				}
			})
		})
	}
}

func TestGitHubArchiveAndAssetMediaTypes(t *testing.T) {
	for _, row := range []struct{ path, media string }{
		{"actions/artifacts/543/zip", "application/vnd.github+json"},
		{"releases/assets/867", "application/octet-stream"},
		{"actions/runs/789/attempts/2", "application/vnd.github+json"},
	} {
		g := newGithub(t.Context(), false)
		g.token = ""
		g.client.Transport = mockRoute(func(r *http.Request) (*http.Response, error) {
			if v := r.Header.Get("Accept"); v != row.media {
				t.Errorf("%s: Accept = %s, expected %s", row.path, v, row.media)
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("OK"))}, nil
		})
		if buf, err := g.request("GET", row.path, nil, 2); err != nil || string(buf) != "OK" {
			t.Fatalf("%s: %v", row.path, err)
		}
	}
}
