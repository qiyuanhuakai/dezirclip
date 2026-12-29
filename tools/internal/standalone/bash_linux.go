package standalone

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/creack/pty"
)

func init() { packageTerminal = VerifyReadline }

// VerifyReadline exercises the widget emitted by the actual extracted binary
// inside a private PTY. Only the selector result and exit status are synthetic.
func VerifyReadline(ctx context.Context, binary string) (err error) {
	dir, err := os.MkdirTemp("", "dzc readline-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	env := []string{"HOME=" + dir, "HISTFILE=/dev/null", "TERM=xterm-256color", "INPUTRC=/dev/null", "PATH=/usr/bin:/bin", "DEZIRCLIP_DB_PATH=" + filepath.Join(dir, "untouched.db")}
	s := shell{binary, dir, env}
	widget, err := s.run("", false, "bash")
	if err != nil {
		return err
	}
	files := map[string]string{
		"widget":   string(widget),
		"selector": "#!/bin/sh\nprintf '%s' \"$RESULT\"\nexit \"$CODE\"\n",
		"setup": `source "$HOME/widget"
PS1='DZC_BASH_READY> '
_dzc_probe_line() {
  printf '%s' "$READLINE_LINE" > "$HOME/line"
  printf '%s' "$READLINE_POINT" > "$HOME/cursor"
  printf '%s' "$LC_ALL" > "$HOME/locale"
  READLINE_LINE=''
}
bind -x '"\C-x":_dzc_probe_line'
`,
	}
	for k, v := range files {
		if err = os.WriteFile(filepath.Join(dir, k), []byte(v), 0700); err != nil {
			return err
		}
	}
	versionCmd := exec.CommandContext(ctx, "bash", "--noprofile", "--norc", "-c", `printf '%s' "${BASH_VERSINFO[0]}"`)
	versionCmd.Env = env
	raw, err := versionCmd.Output()
	if err != nil {
		return err
	}
	major, err := strconv.Atoi(string(raw))
	if err != nil {
		return err
	}
	if major < 5 {
		// AlmaLinux 8 ships Bash 4.4. Its byte-oriented Readline cannot
		// implement the widget's unicode contract. Assert explicit refusal.
		probe := exec.CommandContext(ctx, "bash", "--noprofile", "--norc", "-c", `
        source "$HOME/widget"
        READLINE_LINE="prefix:tail"; READLINE_POINT=7
        if _dzc_insert; then exit 72; fi
        [[ $READLINE_LINE == prefix:tail && $READLINE_POINT == 7 ]]
        `)
		probe.Env = append(env, "DZC_BIN="+filepath.Join(dir, "selector"), "CODE=0", "RESULT=unsafe")
		report, e := probe.CombinedOutput()
		if e != nil || !strings.Contains(string(report), "requires Bash 5 or newer") {
			return errors.New("Bash 4 must reject the widget without editing the buffer")
		}
		fmt.Fprintln(os.Stderr, "Verified explicit Bash 4 widget refusal")
		return nil
	}
	const multi = "中文🙂\r\n$(not-a-command)\r\n\n"
	for n, c := range []struct{ start, output, after, locale, exit string }{
		{"前", "X", "", "C.UTF-8", "0"},
		{"pre:", "中文🙂", "X", "C.UTF-8", "0"},
		{"前pre:", multi, "X", "C.UTF-8", "0"},
		{"前", multi, "X", "C.UTF-8", "1"},
		{"前", multi, "X", "C.UTF-8", "130"},
		{"前", multi, "X", "C.UTF-8", "2"},
		{"pre:", "中文🙂", "X", "C", "0"},
	} {
		start := c.start
		if c.exit == "0" {
			start += c.output
		}
		start += c.after
		pos := utf8.RuneCountInString(start)
		if c.locale == "C" {
			pos = len(start)
		}
		for _, name := range []string{"line", "cursor", "locale"} {
			_ = os.Remove(filepath.Join(dir, name))
		}
		cmd := exec.CommandContext(ctx, "bash", "--noprofile", "--rcfile", filepath.Join(dir, "setup"), "-i")
		cmd.Dir = dir
		cmd.Env = append(env, "LANG="+c.locale, "LC_ALL="+c.locale, "DZC_BIN="+filepath.Join(dir, "selector"), "DZC_PICKER=tui", "RESULT="+c.output, "CODE="+c.exit)
		if err := runReadline(ctx, cmd, c.start+"tail"+strings.Repeat("\x1b[D", 4)+"\x07"+c.after+"\x18", start+"tail", strconv.Itoa(pos), c.locale); err != nil {
			return fmt.Errorf("Bash PTY case %d: %w", n+1, err)
		}
	}
	if _, err = os.Stat(filepath.Join(dir, "untouched.db")); !errors.Is(err, os.ErrNotExist) {
		return errors.New("widget generation opened a database")
	}
	return nil
}

type prompt struct {
	mu sync.Mutex
	s  string
}

func (p *prompt) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.s) < 16384 {
		p.s += string(b)
	}
	return len(b), nil
}
func (p *prompt) ready() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Contains(p.s, "DZC_BASH_READY>")
}
func runReadline(ctx context.Context, cmd *exec.Cmd, keys, line, pos, locale string) error {
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 30, Cols: 110})
	if err != nil {
		return err
	}
	p := new(prompt)
	go func() { _, _ = io.Copy(p, tty) }()
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait(); _ = tty.Close() }()
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	sent := false
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			p.mu.Lock()
			defer p.mu.Unlock()
			return fmt.Errorf("missing Readline probe, input sent=%t, transcript bytes=%d, command error=%t, locale error=%t", sent, len(p.s), strings.Contains(p.s, "not found"), strings.Contains(p.s, "locale"))
		case <-tick.C:
			if !sent && p.ready() {
				if _, err = io.WriteString(tty, keys); err != nil {
					return err
				}
				sent = true
			}
			if !sent {
				continue
			}
			read := func(name string) string { data, _ := os.ReadFile(filepath.Join(cmd.Dir, name)); return string(data) }
			if read("locale") == "" {
				continue
			}
			if read("locale") != locale || read("cursor") != pos || read("line") != line {
				return fmt.Errorf("line, cursor or locale changed unexpectedly (cursor %s, want %s)", read("cursor"), pos)
			}
			return nil
		}
	}
}
