package release

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

type mockRoute func(*http.Request) (*http.Response, error)

func (f mockRoute) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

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
