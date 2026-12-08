package taglibrary

import (
	"strings"
	"unicode/utf8"

	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
)

type Navigation struct {
	Selected, Query, Sort string
	SelectInitial         bool
}

func Open() Navigation { return Navigation{Sort: "time", SelectInitial: true} }

func (n *Navigation) ChooseInitial(catalog *Catalog) bool {
	if !n.SelectInitial || !catalog.Fresh() {
		return false
	}
	n.SelectInitial = false
	if n.Selected != "" {
		return false
	}
	for name := range catalog.Snapshot().Names() {
		n.Selected = name
		return true
	}
	return false
}

func (n Navigation) Filter() history.Filter {
	query := strings.TrimSpace(n.Query)
	if utf8.RuneCountInString(query) > 256 {
		query = string([]rune(query)[:256])
	}
	return history.Filter{Query: query, Tag: n.Selected, Sort: n.Sort}
}

func ParseTagQuery(query string) (string, bool) {
	prefix, tag, found := strings.Cut(strings.TrimSpace(query), ":")
	return strings.TrimSpace(tag), found && strings.EqualFold(prefix, "tag")
}

func MatchesName(name, query string) bool {
	if tag, ok := ParseTagQuery(query); ok {
		query = tag
	}
	return strings.Contains(strings.ToLower(name), strings.ToLower(strings.TrimSpace(query)))
}
