package acceptance

import (
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/MoeForge/moego/json"
	x "github.com/jezek/xgb/xproto"
)

func (n *nativeSession) hotkeys(middle bool) error {
	c := n.c
	first, e := n.editorTarget("queue", "48")
	if e != nil {
		return e
	}
	defer first.stop()
	items := []string{"queue-first", "queue-second"}
	for _, item := range items {
		// xclip normally forks. Own the foreground process so cancellation and
		// teardown cannot leave a selection owner behind.
		cmd := c.s.command(c.p.dir, c.p.env, "xclip", "-selection", "clipboard", "-i", "-quiet")
		cmd.Stdin = strings.NewReader(item)
		if e = cmd.Start(); e != nil {
			return e
		}
		src := watch(cmd)
		defer src.stop()
		e = n.wait("newly captured queue entry "+item, func() bool {
			var v struct{ Content string }
			return json.Unmarshal([]byte(c.db("latest")), &v) == nil && v.Content == item
		})
		if e != nil {
			return errors.Join(e, c.first)
		}
	}
	for i, want := range []string{items[0], strings.Join(items, "")} {
		if i > 0 {
			time.Sleep(350 * time.Millisecond)
		}
		if e = n.chord(altKey, 'v'); e != nil {
			return e
		}
		if e = n.wait("sequential keyboard paste in capture order", func() bool { return n.received("queue", "0\n"+want) }); e != nil {
			return e
		}
	}
	time.Sleep(350 * time.Millisecond)
	if e = n.chord(controlKey, 'a'); e != nil {
		return e
	}
	if e = n.chord(0xff08); e != nil {
		return e
	}
	if e = n.wait("empty target", func() bool { return n.received("queue", "0\n") }); e != nil {
		return e
	}
	if e = n.chord(altKey, 'v'); e != nil {
		return e
	}
	time.Sleep(350 * time.Millisecond)
	if !n.received("queue", "0\n") {
		return errors.New("empty queue replayed an entry")
	}
	rich := "formatted fixture"
	html := "<b>" + rich + "</b>"
	stamp := time.Now().UnixMilli()
	data, e := json.Marshal(map[string]any{"version": "dezirclip-export-v2", "exported_at": stamp, "entries": []any{map[string]any{
		"id": 9001, "content_type": "rich_text", "content": rich, "html_content": html, "created_at": stamp, "updated_at": stamp, "is_pinned": false, "tags": []string{},
	}}})
	if e != nil {
		return e
	}
	path := filepath.Join(c.p.dir, "rich.json")
	c.write(path, string(data))
	c.call("import", path, "--mode", "merge")
	if c.first != nil {
		return c.first
	}
	if middle {
		if e = n.move(image.Pt(300, 430)); e != nil {
			return e
		}
		if e = n.input(x.ButtonPress, 2, image.Point{}); e != nil {
			return e
		}
		time.Sleep(300 * time.Millisecond)
		untouched := n.received("queue", "0\n")
		if e = n.input(x.ButtonRelease, 2, image.Point{}); e != nil {
			return e
		}
		if !untouched {
			return errors.New("middle paste fired before trigger release")
		}
	} else if e = n.chord(controlKey, shiftKey, 'z'); e != nil {
		return e
	}
	if e = n.wait("formatted shortcut into external editor", func() bool { return n.received("queue", "0\n"+rich) }); e != nil {
		return e
	}
	if !strings.Contains(c.run(nil, "", 0, "timeout", "3", "xclip", "-selection", "clipboard", "-t", "text/html", "-o"), html) {
		return errors.Join(c.first, errors.New("formatted shortcut discarded HTML"))
	}
	if n.viewable(mainTitle) != 0 {
		return errors.New("resident shortcut opened a window")
	}
	tasks, e := filepath.Glob(fmt.Sprintf("/proc/%d/task/*/children", n.resident.cmd.Process.Pid))
	if e != nil || len(tasks) == 0 {
		return errors.New("resident process state unavailable")
	}
	for _, task := range tasks {
		ids, _ := os.ReadFile(task)
		for _, pid := range strings.Fields(string(ids)) {
			exe, _ := os.Readlink("/proc/" + pid + "/exe")
			if exe == n.desktop {
				return errors.New("paste shortcut launched a hidden renderer")
			}
		}
	}
	return nil
}
