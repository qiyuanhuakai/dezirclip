package acceptance

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/width"
)

// Enough VT for inspecting visible prompts across ConPTY differential draws.
// Ignore styling, OSC titles and unsupported terminal features. A split escape
// or UTF-8 code point is retained until its final byte arrives.
type vtScreen struct {
	cells                        [30][110]rune
	row, col, savedRow, savedCol int
	pending                      string
	wrapNext, noWrap             bool
}

func (s *vtScreen) text() string {
	var out strings.Builder
	for _, line := range s.cells {
		for _, c := range line {
			if c == 0 {
				out.WriteByte(' ')
			} else if c > 0 {
				out.WriteRune(c)
			}
		}
		out.WriteByte('\n')
	}
	return out.String()
}
func (s *vtScreen) move(row, col int) {
	s.wrapNext = false
	s.row = min(29, max(0, row))
	s.col = min(109, max(0, col))
}

func (s *vtScreen) lineFeed() {
	s.wrapNext = false
	if s.row == len(s.cells)-1 {
		copy(s.cells[:], s.cells[1:])
		clear(s.cells[s.row][:])
	} else {
		s.row++
	}
}

func (s *vtScreen) csi(code string, op byte) {
	args := strings.Split(code, ";")
	get := func(i int) int {
		if i < len(args) {
			v, _ := strconv.Atoi(args[i])
			return max(1, min(v, 1000))
		}
		return 1
	}
	n := get(0)
	switch op {
	case 'H', 'f':
		s.move(n-1, get(1)-1)
	case 'd':
		s.move(n-1, s.col)
	case 'G', '`':
		s.move(s.row, n-1)
	case 'A':
		s.move(s.row-n, s.col)
	case 'B':
		s.move(s.row+n, s.col)
	case 'C':
		s.move(s.row, s.col+n)
	case 'D':
		s.move(s.row, s.col-n)
	case 'E':
		s.move(s.row+n, 0)
	case 'F':
		s.move(s.row-n, 0)
	case 's':
		s.savedRow, s.savedCol = s.row, s.col
	case 'u':
		s.move(s.savedRow, s.savedCol)
	case 'J':
		switch code {
		case "2":
			clear(s.cells[:])
		case "3":
			// ED 3 only erases saved lines, not the current viewport.
			return
		case "", "0":
			clear(s.cells[s.row][s.col:])
			clear(s.cells[s.row+1:])
		case "1":
			clear(s.cells[:s.row])
			clear(s.cells[s.row][:s.col+1])
		}
	case 'K':
		switch code {
		case "2":
			clear(s.cells[s.row][:])
		case "1":
			clear(s.cells[s.row][:s.col+1])
		default:
			clear(s.cells[s.row][s.col:])
		}
	case 'X':
		clear(s.cells[s.row][s.col:min(110, s.col+n)])
	case 'h', 'l':
		if code == "?7" {
			s.noWrap = op == 'l'
			s.wrapNext = false
		}
		if code == "?1049" && op == 'h' {
			clear(s.cells[:])
			s.move(0, 0)
		}
	}
}
func (s *vtScreen) feed(b []byte) (query bool) {
	source := s.pending + string(b)
	for len(source) > 0 {
		if source[0] == '\x1b' {
			if len(source) < 2 {
				break
			}
			end := 2
			if source[1] == '[' {
				for end < len(source) && (source[end] < 0x40 || source[end] > 0x7e) {
					end++
				}
				if end == len(source) {
					break
				}
				code := source[2:end]
				query = query || code == "6" && source[end] == 'n'
				s.csi(code, source[end])
				end++
			} else if strings.ContainsRune("]P^_X", rune(source[1])) {
				for end < len(source) && source[end] != '\a' && !strings.HasPrefix(source[end:], "\x1b\\") {
					end++
				}
				if end == len(source) {
					break
				}
				if source[end] == '\x1b' {
					end++
				}
				end++
			}
			source = source[end:]
			continue
		}
		if !utf8.FullRuneInString(source) {
			break
		}
		r, n := utf8.DecodeRuneInString(source)
		source = source[n:]
		switch r {
		case '\r':
			s.move(s.row, 0)
		case '\n':
			s.lineFeed()
		case '\b':
			s.move(s.row, s.col-1)
		default:
			if r < 32 {
				continue
			}
			// ConPTY may stream rows back-to-back, including their trailing
			// spaces. At the right margin only the next printable character
			// wraps. SGR and chunk boundaries must not cancel pending wrap.
			if s.wrapNext {
				s.lineFeed()
				s.col = 0
			}
			s.cells[s.row][s.col] = r
			w := width.LookupRune(r).Kind()
			if (w == width.EastAsianWide || w == width.EastAsianFullwidth || r >= 0x1f300) && s.col < 109 {
				s.col++
				s.cells[s.row][s.col] = -1
			}
			if s.col == len(s.cells[0])-1 {
				s.wrapNext = !s.noWrap
			} else {
				s.col++
			}
		}
	}
	if len(source) < 8192 {
		s.pending = source
	} else {
		s.pending = ""
	}
	return
}
