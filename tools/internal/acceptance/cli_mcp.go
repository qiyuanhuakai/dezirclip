package acceptance

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/MoeForge/moego/base64"
	"github.com/MoeForge/moego/json"
)

type rpcResult struct {
	IsError bool
	Content []struct{ Text string }
	Tools   []struct {
		Name        string
		Annotations struct{ ReadOnlyHint bool }
	}
}
type mcpFrame struct {
	ID      int
	JSONRPC string
	Result  rpcResult
	Error   *struct{ Code int }
}

func (c *cliCheck) rpc(calls ...string) map[int]mcpFrame {
	return c.rpcOn([]string{"PATH=" + c.p.dir}, []string{c.exe, "mcp"}, calls...)
}
func (c *cliCheck) rpcOn(env, cmd []string, calls ...string) map[int]mcpFrame {
	frames := []string{`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"isolated","version":"1"}}}`, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`}
	for i, payload := range calls {
		frames = append(frames, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":%s}`, i+3, payload))
	}
	data := c.run(env, strings.Join(frames, "\n")+"\n", 0, cmd...)
	c.check(!strings.Contains(data, "private-never-expose") && !strings.Contains(data, "linux:AAECAwQ"), "MCP leaked a withheld entry")
	replies := map[int]mcpFrame{}
	for line := range strings.Lines(data) {
		var r mcpFrame
		c.step("invalid response", json.Unmarshal([]byte(line), &r))
		c.check(r.ID > 0 && r.ID <= len(calls)+2 && r.JSONRPC == "2.0", "unexpected MCP ID or protocol")
		replies[r.ID] = r
	}
	c.check(len(replies) == len(calls)+2, "MCP missing response")
	names := map[string]bool{"clipboard_list": true, "clipboard_search": true, "clipboard_get": true}
	for _, tool := range replies[2].Result.Tools {
		c.check(names[tool.Name] && tool.Annotations.ReadOnlyHint, "unexpected MCP tool or missing read-only declaration")
		delete(names, tool.Name)
	}
	c.check(len(names) == 0, "missing MCP tool")
	return replies
}

func cliMCP(c *cliCheck) {
	first := c.rpc(`{"name":"clipboard_list","arguments":{"limit":101}}`)
	c.check(first[3].Result.IsError, "unbounded MCP list")
	_, err := os.Stat(c.p.db)
	c.check(errors.Is(err, os.ErrNotExist), "invalid MCP request opened history")
	c.db("init")
	const text = "public marker\r\n你好🙂\n\n"
	public := c.add(text, "text")
	sensitive := c.add("private-never-expose marker", "text")
	hidden := c.add("encrypted marker", "text")
	c.db("mark-sensitive", sensitive, "密码")
	blob := make([]byte, 28)
	for i := range blob {
		blob[i] = byte(i)
	}
	encoded := "linux:" + base64.StdEncoding.EncodeToString(blob)
	c.db("edit", hidden, encoded, encoded)
	c.expectID(public, "list", "--metadata", "--json", "--exclude-sensitive")
	c.expectID(public, "search", "marker", "--metadata", "--json", "--exclude-sensitive")
	for _, id := range []string{sensitive, hidden} {
		c.check(c.run(nil, "", 1, c.exe, "get", id, "--exclude-sensitive", "--json") == "", "sensitive read returned output")
	}
	replies := c.rpc(`{"name":"clipboard_list","arguments":{"limit":1}}`,
		`{"name":"clipboard_get","arguments":{"id":`+public+`,"max_chars":3}}`,
		`{"name":"clipboard_get","arguments":{"id":`+sensitive+`}}`,
		`{"name":"clipboard_get","arguments":{"id":`+hidden+`}}`,
		`{"name":"clipboard_search","arguments":{"query":"public"}}`,
		`{"name":"clipboard_delete","arguments":{"id":`+public+`}}`)
	for _, id := range []int{3, 4, 7} {
		r := replies[id].Result
		if len(r.Content) != 1 || r.IsError {
			c.check(false, "MCP valid request rejected")
			return
		}
		var payload struct {
			Entries   []metadata
			Content   string
			Truncated bool
		}
		c.step("MCP content", json.Unmarshal([]byte(r.Content[0].Text), &payload))
		if id == 4 {
			c.check(payload.Content == "pub" && payload.Truncated, "MCP failed truncation")
		} else {
			c.check(len(payload.Entries) == 1 && strconv.FormatInt(payload.Entries[0].ID, 10) == public && payload.Entries[0].Content == nil, "MCP invalid metadata or privacy scope")
		}
	}
	c.check(replies[5].Result.IsError && replies[6].Result.IsError && replies[8].Error != nil && replies[8].Error.Code == -32602, "MCP failed to deny access or write")
	var stats struct{ Count int }
	c.step("MCP count", json.Unmarshal([]byte(c.call("count", "--json")), &stats))
	c.check(stats.Count == 3 && c.call("get", public, "--raw") == text, "MCP mutated history")
}
