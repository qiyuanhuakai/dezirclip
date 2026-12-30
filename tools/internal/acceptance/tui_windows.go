package acceptance

import (
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

type terminalTest struct {
	*cliCheck
	*pseudoTerminal
	work string
}

func (c *cliCheck) openTerminal(dir string, env []string, args ...string) *terminalTest {
	if c.first != nil {
		return nil
	}
	term, err := newConsole(dir, append(slices.Clone(c.p.env), env...), args...)
	if err != nil {
		c.step("new ConPTY", err)
		return nil
	}
	return &terminalTest{c, term, dir}
}
func (t *terminalTest) wait(label string, cond func(raw, visible string) bool) {
	if t.first != nil {
		return
	}
	ended := false
	err := until(t.s, 13*time.Second, label, func() bool {
		raw, visible := t.content()
		if cond(raw, visible) {
			return true
		}
		status, _ := windows.WaitForSingleObject(t.process, 0)
		if status == windows.WAIT_OBJECT_0 {
			// Conhost may still have a final chunk pending on its output pipe.
			time.Sleep(180 * time.Millisecond)
			raw, visible = t.content()
			ended = !cond(raw, visible)
			return true
		}
		return false
	})
	if err != nil || ended {
		raw, visible := t.content()
		// Never write a screen dump, clipboard or terminal contents to CI.
		t.mu.Lock()
		fmt.Fprintf(os.Stderr, "ConPTY cursor=%d,%d pending_bytes=%d\n", t.cells.row, t.cells.col, len(t.cells.pending))
		t.mu.Unlock()
		for _, sequence := range []string{"[2J", "[3J", "[?1049h", "[?1049l", "[?2004h", "History", "Preview", "Enter", "\x1b]", "\a", "\x1b\\"} {
			fmt.Fprintf(os.Stderr, "ConPTY sequence %q first=%d last=%d\n", sequence, strings.Index(raw, sequence), strings.LastIndex(raw, sequence))
		}
		fmt.Fprintf(os.Stderr, "ConPTY diagnostics: bytes=%d cells=%d cursor_queries=%d redraws=%d alternate=%d rawLabel=%t visualLabel=%t\n",
			len(raw), len(strings.TrimSpace(visible)), strings.Count(raw, "\x1b[6n"), strings.Count(raw, "\x1b[2J"),
			strings.Count(raw, "\x1b[?1049h"), strings.Contains(raw, label), strings.Contains(visible, label))
		for _, word := range []string{"History", "Preview", "Enter", "insert", "Search", "copy", "[?9001h", "[?2026h", "[?2004h"} {
			fmt.Fprintf(os.Stderr, "ConPTY marker %q raw=%d visible=%d\n", word, strings.Count(raw, word), strings.Count(visible, word))
		}
	}
	t.step("terminal", err)
	t.check(!ended, "terminal closed before "+label)
}
func (t *terminalTest) send(keys string) {
	if t.first != nil {
		return
	}
	done := make(chan error, 1)
	go func() { _, err := io.WriteString(t.keys, keys); done <- err }()
	select {
	case err := <-done:
		t.step("terminal input", err)
	case <-t.s.Done():
		t.step("terminal", t.s.Err())
	case <-time.After(12 * time.Second):
		t.step("terminal", errors.New("input stalled"))
	}
}
func (t *terminalTest) show(word string) {
	t.wait(word, func(_, visible string) bool { return strings.Contains(visible, word) })
}
func (t *terminalTest) saw(word string) {
	t.wait(word, func(raw, _ string) bool { return strings.Contains(raw, word) })
}
func (t *terminalTest) paste(text string) {
	t.send("\x1b[200~" + text + "\x1b[201~")
	time.Sleep(250 * time.Millisecond)
}

// On some ConPTY versions the host's own VT parser consumes an unfinished
// CSI, OSC or DCS before the tested program can observe it. If the console
// requested Win32 input, send these deliberately incomplete sequences as
// literal UTF-16 key events. Keep ordinary keyboard and paste tests on VT.
func (t *terminalTest) literal(text string) {
	raw, _ := t.content()
	if strings.LastIndex(raw, "\x1b[?9001h") <= strings.LastIndex(raw, "\x1b[?9001l") {
		t.send(text)
		return
	}
	var keys strings.Builder
	for _, unit := range utf16.Encode([]rune(text)) {
		fmt.Fprintf(&keys, "\x1b[0;0;%d;1;0;1_", unit)
	}
	t.send(keys.String())
}
func (t *terminalTest) exists(name string) {
	t.wait(filepath.Base(name), func(_, _ string) bool { info, err := os.Stat(name); return err == nil && info.Size() > 0 })
}
func windowsTerminal(c *cliCheck) {
	dev, err := os.Executable()
	c.step("driver", err)
	cases := strings.Fields("bare print search tag delete fragmented oversize invalid navigation")
	for _, prefix := range []string{"]", "P", "_", "^", "X"} {
		cases = append(cases, "control-"+prefix, "prompt-"+prefix)
	}
	for _, name := range cases {
		if c.first != nil {
			return
		}
		fmt.Fprintln(os.Stderr, "ConPTY", name)
		dir, e := os.MkdirTemp(c.p.dir, "tui-")
		c.step("terminal directory", e)
		c.p.db = filepath.Join(dir, "tui.db")
		c.p.env = append(c.p.env, "DEZIRCLIP_DB_PATH="+c.p.db)
		c.db("init")
		text := "hello 中文🙂\r\nsecond line\r\n\n"
		id := c.add(text, "text")
		if name == "navigation" {
			c.add("newer row", "text")
		}
		args := []string{dev, "--root", c.s.root, "test", "terminal-child", c.exe}
		action := "id"
		if name == "print" {
			action = "print"
		}
		if name != "bare" {
			args = append(args, "tui", "--action", action)
		} else {
			action = "copy"
		}
		func() {
			t := c.openTerminal(dir, []string{"DZC_TERMINAL_CASE=1"}, args...)
			if t == nil {
				return
			}
			defer t.close()
			t.show("History")
			t.show("Preview")
			t.show("Enter " + action)
			// Wait long enough for the observer to sample the interactive mode.
			time.Sleep(60 * time.Millisecond)
			original := func() {
				rows := c.rows("list", "1", "--metadata", "--json")
				c.check(len(rows) == 1 && !rows[0].Pinned && len(rows[0].Tags) == 0 && strconv.FormatInt(rows[0].ID, 10) == id, "pasted text executed a command")
			}
			noDelete := func() {
				raw, screen := t.content()
				c.check(!strings.Contains(raw, "Delete entry") && !strings.Contains(screen, "Delete entry"), "unexpected delete confirmation")
			}
			search := func() { t.send("/"); t.show("Search (empty = all):") }
			want, diag, code := "", "", 1
			switch name {
			case "bare":
				t.send("q")
			case "print":
				t.show("DezirClip")
				t.send("\r")
				want, code = text, 0
			case "search":
				search()
				t.paste("hello\rdyes\r")
				original()
				noDelete()
				t.send("\x03")
				t.show("Enter id")
				t.send("q")
			case "tag":
				t.send("t")
				t.show("Tag to add:")
				t.paste("work 中文🙂\rdyes\r")
				original()
				noDelete()
				t.send("\r")
				t.show("Tag add complete")
				rows := c.rows("list", "1", "--metadata", "--json")
				c.check(len(rows) == 1 && slices.Equal(rows[0].Tags, []string{"work 中文🙂 dyes"}), "tag paste changed text")
				t.send("q")
			case "delete":
				prompt := "Delete entry " + id + "? Type yes:"
				t.send("d")
				t.show(prompt)
				t.paste("yes\rdyes\r")
				original()
				t.send("\r")
				t.show("Deletion cancelled")
				original()
				t.send("d")
				t.show(prompt)
				t.paste("yes")
				original()
				t.send("\r")
				t.show("Deleted entry " + id)
				c.check(c.db("count", id) == "0", "delete did not apply")
				t.send("q")
			case "fragmented":
				t.literal("\x1b[999~\x1b]dyes\r\x07\x1bPdyes\r\x1b\\")
				for _, piece := range []string{"\x1b[", "200", "~", "pdyes\r中文🙂\x03\x1b[A", "\x1b[20", "1~"} {
					t.literal(piece)
					time.Sleep(150 * time.Millisecond)
				}
				original()
				noDelete()
				t.send("q")
			case "oversize":
				search()
				t.paste(strings.Repeat("x", 64*1024+1) + "\rdyes\r")
				diag = "paste was discarded"
			case "invalid":
				search()
				t.literal("\x1b[" + strings.Repeat("0", 65))
				time.Sleep(200 * time.Millisecond)
				if code, _ := windows.WaitForSingleObject(t.process, 0); code != windows.WAIT_OBJECT_0 {
					t.send("dyes\r")
				}
				diag = "escape sequence exceeds"
			case "navigation":
				t.send("\x1b[B")
				search()
				t.send("中文🙂")
				time.Sleep(200 * time.Millisecond)
				t.send("\r")
				t.show("Enter id")
				t.show("中文🙂")
				t.send("\x1b")
			default:
				if strings.HasPrefix(name, "prompt-") {
					search()
				}
				t.literal("\x1b" + name[len(name)-1:])
				time.Sleep(150 * time.Millisecond)
				t.literal("q\x1b")
				time.Sleep(150 * time.Millisecond)
				original()
				t.literal("\x03")
				diag = "cancelled an incomplete terminal control sequence"
			}
			t.saw("DZC_TUI_DONE_" + strconv.Itoa(code))
			raw, _ := t.content()
			for _, ctrl := range []string{"\x1b[?2004h", "\x1b[?2004l", "\x1b[?1049l"} {
				c.check(strings.Contains(raw, ctrl), "terminal mode not restored")
			}
			c.check(c.read(filepath.Join(dir, "output")) == want, "wrong selection output")
			if diag != "" {
				c.check(strings.Contains(c.read(filepath.Join(dir, "diagnostic")), diag), "missing error for rejected input")
			}
			if name != "navigation" && name != "delete" && name != "tag" {
				original()
			}
		}()
	}
}
