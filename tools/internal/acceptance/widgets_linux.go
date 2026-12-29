package acceptance

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/qiyuanhuakai/dezirclip/tools/internal/standalone"
)

func linuxWidgets(c *cliCheck) {
	c.step("shell availability", require("bash", "zsh", "fish"))
	if c.first != nil {
		return
	}
	c.step("Readline real PTY", standalone.VerifyReadline(c.s, c.exe))
	if c.first != nil {
		return
	}
	tmp := c.p.dir
	fake := c.fakePicker()
	dir := filepath.Join(tmp, "中文 dir's $()")
	c.step("mkdir", os.Mkdir(dir, 0700))
	exe := filepath.Join(dir, "dzc")
	c.step("copy", copyOne(c.exe, exe, 0700))
	for _, sh := range []string{"bash", "zsh", "fish"} {
		widget := filepath.Join(tmp, "generated."+sh)
		c.write(widget, c.run(nil, "", 0, exe, sh))
		quote := `source "$1"; printf "%s" "$DZC_BIN"`
		insert := `source "$1"; prefix="前pre:"; READLINE_LINE="$prefix"tail; READLINE_POINT=` + "$" + "{#prefix}" + `; _dzc_insert; printf "%s" "$READLINE_LINE"`
		if sh == "fish" {
			quote = `source "$argv[1]"; printf "%s" "$DZC_BIN"`
			insert = `source "$argv[1]"; function commandline; if test "$argv[1]" = --insert; printf "前pre:%stail" "$argv[-1]"; end; end; __dzc_insert`
		} else if sh == "zsh" {
			insert = `source "$1"; zle() { :; }; LBUFFER="前pre:"; RBUFFER=tail; _dzc_insert; printf "%s" "$LBUFFER$RBUFFER"`
		}
		run := func(env []string, command, path string) string {
			args := []string{sh, "-c", command}
			if sh != "fish" {
				args = append(args, "widget-check")
			}
			return c.run(env, "", 0, append(args, path)...)
		}
		c.check(run(nil, quote, widget) == exe, sh+" changed generated executable path")
		for _, backend := range []string{"tui", "fzf", ""} {
			source := widget
			if backend == "" {
				source = filepath.Join(c.s.root, "integrations", "shell", "dzc."+sh)
			}
			for _, code := range []string{"0", "1", "130", "2"} {
				env := []string{"DZC_BIN=" + fake, "DZC_FAKE_MODE=widget", "DZC_FAKE_PAYLOAD=" + widgetPayload, "DZC_FAKE_EXIT=" + code}
				if backend != "" {
					env = append(env, "DZC_PICKER="+backend)
				}
				out := run(env, insert, source)
				want := "前pre:tail"
				if code == "0" {
					want = "前pre:" + widgetPayload + "tail"
				} else if sh == "fish" {
					want = ""
				}
				c.check(out == want, sh+" failed literal insertion or cancellation ("+backend+","+code+")")
				args := []string{"pick", "--backend", "fzf", "--action", "insert"}
				if backend == "tui" {
					args = []string{"tui", "--action", "insert"}
				}
				c.check(c.read(filepath.Join(tmp, "arguments.bin")) == strings.Join(args, "\x00"), "bad widget arguments")
			}
		}
	}
}
