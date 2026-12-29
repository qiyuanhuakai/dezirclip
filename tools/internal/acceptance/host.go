package acceptance

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
)

type privacyReport struct {
	Active  bool
	Epoch   uint64 `json:"privacy_epoch"`
	Expires *int64 `json:"expires_at_ms"`
}
type serviceReport struct {
	Mode    string
	Capture bool `json:"capture_owner"`
	State   struct {
		ID       string `json:"service_instance_id"`
		Epoch    uint64 `json:"privacy_epoch"`
		Sequence uint64 `json:"event_sequence"`
	}
	Privacy privacyReport
}

func (c *cliCheck) status(data string) serviceReport {
	var r serviceReport
	c.step("service report", json.Unmarshal([]byte(data), &r))
	c.check(!r.Capture && r.State.ID != "", "unexpected clipboard owner or missing service identity")
	return r
}
func (c *cliCheck) session(args ...string) privacyReport {
	var r privacyReport
	c.step("privacy report", json.Unmarshal([]byte(c.call(append(args, "--json")...)), &r))
	return r
}
func (c *cliCheck) grant(args ...string) string {
	var v struct {
		Grant   string
		Expires int64 `json:"expires_at_ms"`
	}
	c.step("authorize", json.Unmarshal([]byte(c.call(args...)), &v))
	c.check(len(v.Grant) == 64 && v.Expires > time.Now().UnixMilli(), "invalid delegated authorization")
	return v.Grant
}

// Write the Go fixture beside *copies* of the tested CLI and Service. The
// executable locator must exercise the installed layout, never a PATH lookup.
func (c *cliCheck) companions() string {
	fixture := filepath.Join(c.p.dir, suffix("dzc-desktop-fixture"))
	c.step("build host client", c.s.unit("clients/go", "go", "build", "-mod=readonly", "-o", fixture, "./cmd/host-fixture"))
	for _, name := range []string{"dzc", "dzc-service"} {
		c.step("stage client companion", copyOne(c.s.binary(name), filepath.Join(c.p.dir, suffix(name)), 0700))
	}
	c.exe = filepath.Join(c.p.dir, suffix("dzc"))
	return fixture
}
func hostLifecycle(c *cliCheck) {
	fixture := c.companions()
	c.run(nil, "", 1, c.exe, "service", "status", "--json")
	_, err := os.Stat(c.p.db)
	c.check(errors.Is(err, os.ErrNotExist), "passive status created a database")
	if c.first != nil {
		return
	}
	defer func() {
		if c.first != nil {
			_ = c.s.stopService(c.p.dir, c.exe, c.p.env)
		}
	}()
	start := func() serviceReport { return c.status(c.call("service", "start", "--no-capture", "--json")) }
	first := start()
	c.check(first.Mode == "service", "no service")
	for _, mode := range []string{"attach", "start"} {
		r := c.status(c.run(nil, "", 0, fixture, "--desktop", c.s.version, mode))
		c.check(first.State.ID == r.State.ID, "desktop replaced owner: "+mode)
	}
	c.check(first.State.ID == start().State.ID, "repeated start changed owner")
	on := c.session("privacy", "on", "--seconds", "60")
	check := c.session("privacy", "status")
	c.check(on.Active && on.Epoch > first.Privacy.Epoch && on.Expires != nil && check.Active && check.Epoch == on.Epoch && check.Expires != nil && *on.Expires == *check.Expires, "timed privacy session")
	off := c.session("privacy", "off")
	c.check(!off.Active && off.Epoch > on.Epoch && off.Expires == nil, "privacy epoch did not advance")
	grant := c.grant("service", "grant-surface", "--copy")
	c.call("service", "revoke", grant)
	c.call("service", "stop")
	c.run(nil, "", 1, c.exe, "service", "status", "--json")
	second := start()
	c.check(second.State.ID != first.State.ID && second.Privacy == off && second.State.Sequence == 0, "invalid Host replacement")
	c.call("service", "stop")
	c.run(nil, "", 1, c.exe, "service", "status", "--json")
}

func hostClients(c *cliCheck) {
	defer func() {
		if c.first != nil {
			_ = c.s.stopService(c.p.dir, c.exe, c.p.env)
		}
	}()
	c.call("add", "synthetic ordinary note")
	c.status(c.call("service", "start", "--no-capture", "--json"))
	const list = `{"name":"clipboard_list","arguments":{"limit":20}}`
	const get = `{"name":"clipboard_get","arguments":{"id":1}}`
	call := func(method, grant string) rpcResult {
		frames := c.rpcOn([]string{"DEZIRCLIP_HOST_GRANT=" + grant}, []string{c.exe, "mcp", "--host"}, method)
		c.check(frames[3].Error == nil, "unexpected tool protocol error")
		return frames[3].Result
	}
	listed := call(list, "")
	c.check(!listed.IsError && len(listed.Content) == 1, "no metadata result")
	if c.first != nil {
		return
	}
	var page struct{ Entries []metadata }
	c.step("projection", json.Unmarshal([]byte(listed.Content[0].Text), &page))
	c.check(len(page.Entries) == 1 && page.Entries[0].ID == 1 && !strings.Contains(listed.Content[0].Text, `"content":`), "metadata projection contains a body")
	c.check(call(get, "").IsError, "ungranted read")
	grant := c.grant("service", "grant-mcp")
	got := call(get, grant)
	c.check(!got.IsError && len(got.Content) == 1, "authorized read rejected")
	if c.first != nil {
		return
	}
	var row metadata
	c.step("body", json.Unmarshal([]byte(got.Content[0].Text), &row))
	c.check(row.Content != nil && *row.Content == "synthetic ordinary note", "wrong authorized content")
	c.call("service", "revoke", grant)
	c.check(call(get, grant).IsError, "revoked grant retained access")
	on := c.session("privacy", "on")
	c.run(nil, "", 1, c.exe, "add", "synthetic refused note")
	c.check(len(c.rows("list", "--metadata", "--json")) == 1, "unconfirmed private write")
	c.call("add", "synthetic confirmed note", "--confirm-persistence")
	c.run(nil, "", 1, c.exe, "edit", "1", "synthetic refused edit")
	c.call("edit", "1", "synthetic confirmed edit", "--confirm-persistence")
	c.check(on.Active && c.session("privacy", "status").Epoch == on.Epoch, "forced persistence changed privacy")
	c.session("privacy", "off")
	c.check(len(c.rows("list", "--metadata", "--json")) == 2, "confirmed write lost")
	c.call("service", "stop")
	c.check(call(list, "").IsError, "Host MCP silently opened database after service exit")
}
