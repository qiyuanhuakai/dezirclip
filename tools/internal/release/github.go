package release

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/regexp"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
)

const apiRoot = "https://api.github.com/repos/" + repository + "/"
const uploadRoot = "https://uploads.github.com/repos/" + repository + "/"

type github struct {
	ctx      context.Context
	client   *http.Client
	token    string
	writable bool
}

func newGithub(ctx context.Context, write bool) *github {
	client := &http.Client{Timeout: 4 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) > 5 || req.Method != "GET" {
			return errors.New("unexpected GitHub redirect")
		}
		if req.URL.Host != "api.github.com" {
			req.Header.Del("Authorization")
		}
		return nil
	}}
	return &github{ctx, client, os.Getenv("GH_TOKEN"), write}
}

// Only retry reads. A write can be committed even when the response was lost.
// Callers resolve that uncertainty by inspecting the exact intended object.
func (a *github) request(method, path string, body []byte, limit int64) ([]byte, error) {
	if method != "GET" && (!a.writable || a.token == "") {
		return nil, errors.New("mutation denied on a read-only session")
	}
	root := apiRoot
	contentType := "application/json"
	if method == "POST" && strings.Contains(path, "/assets?") {
		root = uploadRoot
		contentType = "application/octet-stream"
	}
	var last error
	for i := 0; i < 4; i++ {
		if i > 0 {
			select {
			case <-a.ctx.Done():
				return nil, a.ctx.Err()
			case <-time.After(time.Second << i):
			}
		}
		req, e := http.NewRequestWithContext(a.ctx, method, root+path, bytes.NewReader(body))
		if e != nil {
			return nil, e
		}
		req.Header.Set("User-Agent", "dzc-dev")
		if a.token != "" {
			req.Header.Set("Authorization", "Bearer "+a.token)
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		if method == "GET" && strings.HasPrefix(path, "releases/assets/") {
			req.Header.Set("Accept", "application/octet-stream")
		}
		if body != nil {
			req.Header.Set("Content-Type", contentType)
		}
		resp, e := a.client.Do(req)
		if e != nil {
			// Never log a short-lived signed redirect URL.
			var ue *url.Error
			if errors.As(e, &ue) {
				e = ue.Err
			}
			last = fmt.Errorf("%s %s: %w", method, path, e)
		} else {
			data, readErr := io.ReadAll(io.LimitReader(resp.Body, limit+1))
			resp.Body.Close()
			status := resp.StatusCode
			if status >= 200 && status < 300 {
				if int64(len(data)) > limit {
					return nil, fmt.Errorf("oversized response for %s", path)
				}
				if readErr == nil {
					return data, nil
				}
				last = fmt.Errorf("incomplete read of %s", path)
			} else {
				last = fmt.Errorf("%s %s: HTTP %d", method, path, status)
				if status < 500 && status != 429 {
					return nil, last
				}
			}
		}
		if method != "GET" {
			break
		}
	}
	return nil, last
}
func (a *github) get(path string, out any) error {
	b, e := a.request("GET", path, nil, 64<<20)
	if e != nil {
		return e
	}
	if e = json.Unmarshal(b, out); e != nil {
		return fmt.Errorf("invalid API response %s: %w", path, e)
	}
	return nil
}
func (a *github) change(method, path string, in any) error {
	b, e := json.Marshal(in)
	if e != nil {
		return e
	}
	_, e = a.request(method, path, b, 8<<20)
	return e
}
func pageURL(path string, i int) string {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return fmt.Sprintf("%s%sper_page=100&page=%d", path, sep, i)
}
func pages[T any](a *github, path string) ([]T, error) {
	var all []T
	for page := 1; page <= 50; page++ {
		var items []T
		if err := a.get(pageURL(path, page), &items); err != nil {
			return nil, err
		}
		if items == nil || len(items) > 100 {
			return nil, errors.New("incomplete GitHub listing")
		}
		all = append(all, items...)
		if len(items) < 100 {
			return all, nil
		}
	}
	return nil, errors.New("too many pages")
}

type refObject struct{ Type, SHA string }

func (a *github) resolve(tag string) (string, string, error) {
	var item struct {
		Object  refObject
		Message string
	}
	if err := a.get("git/ref/tags/"+url.PathEscape(tag), &item); err != nil {
		return "", "", err
	}
	subject := ""
	for i := 0; i < 8 && item.Object.Type == "tag"; i++ {
		if !artifact.IsRevision(item.Object.SHA) {
			return "", "", errors.New("invalid tag object")
		}
		path := "git/tags/" + item.Object.SHA
		item.Object = refObject{}
		item.Message = ""
		if err := a.get(path, &item); err != nil {
			return "", "", err
		}
		if i == 0 {
			subject = strings.TrimSuffix(strings.SplitN(item.Message, "\n", 2)[0], "\r")
		}
	}
	if item.Object.Type != "commit" || !artifact.IsRevision(item.Object.SHA) {
		return "", "", errors.New("invalid tag commit")
	}
	return item.Object.SHA, subject, nil
}

type asset struct {
	ID      int64     `json:"id"`
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	State   string    `json:"state"`
	Digest  string    `json:"digest"`
	Updated time.Time `json:"updated_at"`
	Created time.Time `json:"created_at"`
}

var digestPattern = regexp.MustCompile("^sha256:[a-f0-9]{64}$")

func (v asset) valid() bool {
	return v.ID > 0 && v.Name != "" && v.State == "uploaded" && v.Size > 0 && v.Size <= 512<<20 && digestPattern.MatchString(v.Digest) && !v.Created.IsZero() && !v.Updated.Before(v.Created)
}
func (v asset) matches(f File) bool {
	return v.valid() && v.Name == f.Name && v.Size == f.Size && v.Digest == "sha256:"+f.Hash
}

type release struct {
	ID     int64   `json:"id"`
	Tag    string  `json:"tag_name"`
	Body   string  `json:"body"`
	Draft  bool    `json:"draft"`
	Pre    bool    `json:"prerelease"`
	Assets []asset `json:"assets"`
}

func (r release) find(name string) asset {
	for _, s := range r.Assets {
		if s.Name == name {
			return s
		}
	}
	return asset{}
}
func (r release) same(other release) bool {
	return r.ID == other.ID && r.Tag == other.Tag && r.Body == other.Body && r.Draft == other.Draft && r.Pre == other.Pre && slices.Equal(r.Assets, other.Assets)
}
func (a *github) read(id int64, tag string) (release, error) {
	var r release
	path := fmt.Sprintf("releases/%d", id)
	if e := a.get(path, &r); e != nil {
		return r, e
	}
	if id <= 0 || r.ID != id || tag != r.Tag {
		return r, errors.New("changed release identity")
	}
	assets, err := pages[asset](a, path+"/assets")
	if err != nil {
		return r, err
	}
	ids := map[int64]bool{}
	names := map[string]bool{}
	for _, entry := range assets {
		if entry.ID <= 0 || entry.Name == "" || names[entry.Name] || ids[entry.ID] {
			return r, fmt.Errorf("ambiguous asset %q", entry.Name)
		}
		names[entry.Name] = true
		ids[entry.ID] = true
	}
	slices.SortFunc(assets, func(x, y asset) int { return strings.Compare(x.Name, y.Name) })
	r.Assets = assets
	return r, nil
}
func (a *github) lookup(tag string, optional bool) (release, error) {
	// By-tag lookup alone misses drafts. Require a successful entire listing.
	entries, e := pages[struct {
		ID  int64
		Tag string `json:"tag_name"`
	}](a, "releases")
	if e != nil {
		return release{}, e
	}
	var id int64
	for _, entry := range entries {
		if entry.Tag == tag {
			if id != 0 || entry.ID <= 0 {
				return release{}, errors.New("ambiguous release " + tag)
			}
			id = entry.ID
		}
	}
	if id == 0 {
		if !optional {
			return release{}, errors.New("release not found: " + tag)
		}
		return release{}, nil
	}
	return a.read(id, tag)
}
func (a *github) download(v asset) ([]byte, error) {
	if !v.valid() {
		return nil, fmt.Errorf("incomplete asset %q", v.Name)
	}
	b, e := a.request("GET", fmt.Sprintf("releases/assets/%d", v.ID), nil, v.Size)
	if e != nil {
		return nil, e
	}
	if int64(len(b)) != v.Size || "sha256:"+artifact.Hash(b) != v.Digest {
		return nil, fmt.Errorf("GitHub readback mismatch %q", v.Name)
	}
	return b, nil
}
func (a *github) upload(id int64, name string, b []byte) error {
	path := fmt.Sprintf("releases/%d/assets?name=%s", id, url.QueryEscape(name))
	_, e := a.request("POST", path, b, 1<<20)
	return e
}
func (a *github) rename(id int64, name string) error {
	return a.change("PATCH", fmt.Sprintf("releases/assets/%d", id), map[string]string{"name": name})
}
func (a *github) publish(id int64, pre bool) error {
	return a.change("PATCH", fmt.Sprintf("releases/%d", id), map[string]any{"draft": false, "prerelease": pre, "make_latest": map[bool]string{true: "false", false: "true"}[pre]})
}

// A successful POST can precede the draft's appearance in the releases list.
// Repeat only a complete, unambiguous read that found nothing. A lost POST
// response must never cause another create request.
func (a *github) lookupCreatedDraft(tag string) (release, error) {
	for delay := 250 * time.Millisecond; ; delay *= 2 {
		r, err := a.lookup(tag, true)
		if err != nil || r.ID != 0 {
			return r, err
		}
		if delay > 4*time.Second {
			return release{}, fmt.Errorf("draft %s still absent after creation, check the original run before retrying", tag)
		}
		select {
		case <-a.ctx.Done():
			return release{}, a.ctx.Err()
		case <-time.After(delay):
		}
	}
}

func (p Plan) draft(root string, a *github, create bool) (release, error) {
	notes, err := p.notes(root)
	if err != nil {
		return release{}, err
	}
	commit, _, err := a.resolve(p.Tag)
	if err != nil {
		return release{}, err
	}
	if commit != p.Source {
		return release{}, errors.New("tag source changed")
	}
	r, err := a.lookup(p.Tag, create)
	if err != nil {
		return r, err
	}
	if r.ID == 0 && create {
		mutation := a.change("POST", "releases", map[string]any{"tag_name": p.Tag, "target_commitish": p.Source, "name": "DezirClip " + p.Tag, "draft": true, "prerelease": p.preview(), "body": notes, "make_latest": "false"})
		r, err = a.lookupCreatedDraft(p.Tag)
		if err != nil {
			return r, errors.Join(mutation, err)
		}
	}
	if r.Pre != p.preview() || create && !r.Draft || strings.ReplaceAll(r.Body, "\r\n", "\n") != notes {
		return r, errors.New("unexpected release type, notes or draft state")
	}
	return r, nil
}
