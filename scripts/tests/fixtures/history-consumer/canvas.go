//go:build history_canvas

package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/history"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/historyhost"
)

type launcher struct {
	owner   *client.Client
	entries historyhost.Entries
	read    history.ReadPage
	window  *mygo.Window
	active  *canvas
	held    func() history.ReadOutcome
	message string
	changed *ui.Signal[uint64]
}

type canvas struct {
	app          *launcher
	window       *mygo.Window
	stream       *historyhost.EventStream
	presentation context.Context
	retire       context.CancelFunc
	history      history.Controller
	query        *ui.Signal[string]
	notice       string
	changed      *ui.Signal[uint64]
}

func invalidate(changed *ui.Signal[uint64]) {
	changed.Update(func(revision uint64) uint64 { return revision + 1 })
}

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	owner, err := client.OpenDesktop(ctx, os.Getenv("DZC_HISTORY_FIXTURE_VERSION"), false)
	if err != nil {
		log.Fatal(err)
	}
	defer owner.Close()
	app := &launcher{
		owner: owner, entries: historyhost.NewEntries(owner), read: historyhost.NewReader(owner),
		changed: ui.NewSignal(uint64(0)),
	}
	mygo.App.WhenReady(func() {
		app.window = mygo.NewWindow(mygo.WindowOptions{
			Title: "History fixture launcher", X: 20, Y: 40, Width: 295, Height: 200, Content: ui.View(app.draw),
		})
		app.window.OnClosed(mygo.App.Quit)
		app.open()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func (a *launcher) draw() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(12), s.Gap(9)).Children(func() {
		ui.Button("Open history").Disabled(func() bool {
			a.changed.Get()
			return a.active != nil
		}).OnClick(a.open)
		ui.Button("Deliver retired read").Disabled(func() bool {
			a.changed.Get()
			return a.active == nil || a.held == nil
		}).OnClick(func() {
			deliver := a.held
			a.held = nil
			if deliver() == history.ReadSuperseded {
				a.message = "Retired read rejected"
			} else {
				a.message = "Retired read was applied"
			}
			invalidate(a.changed)
		})
		ui.Text(func() string {
			a.changed.Get()
			return a.message
		})
		ui.Button("Exit fixture").OnClick(mygo.App.Quit)
	})
}

func (a *launcher) open() {
	page := &canvas{
		app: a, stream: historyhost.NewEventStream(a.owner.DesktopConnection, nil, nil),
		query: ui.NewSignal(""), changed: ui.NewSignal(uint64(0)),
	}
	a.active = page
	invalidate(a.changed)
	page.window = mygo.NewWindow(mygo.WindowOptions{
		Title: "Self-drawn history fixture", X: 330, Y: 55, Width: 660, Height: 465, Content: ui.View(page.draw),
	})
	page.window.OnClosed(func() {
		page.retire()
		page.history.Retire()
		a.active = nil
		invalidate(a.changed)
		go page.stream.Close()
	})
	page.authorize()
}

func (p *canvas) post(presentation context.Context, apply func()) {
	mygo.RunOnMain(func() {
		if presentation.Err() == nil && p.presentation == presentation {
			apply()
			invalidate(p.changed)
		}
	})
}

func (p *canvas) authorize() {
	if p.retire != nil {
		p.retire()
	}
	p.history.Retire()
	p.history.StartLoading()
	p.notice = ""
	invalidate(p.changed)
	presentation, cancel := context.WithCancel(context.Background())
	p.presentation, p.retire = presentation, cancel
	go func() {
		ctx, stop := context.WithTimeout(presentation, 4*time.Second)
		defer stop()
		state, err := p.app.entries.State(ctx)
		p.post(presentation, func() {
			if err != nil {
				p.history.Retire()
				p.notice = "Could not authorize history"
				return
			}
			p.history.Reset(state, history.Filter{Query: strings.TrimSpace(p.query.Peek())})
			p.load(false)
			go p.observe(presentation, state.EventSequence)
		})
	}()
}

func (p *canvas) observe(presentation context.Context, cursor uint64) {
	err := historyhost.Watch(presentation, cursor, p.stream.Read, func(events protocol.EventsResult) {
		p.post(presentation, func() {
			update := p.history.ApplyEvents(events)
			switch {
			case update.SessionChanged:
				p.authorize()
			case update.HistoryChanged && p.history.RefreshAfterEvent(false):
				p.load(false)
			}
		})
	})
	if err != nil {
		p.post(presentation, func() {
			p.history.Retire()
			p.notice = "History connection unavailable"
		})
	}
}

func (p *canvas) load(hold bool) {
	presentation := p.presentation
	ctx, request, active := p.history.BeginRead(presentation, false)
	if !active {
		return
	}
	p.notice = ""
	invalidate(p.changed)
	go func() {
		page, err := history.ReadRange(ctx, request, p.app.read)
		p.post(presentation, func() {
			if hold && err == nil {
				p.app.held = func() history.ReadOutcome {
					return p.history.Finish(request, page, nil, false)
				}
				p.notice = "Read held for delivery"
				invalidate(p.app.changed)
				return
			}
			p.history.Finish(request, page, err, false)
		})
	}()
}

func (p *canvas) edit(composing bool) {
	query := p.query.Peek()
	switch p.history.ChangeFilter(history.Filter{Query: strings.TrimSpace(query)}, query, composing, false) {
	case history.FilterReadNow:
		p.load(false)
	case history.FilterDebounce:
		presentation := p.presentation
		p.history.DebounceSearch(func(fn func()) { p.post(presentation, fn) }, func() { p.load(false) })
	}
}

func (p *canvas) act(action history.RowAction) {
	ref := p.history.Reference(p.history.SelectedID(), p.history.Generation())
	request, active := p.history.BeginAction(ref, action, history.ActionOptions{})
	if !active {
		return
	}
	presentation := p.presentation
	go func() {
		outcome, err := history.ExecuteAction(presentation, request, p.app.entries.Ports())
		p.post(presentation, func() {
			if !p.history.EndAction(request) {
				return
			}
			switch {
			case err != nil:
				p.notice = "History action failed"
			case outcome == history.ActionCopied:
				p.notice = "Entry copied"
			default:
				p.notice = "Entry updated"
			}
		})
	}()
}

func (p *canvas) draw() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(14), s.Gap(7)).Children(func() {
		field := ui.TextInput(p.query)
		field.Key("search").Label("Search history").Style(s.Width(s.Fill))
		field.OnChange(func() { p.edit(field.Composing()) })
		ui.Row().Style(s.Gap(6)).Children(func() {
			ui.Button("Load older entries").Disabled(func() bool {
				p.changed.Get()
				return !p.history.HasMore() || p.history.Reading()
			}).OnClick(func() { p.load(false) })
			ui.Button("Last row").Disabled(func() bool {
				p.changed.Get()
				return p.history.Count() == 0
			}).OnClick(func() {
				p.history.SelectIndex(p.history.Count() - 1)
				invalidate(p.changed)
			})
			noSelection := func() bool {
				p.changed.Get()
				return p.history.SelectedID() == 0
			}
			ui.Button("Copy selected").Disabled(noSelection).OnClick(func() { p.act(history.Copy) })
			ui.Button("Pin selected").Disabled(noSelection).OnClick(func() { p.act(history.TogglePin) })
		})
		ui.Column().Key("painted history").Style(s.Width(s.Fill), s.Grow(1), s.Gap(3)).Children(func() {
			ui.Dynamic(p.drawRows)
		})
		ui.Text(p.status).Label(p.status)
		ui.Row().Style(s.Gap(6)).Children(func() {
			ui.Button("Reload history").OnClick(p.authorize)
			ui.Button("Hold next read").Disabled(func() bool {
				p.changed.Get()
				p.app.changed.Get()
				return p.history.Reading() || p.history.Count() == 0 || p.app.held != nil
			}).OnClick(func() { p.load(true) })
			ui.Button("Close history").OnClick(func() { p.window.Close() })
		})
	})
}

func (p *canvas) status() string {
	p.changed.Get()
	switch {
	case p.notice != "":
		return p.notice
	case p.history.Reading():
		return "Loading history"
	case p.history.Failed():
		return "Could not read history"
	case p.history.Count() == 0:
		return "No history entries"
	default:
		return fmt.Sprintf("Loaded %d entries", p.history.Count())
	}
}

func (p *canvas) drawRows() {
	p.changed.Get()
	const visible = 8
	first := max(0, p.history.SelectedIndex()-visible+1)
	for i := first; i < min(p.history.Count(), first+visible); i++ {
		row := p.history.Row(i)
		label := row.Preview
		if row.IsPinned {
			label = "Pinned · " + label
		}
		selected := i == p.history.SelectedIndex()
		background, foreground := s.RGB(227, 235, 244), s.RGB(23, 42, 61)
		if selected {
			background, foreground = s.RGB(42, 86, 145), s.RGB(255, 255, 255)
		}
		ui.ButtonBase().Key(strconv.FormatInt(row.Id, 10)).Label(label).AccessSelected(selected).
			Style(s.Width(s.Fill), s.Height(30), s.Padding(0, 12), s.Align(s.Center)).
			Draw(func(painter *ui.Painter, rect ui.Rect) {
				painter.Fill(rect, background, 5)
			}).Children(func() {
			ui.Text(label).Style(s.FontSize(14), s.TextColor(foreground)).PassThrough(true)
		}).OnClick(func() {
			p.history.SelectIndex(i)
			invalidate(p.changed)
		})
	}
}
