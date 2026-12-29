package acceptance

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/MoeForge/moego/json"
)

// A failing subprocess stops the sequence before any dependent operation.
// No command lines, input, or history data are included in the report.
type cliCheck struct {
	s           *suite
	p           profile
	exe, helper string
	first       error
}

func cliCase(run func(*cliCheck)) func(*suite) error {
	return func(s *suite) (err error) {
		p, err := scratch()
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, p.close()) }()
		helper := os.Getenv("DZC_PROFILE_FIXTURE")
		if helper == "" {
			helper = filepath.Join(s.root, "target", "debug", "examples", suffix("profile_fixture"))
		}
		c := &cliCheck{s: s, p: p, exe: s.binary("dzc"), helper: helper}
		run(c)
		return c.first
	}
}
func (c *cliCheck) check(pass bool, what string) {
	if !pass && c.first == nil {
		c.first = errors.New(what)
	}
}
func (c *cliCheck) step(name string, e error) {
	if c.first == nil && e != nil {
		c.first = fmt.Errorf("%s: %w", name, e)
	}
}
func (c *cliCheck) run(env []string, input string, code int, cmd ...string) string {
	if c.first != nil {
		return ""
	}
	task := *c.s
	ctx, cancel := context.WithTimeout(c.s, 30*time.Second)
	defer cancel()
	task.Context = ctx
	child := task.command(c.p.dir, append(slices.Clone(c.p.env), env...), cmd...)
	child.Stdin = strings.NewReader(input)
	var stderr bytes.Buffer
	child.Stderr = &stderr
	out, e := child.Output()
	if ctx.Err() != nil {
		c.step("child timeout", ctx.Err())
		return ""
	}
	var failed *exec.ExitError
	if e != nil && !errors.As(e, &failed) {
		c.step("launch "+filepath.Base(cmd[0]), e)
		return ""
	}
	what := filepath.Base(cmd[0])
	if cmd[0] == c.exe && len(cmd) > 1 {
		what += " " + cmd[1]
	}
	got := child.ProcessState.ExitCode()
	c.check(got == code, fmt.Sprintf("%s exit %d, expected %d", what, got, code))
	c.check(!bytes.Contains(stderr.Bytes(), []byte("panicked")) && !bytes.Contains(stderr.Bytes(), []byte("private-never-expose")), what+" panicked or leaked a payload")
	if cmd[0] == c.exe && len(cmd) > 1 && cmd[1] == "mcp" {
		c.check(stderr.Len() == 0, "MCP wrote to stderr")
	}
	return string(out)
}
func (c *cliCheck) call(args ...string) string {
	return c.run(nil, "", 0, append([]string{c.exe}, args...)...)
}
func (c *cliCheck) db(args ...string) string {
	return strings.TrimSpace(c.run(nil, "", 0, append([]string{c.helper, c.p.db}, args...)...))
}
func (c *cliCheck) add(text, kind string) string {
	r := strings.TrimSpace(c.run(nil, text, 0, c.exe, "add", "-", "--type", kind))
	id, ok := strings.CutPrefix(r, "Added: id=")
	i, e := strconv.ParseInt(id, 10, 64)
	c.check(ok && e == nil && i > 0, "add returned no entry id")
	return id
}
func (c *cliCheck) read(path string) string {
	if c.first != nil {
		return ""
	}
	data, err := os.ReadFile(path)
	c.step("fixture read", err)
	return string(data)
}
func (c *cliCheck) write(path, data string) {
	if c.first == nil {
		c.step("fixture write", os.WriteFile(path, []byte(data), 0600))
	}
}

type metadata struct {
	ID            int64
	Type, Preview string
	Content       *string
	Pinned        bool
	Tags          []string
}

func (c *cliCheck) rows(args ...string) []metadata {
	var out []metadata
	c.step("metadata", json.Unmarshal([]byte(c.call(args...)), &out))
	for _, r := range out {
		c.check(r.Content == nil && utf8.RuneCountInString(r.Preview) <= 500 && r.ID > 0, "invalid metadata projection")
	}
	return out
}
func (c *cliCheck) expectID(want string, args ...string) {
	rows := c.rows(args...)
	if want == "" {
		c.check(len(rows) == 0, "expected empty page")
		return
	}
	c.check(len(rows) == 1 && strconv.FormatInt(rows[0].ID, 10) == want, fmt.Sprintf("wrong %s page, expected id %s, got %d rows", args[0], want, len(rows)))
}
func cliHistory(c *cliCheck) {
	c.db("init")
	var ids []string
	for n, kind := range []string{"code", "text", "code", "url", "text", "text", "text"} {
		ids = append(ids, c.add("needle record "+strconv.Itoa(n), kind))
	}
	c.db("order")
	for _, q := range [][2]string{{"contains", "needle"}, {"fuzzy", "ndl"}, {"regex", "n.*dle"}, {"fts5", "needle"}} {
		for i, want := range []string{ids[2], ids[0], ""} {
			c.expectID(want, "search", "--kind", "code", "--mode", q[0], "--limit", "1", "--offset", strconv.Itoa(i), "--metadata", "--json", "--", q[1])
		}
		c.expectID("", "search", "--kind", "missing", "--mode", q[0], "--limit", "1", "--metadata", "--json", "--", q[1])
	}
	c.call("pin", ids[1], "--quiet")
	c.call("tag", "add", ids[0], "work")
	c.expectID(ids[0], "list", "1", "--tag", "work", "--metadata", "--json")
	seen := map[string]bool{}
	for i := 0; i < 7; i += 3 {
		rows := c.rows("list", "3", "--offset", strconv.Itoa(i), "--metadata", "--json")
		c.check(len(rows) == min(3, 7-i), "pagination length")
		for j, r := range rows {
			id := strconv.FormatInt(r.ID, 10)
			c.check(!seen[id] && slices.Contains(ids, id) && (i+j != 0 || r.Pinned && id == ids[1]), "unstable pinned pagination")
			seen[id] = true
		}
	}
	// The mixed-kind sample above has another pinned "needle". Exercise
	// full-content matches in an independent profile so ranking cannot mask them.
	c.p.db = filepath.Join(c.p.dir, "long.db")
	c.p.env = append(c.p.env, "DEZIRCLIP_DB_PATH="+c.p.db)
	c.db("init")
	full := strings.Repeat("x", 2500) + "needle-after-long-prefix"
	id := c.add(full, "text")
	for _, q := range [][2]string{{"contains", "needle-after"}, {"regex", "needle-after-.*-prefix"}, {"fuzzy", "nalp"}, {"fts5", "needle"}} {
		c.expectID(id, "search", q[1], "--mode", q[0], "--limit", "1", "--metadata", "--json")
	}
}
func cliBackup(c *cliCheck) {
	c.db("init")
	text := "Text start\r\n" + strings.Repeat("中文🙂 line\r\n", 400) + "tail\n\n"
	html := "<article>" + strings.Repeat("<p>中文 long HTML payload</p>", 400) + "</article>\n"
	a, b := c.add(text, "text"), c.add(html, "html")
	c.check(c.call("get", a, "--mime", "text/plain") == text, "raw MIME")
	backup := filepath.Join(c.p.dir, "备份.json")
	c.call("export", backup, "--quiet")
	c.p.db = filepath.Join(c.p.dir, "restored.db")
	c.p.env = append(c.p.env, "DEZIRCLIP_DB_PATH="+c.p.db)
	c.db("init")
	c.call("import", backup, "--quiet")
	c.check(c.call("get", a, "--raw") == text && c.call("get", b, "--raw") == html, "full length import")
	c.call("pin", a, "--quiet")
	c.call("tag", "add", b, "keep")
	c.add("unprotected leftover", "text")
	var data map[string]any
	c.step("backup", json.Unmarshal([]byte(c.read(backup)), &data))
	entries, ok := data["entries"].([]any)
	c.check(ok && len(entries) == 2, "backup entry count")
	if c.first != nil {
		return
	}
	v := data["version"]
	data["version"] = 999999
	save := func() {
		encoded, err := json.Marshal(data)
		c.step("backup encode", err)
		c.write(backup, string(encoded))
	}
	save()
	c.run(nil, "", 1, c.exe, "import", backup, "--mode", "replace", "--quiet")
	rows := c.rows("list", "3", "--metadata", "--json")
	c.check(len(rows) == 3 && rows[0].Pinned && c.call("get", a, "--raw") == text, "invalid import damaged original history")
	data["version"] = v
	for _, entry := range entries {
		row, ok := entry.(map[string]any)
		if !ok {
			c.check(false, "unexpected backup row")
			return
		}
		row["id"] = 7
		if row["content_type"] == "html" {
			row["id"] = 42
		}
		row["use_count"], row["is_pinned"], row["pinned_order"] = 17, true, 9
		row["ocr_text"], row["kinds"], row["tags"] = "preserved OCR text", []string{"code", "url"}, []string{"imported"}
	}
	save()
	c.call("import", backup, "--mode", "replace", "--quiet")
	c.check(c.call("get", "7", "--raw") == text && c.call("get", "42", "--raw") == html, "sparse import changed content or ids")
	c.db("check-import")
}
func cliCapabilities(c *cliCheck) {
	type availability struct{ Status, Reason string }
	type probe struct {
		Active         bool
		Backend, Probe string
		Availability   availability
	}
	for _, session := range []string{"", "DISPLAY=:65530", "WAYLAND_DISPLAY=synthetic-wayland"} {
		var env []string
		if session != "" {
			if runtime.GOOS != "linux" {
				continue
			}
			env = []string{session}
		}
		out := c.run(env, "", 0, c.exe, "capabilities", "--json")
		var response map[string]json.RawMessage
		c.step("capabilities", json.Unmarshal([]byte(out), &response))
		var proto struct{ Major, Minor int }
		c.step("protocol", json.Unmarshal(response["protocol"], &proto))
		c.check(string(response["scope"]) == `"embedded_client"` && proto.Major == 1 && proto.Minor == 0, "capabilities scope/version")
		var read availability
		for _, name := range strings.Fields("read write monitor auto_paste global_shortcut resolve_source read_privacy_hints") {
			var result probe
			c.step(name, json.Unmarshal(response[name], &result))
			c.check(!result.Active && result.Backend != "" && result.Probe != "", "eager or incomplete probe: "+name)
			if name == "read" {
				read = result.Availability
			}
			if name == "read_privacy_hints" {
				c.check(result.Availability == read, "privacy hints diverged from read")
			}
			if name == "global_shortcut" {
				c.check(result.Availability.Reason == "adapter_unavailable", "global shortcut availability")
			}
			if runtime.GOOS == "linux" && name != "global_shortcut" && name != "monitor" {
				reason := "no_graphical_session"
				if session != "" {
					reason = "connection_unavailable"
				}
				if strings.HasPrefix(session, "WAYLAND") && name == "resolve_source" {
					reason = "protocol_limit"
				}
				if strings.HasPrefix(session, "WAYLAND") && name == "auto_paste" {
					reason = "adapter_unavailable"
				}
				c.check(result.Availability == (availability{"unsupported", reason}), "invalid unavailable reason: "+name+" "+result.Availability.Reason)
			}
		}
	}
	if runtime.GOOS == "linux" {
		c.run([]string{"DISPLAY=:65530", "XDG_SESSION_TYPE=x11"}, "", 1, c.exe, "clipboard", "formats", "--json")
	}
	_, err := os.Stat(c.p.db)
	c.check(errors.Is(err, os.ErrNotExist), "capability probe opened database")
}
