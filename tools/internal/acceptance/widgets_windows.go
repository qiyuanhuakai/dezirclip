package acceptance

import (
	"fmt"
	"github.com/MoeForge/moego/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

func psQuote(text string) string { return "'" + strings.ReplaceAll(text, "'", "''") + "'" }

func windowsShell(c *cliCheck) {
	shellCases(c, "pwsh")
}
func windowsNu(c *cliCheck) {
	shellCases(c, "nu")
}
func shellCases(c *cliCheck, name string) {
	c.step("editor", require(name))
	if c.first != nil {
		return
	}
	tmp := c.p.dir
	fake := c.fakePicker()
	dir := filepath.Join(tmp, "中文 dir's $()")
	c.step("mkdir", os.Mkdir(dir, 0700))
	exe := filepath.Join(dir, "dzc.exe")
	c.step("copy", copyOne(c.exe, exe, 0700))
	ext := ".ps1"
	if name == "nu" {
		ext = ".nu"
	}
	widget := filepath.Join(tmp, "generated"+ext)
	c.write(widget, c.run(nil, "", 0, exe, name))
	static := filepath.Join(c.s.root, "integrations", "shell", "dzc"+ext)
	var actual string
	if name == "nu" {
		actual = c.run(nil, "", 0, name, "-n", "--no-history", "-c", "source "+strconv.Quote(widget)+"; $env.DZC_BIN")
		source := "source " + strconv.Quote(static) + "; "
		out := c.run(nil, "", 0, name, "-n", "--no-history", "-c", source+source+`{binary:$env.DZC_BIN, picker:$env.DZC_PICKER, bindings:($env.config.keybindings | where name == dzc_insert)} | to json -r`)
		var settings struct {
			Binary, Picker string
			Bindings       []struct {
				Keycode string
				Mode    []string
				Event   struct{ Send, Cmd string }
			}
		}
		c.step("nu configuration", json.Unmarshal([]byte(out), &settings))
		c.check(settings.Binary == "dzc" && settings.Picker == "fzf" && len(settings.Bindings) == 1, "nu defaults or idempotence")
		if c.first != nil {
			return
		}
		b := settings.Bindings[0]
		slices.Sort(b.Mode)
		c.check(b.Keycode == "char_g" && slices.Equal(b.Mode, []string{"emacs", "vi_insert", "vi_normal"}) && b.Event.Send == "executehostcommand" && b.Event.Cmd == "dzc-insert", "nu binding")
	} else {
		actual = c.run(nil, "", 0, name, "-NoProfile", "-Command", ". "+psQuote(widget)+"; [Console]::Out.Write($env:DZC_BIN)")
	}
	c.check(strings.EqualFold(strings.TrimRight(actual, "\r\n"), exe), name+" quoting")
	c.add(widgetPayload, "text")
	cases := []string{"emacs", "error", "paste", "cancel"}
	if name == "nu" {
		cases = append(cases, "vi_insert", "vi_normal", "missing", "empty", "abort")
	}
	for _, mode := range cases {
		if c.first != nil {
			return
		}
		fmt.Fprintln(os.Stderr, "Editor", name, mode)
		generated := mode == "paste" || mode == "cancel"
		source := static
		code := map[string]string{"error": "2", "abort": "130", "empty": "1"}[mode]
		if code == "" {
			code = "0"
		}
		env := []string{"DZC_BIN=" + fake, "DZC_FAKE_MODE=widget", "DZC_FAKE_PAYLOAD=" + widgetPayload, "DZC_FAKE_EXIT=" + code}
		if mode == "missing" {
			env = append(env, "DZC_BIN="+filepath.Join(tmp, "missing.exe"))
		}
		if generated {
			env = nil
			source = widget
		}
		work, err := os.MkdirTemp(tmp, "session-")
		c.step("editor directory", err)
		observed := filepath.Join(work, "buffer")
		ready := filepath.Join(work, "ready")
		argsFile := filepath.Join(tmp, "arguments.bin")
		_ = os.Remove(argsFile)
		setup := filepath.Join(work, "setup"+ext)
		var args []string
		if name == "pwsh" {
			c.write(setup, "Import-Module PSReadLine\n. "+psQuote(source)+"\n"+`Set-PSReadLineOption -BellStyle None
$originalDzcInsert = ${function:Invoke-DzcInsert}
function Invoke-DzcInsert {
 & $originalDzcInsert
 [IO.File]::WriteAllText(`+psQuote(ready)+`,'ready')
}
Set-PSReadLineKeyHandler -Chord Ctrl+x -ScriptBlock {
 $taskLine = ''; $taskCursor = 0
 [Microsoft.PowerShell.PSConsoleReadLine]::GetBufferState([ref]$taskLine, [ref]$taskCursor)
 [IO.File]::WriteAllText(`+psQuote(observed+".new")+`, $taskLine, [Text.UTF8Encoding]::new($false))
 [IO.File]::Move(`+psQuote(observed+".new")+", "+psQuote(observed)+`)
 [Microsoft.PowerShell.PSConsoleReadLine]::RevertLine()
}
function prompt { 'DZC_READY> ' }
`)
			args = []string{name, "-NoLogo", "-NoProfile", "-NoExit", "-File", setup}
		} else {
			edit := "emacs"
			if strings.HasPrefix(mode, "vi") {
				edit = "vi"
			}
			c.write(setup, "source "+strconv.Quote(source)+"\n$env.config.edit_mode = '"+edit+"'\n"+`$env.config.show_banner = false
$env.config.show_hints = false
$env.PROMPT_COMMAND = {|| 'DZC_READY> '}
$env.PROMPT_COMMAND_RIGHT = {|| ''}
$env.PROMPT_INDICATOR = ''
$env.PROMPT_INDICATOR_VI_INSERT = 'DZC_INSERT> '
$env.PROMPT_INDICATOR_VI_NORMAL = 'DZC_NORMAL> '
def dzc-test-probe [] {
 commandline | save --force --raw `+strconv.Quote(observed)+`
 commandline edit --replace ''
}
$env.config.keybindings ++= [{name:dzc_test_probe,modifier:control,keycode:char_x,mode:[emacs vi_insert vi_normal],event:{send:executehostcommand,cmd:'dzc-test-probe'}}]
`)
			args = []string{name, "-n", "--no-history", "--config-home", work, "--execute", "source " + strconv.Quote(setup)}
		}
		func() {
			driver, e := os.Executable()
			c.step("driver", e)
			t := c.openTerminal(work, append(env, "DZC_TERMINAL_CASE=1"), append([]string{driver, "--root", c.s.root, "test", "terminal-child", "editor"}, args...)...)
			if t == nil {
				return
			}
			defer t.close()
			t.saw("DZC_READY>")
			t.send("prefix:")
			t.show("prefix:")
			if mode == "vi_normal" {
				t.send("\x1b")
				t.saw("DZC_NORMAL>")
			}
			raw, _ := t.content()
			completed := strings.Count(raw, "\x1b]133;D")
			t.send("\x07")
			if generated {
				t.show("Enter insert")
				if mode == "cancel" {
					t.send("q")
				} else {
					t.send("\r")
				}
			}
			if name == "pwsh" {
				t.exists(ready)
			} else {
				t.wait("nu returns to prompt", func(raw, _ string) bool { return strings.Count(raw, "\x1b]133;D") > completed })
			}
			t.send("\x18")
			t.exists(observed)
			time.Sleep(50 * time.Millisecond)
			want := "prefix:"
			if code == "0" && mode != "cancel" && mode != "missing" {
				if mode == "vi_normal" {
					want = "prefix" + widgetPayload + ":"
				} else {
					want += widgetPayload
				}
			}
			c.check(c.read(observed) == want, "editor changed literal text, cursor or cancellation: "+mode)
			if !generated && mode != "missing" {
				c.check(c.read(argsFile) == "pick\x00--backend\x00fzf\x00--action\x00insert", "unexpected external widget invocation")
			}
		}()
	}
}
