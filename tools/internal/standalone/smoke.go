package standalone

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/regexp"
	"github.com/qiyuanhuakai/dezirclip/tools/internal/artifact"
)

type shell struct {
	binary, work string
	env          []string
}

func (s shell) with(vars ...string) shell {
	s.env = append(slices.Clone(s.env), vars...)
	return s
}

func (s shell) run(input string, reject bool, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.binary, args...)
	cmd.Env = s.env
	cmd.Dir = s.work
	cmd.Stdin = strings.NewReader(input)
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%s: %w", args[0], ctx.Err())
	}
	if reject {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() > 0 && exit.ExitCode() < 126 {
			return out, nil
		}
		return nil, fmt.Errorf("expected controlled rejection of %s, got %v", args[0], err)
	}
	if err != nil {
		return nil, fmt.Errorf("isolated %s: %w", args[0], err)
	}
	return out, nil
}

func (s shell) query(v any, args ...string) error {
	out, err := s.run("", false, args...)
	if err != nil {
		return err
	}
	return json.Unmarshal(out, v)
}
func (s shell) mcp(version string, calls ...string) ([]json.RawMessage, error) {
	frames := []string{
		`{"jsonrpc":"2.0","id":"initialize","method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"package-verifier","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
	}
	frames = append(frames, calls...)
	out, err := s.run(strings.Join(frames, "\n")+"\n", false, "mcp")
	if err != nil {
		return nil, err
	}
	lines := bytes.Split(bytes.TrimSpace(out), []byte("\n"))
	if len(lines) != len(calls)+1 {
		return nil, errors.New("wrong MCP response count")
	}
	results := make([]json.RawMessage, len(calls))
	for i, line := range lines {
		var frame struct {
			JSONRPC, ID   string
			Result, Error json.RawMessage
		}
		id := "initialize"
		if i > 0 {
			id = strconv.Itoa(i)
		}
		if err := json.Unmarshal(line, &frame); err != nil {
			return nil, err
		}
		if frame.JSONRPC != "2.0" || frame.ID != id || len(frame.Error) != 0 || len(frame.Result) == 0 {
			return nil, fmt.Errorf("wrong MCP response %d", i)
		}
		if i == 0 {
			var hello struct{ ServerInfo struct{ Version string } }
			if err := json.Unmarshal(frame.Result, &hello); err != nil || hello.ServerInfo.Version != version {
				return nil, errors.New("wrong MCP server version")
			}
		} else {
			results[i-1] = frame.Result
		}
	}
	return results, nil
}

func (s shell) handshake(version, db string) error {
	for _, name := range []string{"bash", "zsh", "fish", "pwsh", "nu"} {
		script, err := s.run("", false, name)
		if err != nil {
			return err
		}
		if len(bytes.TrimSpace(script)) == 0 || bytes.Contains(script, []byte("__DZC_EXECUTABLE__")) || bytes.Contains(script, []byte("dzc-integrations.py")) || bytes.Contains(script, []byte("DZC_PYTHON")) {
			return fmt.Errorf("%s: invalid native widget", name)
		}
	}
	for _, env := range [][]string{{"ROFI_RETV=2"}, {"ROFI_RETV=1", "ROFI_INFO=0"}, {"ROFI_RETV=1", "ROFI_INFO=-1"}, {"ROFI_RETV=1", "ROFI_INFO=1;invalid"}} {
		if _, err := s.with(env...).run("", true, "rofi", "forged"); err != nil {
			return err
		}
	}
	replies, err := s.mcp(version, `{"jsonrpc":"2.0","id":"1","method":"tools/list"}`)
	if err != nil {
		return err
	}
	var list struct {
		Tools []struct {
			Name        string
			Annotations struct{ ReadOnlyHint bool }
			InputSchema struct{ AdditionalProperties *bool }
		}
	}
	if err := json.Unmarshal(replies[0], &list); err != nil {
		return err
	}
	var names []string
	for _, tool := range list.Tools {
		p := tool.InputSchema.AdditionalProperties
		if !tool.Annotations.ReadOnlyHint || p == nil || *p {
			return errors.New("unsafe MCP tool declaration")
		}
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"clipboard_get", "clipboard_list", "clipboard_search"}) {
		return errors.New("wrong MCP inventory")
	}
	if _, err := os.Stat(db); !errors.Is(err, os.ErrNotExist) {
		return errors.New("history opened during handshake or invalid Rofi selection")
	}
	return nil
}

func (s shell) validateHistory(id int64, want string) error {
	var rows []struct {
		ID      int64
		Content string
		Pinned  bool
		Tags    []string
	}
	if err := s.query(&rows, "list", "--json", "--", "-1"); err != nil {
		return err
	}
	if len(rows) != 1 || rows[0].ID != id || rows[0].Content != want || !rows[0].Pinned || !slices.Equal(rows[0].Tags, []string{"package-verified"}) {
		return errors.New("history edit, pin or tag was not persisted")
	}
	raw, err := s.run("", false, "get", strconv.FormatInt(id, 10), "--raw")
	if err != nil || string(raw) != want {
		return errors.New("raw content changed after roundtrip")
	}
	return nil
}

func (s shell) validateMCP(version string, id int64, want string) error {
	results, err := s.mcp(version,
		`{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"clipboard_list","arguments":{"limit":1}}}`,
		fmt.Sprintf(`{"jsonrpc":"2.0","id":"2","method":"tools/call","params":{"name":"clipboard_get","arguments":{"id":%d,"max_chars":16384}}}`, id))
	if err != nil {
		return err
	}
	var meta struct {
		Entries []struct {
			ID      int64
			Content json.RawMessage
		}
	}
	var get struct {
		Content   string
		Truncated *bool
	}
	for i, v := range []any{&meta, &get} {
		var payload struct {
			IsError bool
			Content []struct{ Text string }
		}
		if err := json.Unmarshal(results[i], &payload); err != nil || payload.IsError || len(payload.Content) != 1 {
			return errors.New("MCP lookup failed")
		}
		if err := json.Unmarshal([]byte(payload.Content[0].Text), v); err != nil {
			return err
		}
	}
	if len(meta.Entries) != 1 || meta.Entries[0].ID != id || meta.Entries[0].Content != nil || get.Content != want || get.Truncated == nil || *get.Truncated {
		return errors.New("MCP lost content or included a payload in history metadata")
	}
	return nil
}

func (s shell) roundtrip(version string) error {
	var counts map[string]int
	if err := s.query(&counts, "count", "--json"); err != nil {
		return err
	}
	if count, ok := counts["count"]; !ok || count != 0 || len(counts) != 1 {
		return errors.New("nonempty initial profile")
	}
	original := "  package-你好\r\nsecond line\r\n"
	added, err := s.run(original, false, "add", "-")
	if err != nil {
		return err
	}
	m := regexp.MustCompile(`^Added: id=([1-9][0-9]*)$`).FindStringSubmatch(strings.TrimSpace(string(added)))
	if len(m) != 2 {
		return errors.New("native add returned no entry ID")
	}
	id, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return err
	}
	raw, err := s.run("", false, "get", m[1], "--raw")
	if err != nil || string(raw) != original {
		return errors.New("get changed UTF-8 or line endings")
	}
	candidates, err := s.with("ROFI_RETV=0").run("", false, "rofi")
	if err != nil || !bytes.Contains(candidates, []byte("\x00info\x1f"+m[1]+"\n")) {
		return errors.New("missing Rofi hidden entry ID")
	}
	if _, err := s.with("ROFI_RETV=1", "ROFI_INFO=9223372036854775807").run("", true, "rofi", "forged id="+m[1]); err != nil {
		return err
	}
	if _, err := s.run("", false, "pin", m[1], "--quiet"); err != nil {
		return err
	}
	if _, err := s.run("", false, "tag", "add", m[1], "package-verified"); err != nil {
		return err
	}
	edited := original + "edited\n\n"
	if _, err := s.run(edited, false, "edit", m[1], "-", "--quiet"); err != nil {
		return err
	}
	if err := s.validateHistory(id, edited); err != nil {
		return err
	}
	if err := s.validateMCP(version, id, edited); err != nil {
		return err
	}
	backup := filepath.Join(s.work, "backup.json")
	if _, err := s.run("", false, "export", backup, "--quiet"); err != nil {
		return err
	}
	target := s.with("DEZIRCLIP_DB_PATH=" + filepath.Join(s.work, "imported.db"))
	args := []string{"import", backup, "--mode", "replace", "--quiet"}
	if _, err := target.run("", false, args...); err != nil {
		return err
	}
	if err := target.validateHistory(id, edited); err != nil {
		return err
	}
	b, err := os.ReadFile(backup)
	if err != nil {
		return err
	}
	var future map[string]json.RawMessage
	if err := json.Unmarshal(b, &future); err != nil {
		return err
	}
	future["version"] = json.RawMessage(`"dezirclip-unsupported-future-version"`)
	b, err = json.Marshal(future)
	if err != nil {
		return err
	}
	if err := os.WriteFile(backup, b, 0600); err != nil {
		return err
	}
	if _, err := target.run("", true, args...); err != nil {
		return err
	}
	return target.validateHistory(id, edited)
}

var packageTerminal func(context.Context, string) error

// Smoke executes only the extracted binary. Keep PATH empty for shell, MCP,
// Rofi and history operations and isolate all local data from the real user.
func Smoke(root, binary, version, revision string, t artifact.Target) error {
	base, err := os.MkdirTemp("", "dzc isolated-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(base)
	empty := filepath.Join(base, "empty")
	if err := os.Mkdir(empty, 0700); err != nil {
		return err
	}
	db := filepath.Join(base, "original.db")
	env := []string{"PATH=" + empty, "HOME=" + base, "USERPROFILE=" + base, "APPDATA=" + base, "LOCALAPPDATA=" + base, "XDG_DATA_HOME=" + base, "XDG_CONFIG_HOME=" + base, "XDG_CACHE_HOME=" + base, "TMPDIR=" + base, "TEMP=" + base, "TMP=" + base, "DEZIRCLIP_DB_PATH=" + db, "LANG=C.UTF-8"}
	for _, key := range []string{"SystemRoot", "WINDIR", "SystemDrive"} {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	s := shell{binary, base, env}
	v, err := s.run("", false, "--version")
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(v)) != "dzc "+version {
		return errors.New("archived binary version mismatch")
	}
	if revision != "" {
		info, err := s.run("", false, "build-info", "--json")
		if err != nil {
			return err
		}
		if err := artifact.CheckInfo(info, "cli", version, revision, t); err != nil {
			return err
		}
	}
	lazy := filepath.Join(base, "lazy.db")
	if err := s.with("DEZIRCLIP_DB_PATH="+lazy).handshake(version, lazy); err != nil {
		return err
	}
	if err := s.roundtrip(version); err != nil {
		return err
	}
	before, err := os.ReadFile(filepath.Join(root, "tests", "fixtures", "future-schema.sqlite3"))
	if err != nil {
		return err
	}
	future := filepath.Join(base, "future.db")
	if err := os.WriteFile(future, before, 0600); err != nil {
		return err
	}
	if _, err := s.with("DEZIRCLIP_DB_PATH="+future).run("", true, "count", "--json"); err != nil {
		return err
	}
	after, err := os.ReadFile(future)
	if err != nil || !bytes.Equal(before, after) {
		return errors.New("future database changed after rejection")
	}
	if packageTerminal != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		return packageTerminal(ctx, binary)
	}
	return nil
}
