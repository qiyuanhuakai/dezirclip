// Package pastemethod manages the editor for one atomic paste preference.
// The Rust Host decides what can actually be delivered to the foreground app.
package pastemethod

import "strings"

type Settings struct {
	Method string
	Rules  []string
}

func Parse(value string) Settings {
	parts := strings.Split(value, ";")
	method := parts[0]
	switch method {
	case "":
		method = "auto"
	case "game_mode":
		method = "keyboard:10"
	}
	return Settings{Method: method, Rules: parts[1:]}
}

func (s Settings) Strategy() string {
	switch s.Method {
	case "special", "auto":
		return s.Method
	case "direct", "text_insert":
		return "text_insert"
	}
	if strings.HasPrefix(s.Method, "keyboard:") {
		return "text_insert"
	}
	return "shortcut"
}

func (s Settings) WithMethod(method string) string {
	return strings.Join(append([]string{method}, s.Rules...), ";")
}

func (s Settings) Rule(name string, remove bool) string {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, ";=\r\n") {
		return ""
	}
	result := []string{s.Method}
	for _, rule := range s.Rules {
		app, _, _ := strings.Cut(rule, "=")
		if !strings.EqualFold(app, name) {
			result = append(result, rule)
		}
	}
	if !remove {
		result = append(result, name+"="+s.Method)
	}
	return strings.Join(result, ";")
}
