package quickpaste

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/control"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/buildinfo"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/model"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/windowappearance"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
)

type outgoing struct {
	message protocol.SurfaceControlMessage
	done    chan error
}

// Panel state is touched only by MyGo's main thread. Network and private-pipe
// goroutines deliver results through Window.Update with the original tickets.
type Panel struct {
	local           *desktopPresenter
	window          *mygo.Window
	model           model.Model
	init            *protocol.SurfaceInitialize
	initializing    bool
	stopping        bool
	locale          string
	mode            string
	opacity         float64
	appearance      *theme.Appearance
	baseTheme       string
	kit             uikit.Kit
	search          string
	ringLayout      bool
	ringDock        string
	ringKind        string
	ringSlots       int
	ringFullSlots   *int64
	ringHalfSlots   *int64
	ringMove        *time.Timer
	ringMoveEpoch   uint64
	ringGripHovered bool
	ringDragBlur    bool
	ringPress       *[2]float32
	ringExpanded    *mygo.Rectangle
	ringLeave       *time.Timer
	list            *ui.ListState
	prefetch        pagePrefetch
	viewRows        *model.View
	pointerKnown    bool
	pointerX        float32
	pointerY        float32
	out             chan outgoing
	sequence        uint64
	requests        map[string]bool
	displays        map[string]bool
	initCancel      context.CancelFunc
	displayCancel   context.CancelFunc
	queryCancel     context.CancelFunc
	debounce        *time.Timer
	debounceUntil   time.Time
	actionDeadline  *time.Timer
	diagnostics     atomic.Uint32
}

func (p *Panel) diagnosticAllowed() bool {
	for {
		count := p.diagnostics.Load()
		if count >= 64 {
			return false
		}
		if p.diagnostics.CompareAndSwap(count, count+1) {
			return true
		}
	}
}

func (p *Panel) diagnosticRecord(fields map[string]any) {
	if !p.diagnosticAllowed() {
		return
	}
	data, err := json.Marshal(fields)
	if err != nil || len(data)+len("[surface-input] \n") > 512 {
		return
	}
	_, _ = os.Stderr.Write(append(append([]byte("[surface-input] "), data...), '\n'))
}

func (p *Panel) diagnosticStage(stage string) {
	p.diagnosticRecord(map[string]any{"stage": stage})
}

// Read model fields only on the UI thread; the writer records fixed stages.
func (p *Panel) diagnosticGate(stage string) {
	if p.model.Selected < -1 || p.model.Selected > model.MaxVisibleEntries || len(p.model.Entries) > model.MaxVisibleEntries {
		return
	}
	p.diagnosticRecord(map[string]any{"stage": stage, "visible": p.model.Visible,
		"input_current": p.search == p.model.RawQuery, "query_current": p.model.RawQuery == p.model.AppliedQuery,
		"loading": p.model.Loading, "composing": p.model.Composing, "pending": p.model.PendingAction != "",
		"selected": p.model.Selected, "count": len(p.model.Entries), "selectable": p.model.CanSelect()})
}

func Run() error {
	if !buildinfo.Valid() {
		return fmt.Errorf("surface build identity is unavailable")
	}
	p := &Panel{out: make(chan outgoing, 16), requests: make(map[string]bool), displays: make(map[string]bool), mode: "light", locale: "en", opacity: 1}
	mygo.App.WhenReady(func() {
		p.window = mygo.NewWindow(mygo.WindowOptions{Title: "DezirClip", Width: 560, Height: 440, Hidden: true, Panel: true, Frameless: true, Transparent: true, DisableResize: true, Content: ui.View(p.view)})
		p.window.OnClose(func(e *mygo.CloseEvent) {
			if p.stopping {
				return
			}
			e.PreventDefault()
			p.dismiss("cancel")
		})
		p.window.OnBlur(func() {
			if p.model.Visible && p.ringExpanded == nil && !p.keepRingDuringDrag(p.window) {
				p.dismiss("blur")
			}
		})
		window := p.window
		window.OnMove(func() { p.scheduleRingDock(window) })
		go p.writeLoop()
		go p.readLoop()
	})
	mygo.App.OnBeforeQuit(func(_ *mygo.QuitEvent) { p.stopLocal() })
	mygo.App.OnWindowAllClosed(func() {})
	return mygo.App.Run()
}

func (p *Panel) readLoop() {
	for {
		message, err := control.Read(os.Stdin, control.ParentToChild)
		if err != nil {
			p.window.Update(func() { p.stopLocal(); mygo.App.Quit() })
			return
		}
		p.window.Update(func() { p.receive(message) })
	}
}

func (p *Panel) writeLoop() {
	for next := range p.out {
		paste := next.message.Type == protocol.SurfaceControlTypePaste
		if paste {
			p.diagnosticStage("write_begin")
		}
		err := control.Write(os.Stdout, next.message, control.ChildToParent)
		if paste {
			if err == nil {
				p.diagnosticStage("write_done")
			} else {
				p.diagnosticStage("write_failed")
			}
		}
		next.done <- err
		if err != nil {
			p.window.Update(func() { p.stopLocal(); mygo.App.Quit() })
			return
		}
	}
}

func (p *Panel) send(id string, kind protocol.SurfaceControlType, payload any, after func()) {
	message, err := control.Message(id, kind, payload)
	if err != nil {
		p.stopLocal()
		mygo.App.Quit()
		return
	}
	next := outgoing{message, make(chan error, 1)}
	select {
	case p.out <- next:
	default:
		p.stopLocal()
		mygo.App.Quit()
		return
	}
	go func() {
		select {
		case err := <-next.done:
			if err == nil && after == nil {
				return
			}
			p.window.Update(func() {
				if err != nil {
					p.stopLocal()
					mygo.App.Quit()
				} else if after != nil {
					after()
				}
			})
		case <-time.After(5 * time.Second):
			p.window.Update(func() { p.stopLocal(); mygo.App.Quit() })
		}
	}()
}

func (p *Panel) nextID() string { p.sequence++; return "surface-" + strconv.FormatUint(p.sequence, 10) }

func (p *Panel) revokeView() {
	p.viewRows.Revoke()
	p.viewRows = nil
}

func (p *Panel) resetList() {
	p.revokeView()
	p.pointerKnown = false
	// MyGo's previous render tree retains the old ListState's frame pointer.
	// Replacing the instance leaves that frame valid until MyGo replaces it.
	p.list = &ui.ListState{}
}

func (p *Panel) fail(id, code string) {
	if p.local != nil {
		p.releaseDesktopDisplay()
		return
	}
	p.hideLocal()
	session := ""
	if p.init != nil {
		session = p.init.SurfaceSessionId
	}
	p.send(id, protocol.SurfaceControlTypeFailed, protocol.SurfaceFailed{SurfaceSessionId: session, ErrorCode: code}, nil)
}

func decode(raw json.RawMessage, schema string, value any) bool {
	return protocol.Decode(schema, raw, value) == nil
}

func (p *Panel) receive(message protocol.SurfaceControlMessage) {
	if p.stopping {
		return
	}
	if p.requests[message.RequestId] || len(p.requests) >= 4096 {
		p.stopLocal()
		mygo.App.Quit()
		return
	}
	p.requests[message.RequestId] = true
	switch message.Type {
	case protocol.SurfaceControlTypeInitialize:
		var init protocol.SurfaceInitialize
		if p.init != nil || p.initializing || !decode(message.Payload, "SurfaceInitialize", &init) || !control.SameBuild(init.Build, buildinfo.Identity()) {
			p.fail(message.RequestId, "initialize_rejected")
			return
		}
		p.initializing = true
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		p.initCancel = cancel
		go func() {
			host, err := client.DialSurface(ctx, init.Endpoint, init.Grant, buildinfo.Identity())
			var state protocol.RuntimeState
			if err == nil {
				state = host.Hello().State
				host.Close()
			}
			cancel()
			p.window.Update(func() {
				if p.stopping {
					return
				}
				p.initializing = false
				if err != nil || !model.SameIdentity(init.State, state) || state.EventSequence < init.State.EventSequence {
					p.fail(message.RequestId, "host_handshake_rejected")
					return
				}
				p.init = &init
				p.init.State = state
				p.applyDisplayTheme(init.Locale, init.Theme)
				mygo.App.SetLocale(model.NativeLocale(init.Locale))
				p.send(message.RequestId, protocol.SurfaceControlTypeReady, protocol.SurfaceReady{SurfaceSessionId: init.SurfaceSessionId, Build: buildinfo.Identity(), State: state}, nil)
			})
		}()
	case protocol.SurfaceControlTypeShow:
		var show protocol.SurfaceShow
		if p.init == nil || !decode(message.Payload, "SurfaceShow", &show) || show.SurfaceSessionId != p.init.SurfaceSessionId || p.displays[show.DisplayRequestId] || len(p.displays) >= 4096 {
			p.fail(message.RequestId, "show_rejected")
			return
		}
		bounds, valid := model.LogicalBounds(show.Rect, show.Scale)
		if !valid || show.State.ServiceInstanceId != p.init.State.ServiceInstanceId || show.State.PrivacyEpoch != p.init.State.PrivacyEpoch {
			p.fail(message.RequestId, "state_changed")
			return
		}
		if !p.hideLocal() {
			p.stopping = true
			mygo.App.Quit()
			return
		}
		p.displays[show.DisplayRequestId] = true
		p.resetList()
		ring := show.Layout != nil && *show.Layout == "ring"
		ringChanged := ring != p.ringLayout
		p.ringLayout = ring
		p.ringKind, p.ringDock = "", ""
		if show.Dock != nil {
			p.ringDock = *show.Dock
		}
		p.ringFullSlots, p.ringHalfSlots = show.FullEntrySlots, show.HalfEntrySlots
		if p.ringDock == "" && p.ringFullSlots == nil {
			p.ringFullSlots = show.EntrySlots
		}
		if p.ringDock != "" && p.ringHalfSlots == nil {
			p.ringHalfSlots = show.EntrySlots
		}
		p.setRingSlots()
		p.model.Show(show.SurfaceSessionId, show.DisplayRequestId, show.State)
		p.model.ShowNotice = show.Notice != nil && *show.Notice == "paste_unavailable"
		p.search = ""
		p.applyDisplayTheme(show.Locale, show.Theme)
		if ringChanged {
			p.applyMaterial()
		}
		mygo.App.SetLocale(model.NativeLocale(show.Locale))
		ctx, cancel := context.WithCancel(context.Background())
		p.displayCancel = cancel
		endpoint, grant := p.init.Endpoint, p.init.Grant
		go p.connectDisplay(ctx, show, bounds, message.RequestId, endpoint, grant)
	case protocol.SurfaceControlTypeHide:
		var hide protocol.SurfaceHide
		if p.init == nil || !decode(message.Payload, "SurfaceHide", &hide) || hide.SurfaceSessionId != p.init.SurfaceSessionId {
			p.fail(message.RequestId, "hide_rejected")
			return
		}
		// A late hide ACK must never hide a newer activation.
		if hide.DisplayRequestId == p.model.Display {
			if !p.hideLocal() {
				p.stopping = true
				mygo.App.Quit()
				return
			}
		}
		p.send(message.RequestId, protocol.SurfaceControlTypeHidden, protocol.SurfaceHidden{SurfaceSessionId: hide.SurfaceSessionId, DisplayRequestId: hide.DisplayRequestId}, nil)
	case protocol.SurfaceControlTypePasteResult:
		var result protocol.SurfacePasteResult
		if p.init == nil || !decode(message.Payload, "SurfacePasteResult", &result) || result.SurfaceSessionId != p.init.SurfaceSessionId {
			p.fail(message.RequestId, "action_result_rejected")
			return
		}
		if result.Performed {
			p.diagnosticStage("result_performed")
		} else {
			p.diagnosticStage("result_not_performed")
		}
		if result.DisplayRequestId == p.model.Display && result.ActionId == p.model.PendingAction {
			if p.actionDeadline != nil {
				p.actionDeadline.Stop()
			}
			if result.Performed {
				p.hideLocal()
			} else {
				p.revokeView()
				p.model.PendingAction = ""
				p.model.Error = p.word("paste_failed")
			}
		}
	case protocol.SurfaceControlTypeShutdown:
		var stop protocol.SurfaceShutdown
		if !decode(message.Payload, "SurfaceShutdown", &stop) || (p.init != nil && stop.SurfaceSessionId != p.init.SurfaceSessionId) {
			p.fail(message.RequestId, "shutdown_rejected")
			return
		}
		p.stopLocal()
		p.send(message.RequestId, protocol.SurfaceControlTypeStopped, protocol.SurfaceStopped{SurfaceSessionId: stop.SurfaceSessionId}, func() { mygo.App.Quit() })
	default:
		p.stopLocal()
		mygo.App.Quit()
	}
}

func (p *Panel) connectDisplay(ctx context.Context, show protocol.SurfaceShow, bounds model.Bounds, requestID, endpoint, grant string) {
	host, err := client.DialSurface(ctx, endpoint, grant, buildinfo.Identity())
	if err != nil {
		p.window.Update(func() {
			if p.model.Display == show.DisplayRequestId {
				p.fail(requestID, "host_unavailable")
			}
		})
		return
	}
	defer host.Close()
	state := host.Hello().State
	accepted := make(chan bool, 1)
	p.window.Update(func() {
		if ctx.Err() != nil || p.model.Display != show.DisplayRequestId {
			accepted <- false
			return
		}
		if !model.SameIdentity(state, show.State) || state.EventSequence < show.State.EventSequence {
			p.fail(requestID, "state_changed")
			accepted <- false
			return
		}
		p.model.State = state
		p.window.SetBounds(mygo.Rectangle{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: bounds.Height})
		p.window.Show()
		if !p.window.IsVisible() {
			p.fail(requestID, "show_failed")
			accepted <- false
			return
		}
		p.send(requestID, protocol.SurfaceControlTypeShown, protocol.SurfaceShown{SurfaceSessionId: show.SurfaceSessionId, DisplayRequestId: show.DisplayRequestId, State: state}, nil)
		p.query(0)
		accepted <- true
	})
	select {
	case ok := <-accepted:
		if !ok {
			return
		}
	case <-ctx.Done():
		return
	}
	p.watchDisplay(ctx, host, state, show.DisplayRequestId, p.window)
}

func (p *Panel) watchDisplay(ctx context.Context, host *client.Client, state protocol.RuntimeState, display string, window *mygo.Window) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			zero := uint16(0)
			var events protocol.EventsResult
			err := host.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeParams{AfterSequence: state.EventSequence, WaitMs: &zero}, "EventsResult", &events)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				window.Update(func() {
					if p.model.Display == display {
						p.fail(p.nextID(), "host_unavailable")
					}
				})
				return
			}
			previous := state
			nextState := events.State
			state = nextState
			window.Update(func() {
				if ctx.Err() != nil || p.model.Display != display {
					return
				}
				if events.ResyncRequired || nextState.ServiceInstanceId != previous.ServiceInstanceId || nextState.PrivacyEpoch != previous.PrivacyEpoch || nextState.HistoryRevision < previous.HistoryRevision || nextState.EventSequence < previous.EventSequence {
					p.fail(p.nextID(), "resync_required")
					return
				}
				if nextState.HistoryRevision != p.model.State.HistoryRevision {
					p.cancelQuery()
					p.resetList()
					p.model.State = nextState
					p.model.Begin(0)
					if !p.model.Composing {
						p.scheduleQuery()
					}
				}
			})
		}
	}
}

func (p *Panel) cancelQuery() {
	if p.queryCancel != nil {
		p.queryCancel()
		p.queryCancel = nil
	}
	if p.debounce != nil {
		p.debounce.Stop()
		p.debounce = nil
	}
}

func (p *Panel) query(offset uint32) {
	if !p.model.Visible || p.model.Composing || (p.init == nil && p.local == nil) {
		return
	}
	p.cancelQuery()
	p.revokeView()
	ticket := p.model.Begin(offset)
	if offset == 0 {
		p.resetList()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	p.queryCancel = cancel
	window := p.window
	var connect func(context.Context) (*client.Client, error)
	if p.local != nil {
		connect = p.local.owner.DesktopConnection
	} else {
		endpoint, grant := p.init.Endpoint, p.init.Grant
		connect = func(ctx context.Context) (*client.Client, error) {
			return client.DialSurface(ctx, endpoint, grant, buildinfo.Identity())
		}
	}
	go func() {
		defer cancel()
		host, err := connect(ctx)
		var page protocol.SurfacePage
		if err == nil {
			defer host.Close()
			request := protocol.SurfacePageParams{ServiceInstanceId: ticket.State.ServiceInstanceId, ExpectedEpoch: ticket.State.PrivacyEpoch, ExpectedHistoryRevision: ticket.State.HistoryRevision, Limit: model.PageSize, Offset: offset}
			if ticket.Query != "" {
				query := ticket.Query
				mode := protocol.SearchModeFuzzy
				request.Query = &query
				request.Mode = &mode
			}
			page, err = host.SurfacePage(ctx, request)
			if err == nil && p.local != nil {
				err = enrichDesktopPage(ctx, host, request, &page)
			}
		}
		cancelled := ctx.Err() == context.Canceled
		window.Update(func() {
			if !p.model.Current(ticket) || cancelled {
				return
			}
			if err != nil {
				p.resetList()
				p.model.Fail(ticket, p.word("read_failed"))
				return
			}
			p.revokeView()
			if !p.model.Apply(ticket, page) {
				p.fail(p.nextID(), "state_changed")
			}
		})
	}()
}

func (p *Panel) edit(query string, composing bool) {
	if p.model.RawQuery == query && p.model.Composing == composing {
		return
	}
	p.resetList()
	if !p.model.Edit(query, composing) {
		return
	}
	p.cancelQuery()
	p.debounceUntil = time.Now().Add(300 * time.Millisecond)
	if composing {
		return
	}
	p.scheduleQuery()
}

func (p *Panel) scheduleQuery() {
	if !p.model.Visible || p.model.Composing {
		return
	}
	remaining := time.Until(p.debounceUntil)
	if remaining <= 0 {
		p.query(0)
		return
	}
	p.revokeView()
	ticket := p.model.Begin(0)
	window := p.window
	p.debounce = time.AfterFunc(remaining, func() {
		window.Update(func() {
			if p.model.Current(ticket) && !p.model.Composing {
				p.query(0)
			}
		})
	})
}

func (p *Panel) paste(view *model.View) {
	p.diagnosticGate("attempt")
	// Read the current native input binding, not a value captured by an old frame.
	if p.search != p.model.RawQuery {
		p.diagnosticGate("input_changed")
		p.edit(p.search, p.model.Composing)
		return
	}
	entryID, selectable := view.SelectedID(&p.model)
	if !selectable {
		p.diagnosticGate("selection_unavailable")
		return
	}
	action := p.nextID()
	p.revokeView()
	p.model.PendingAction = action
	if p.local != nil {
		p.finishDesktopDisplay(entryID, true)
		return
	}
	p.diagnosticStage("dispatch_requested")
	p.send(action, protocol.SurfaceControlTypePaste, protocol.SurfacePaste{SurfaceSessionId: p.model.Session, DisplayRequestId: p.model.Display, ActionId: action, EntryId: entryID, State: p.model.State}, nil)
	display := p.model.Display
	p.actionDeadline = time.AfterFunc(5*time.Second, func() {
		p.window.Update(func() {
			if p.model.Display == display && p.model.PendingAction == action {
				p.fail(p.nextID(), "action_timeout")
			}
		})
	})
}

func (p *Panel) dismiss(reason string) {
	if p.local != nil && p.local.unavailable {
		p.releaseDesktopDisplay()
		return
	}
	if !p.model.Visible {
		return
	}
	if p.local != nil {
		if p.model.PendingAction == "" {
			p.model.PendingAction = p.nextID()
			p.finishDesktopDisplay(0, reason == "cancel")
		}
		return
	}
	message := protocol.SurfaceDismiss{SurfaceSessionId: p.model.Session, DisplayRequestId: p.model.Display, Reason: reason}
	if !p.hideLocal() {
		p.stopping = true
		mygo.App.Quit()
		return
	}
	p.send(p.nextID(), protocol.SurfaceControlTypeDismiss, message, nil)
}

func (p *Panel) hideLocal() bool {
	if p.displayCancel != nil {
		p.displayCancel()
		p.displayCancel = nil
	}
	p.cancelQuery()
	p.debounceUntil = time.Time{}
	if p.actionDeadline != nil {
		p.actionDeadline.Stop()
		p.actionDeadline = nil
	}
	p.resetList()
	p.ringGripHovered, p.ringDragBlur = false, false
	p.ringPress = nil
	p.cancelRingTuck()
	p.ringExpanded = nil
	p.model.Clear()
	p.search = ""
	if p.window != nil {
		p.window.Hide()
		return !p.window.IsVisible()
	}
	return true
}

func (p *Panel) stopLocal() {
	p.stopping = true
	if p.initCancel != nil {
		p.initCancel()
	}
	p.hideLocal()
	if p.init != nil {
		p.init.Grant = ""
		p.init.Endpoint = ""
	}
}

func (p *Panel) word(key string) string {
	zh := strings.HasPrefix(p.locale, "zh")
	traditional := p.locale == "zh-TW" || p.locale == "zh-Hant" || p.locale == "tw"
	words := map[string][3]string{
		"search": {"Search…", "搜索…", "搜尋…"}, "empty": {"No results", "没有匹配记录", "沒有相符記錄"},
		"image":     {"[Image Content]", "[图片内容]", "[圖片內容]"},
		"rich_text": {"[Rich Text]", "[富文本]", "[富文字]"},
		"link":      {"[Link]", "[链接]", "[連結]"},
		"loading":   {"Loading…", "正在加载…", "正在載入…"}, "hidden": {"Protected record", "受保护记录", "受保護記錄"},
		"read_failed":    {"Could not read history. Retry.", "读取失败，请重试。", "讀取失敗，請重試。"},
		"paste_failed":   {"Paste failed. Select again to retry.", "粘贴失败，请重新选择。", "貼上失敗，請重新選擇。"},
		"manual_paste":   {"Select an item to copy it, then paste in the target app.", "选择即复制，随后可在目标应用粘贴。", "選取即複製，之後可在目標應用程式貼上。"},
		"copy_notice":    {"The previous copy could not be confirmed. Select an item to copy it again.", "上次复制未确认，请选择要重新复制的条目。", "上次複製未確認，請選取要重新複製的項目。"},
		"paste_notice":   {"Previous paste could not be confirmed. Check the target content before selecting again.", "上次粘贴无法确认，请先检查目标内容后重新选择。", "上次貼上無法確認，請先檢查目標內容後重新選擇。"},
		"retry":          {"Retry", "重试", "重試"},
		"unavailable":    {"Quick Paste is unavailable right now. Try again shortly.", "暂时无法打开快速粘贴，请稍后重试。", "暫時無法開啟快速貼上，請稍後重試。"},
		"close":          {"Close", "关闭", "關閉"},
		"hint":           {"↑ ↓ Select   Enter Paste   Esc Close", "↑ ↓ 选择   Enter 粘贴   Esc 关闭", "↑ ↓ 選擇   Enter 貼上   Esc 關閉"},
		"copy_hint":      {"↑ ↓ Select   Enter Copy   Esc Close", "↑ ↓ 选择   Enter 复制   Esc 关闭", "↑ ↓ 選擇   Enter 複製   Esc 關閉"},
		"kind_all":       {"All", "全部", "全部"},
		"kind_text":      {"Text", "文本", "文字"},
		"kind_image":     {"Image", "图片", "圖片"},
		"kind_file":      {"File", "文件", "檔案"},
		"kind_url":       {"Link", "链接", "連結"},
		"kind_code":      {"Code", "代码", "程式碼"},
		"kind_video":     {"Video", "视频", "影片"},
		"kind_rich_text": {"Rich text", "富文本", "富文字"},
	}
	index := 0
	if zh || p.locale == "tw" {
		index = 1
	}
	if traditional {
		index = 2
	}
	return words[key][index]
}

func (p *Panel) applyDisplayTheme(locale string, display protocol.SurfaceTheme) {
	base := ""
	if display.Name != nil {
		base = *display.Name
	}
	preset := presets.Select(base, display.Mode)
	tokens := preset.Tokens()
	if tint := preset.SurfaceTint(); tint != "" {
		tokens.Background = tint
	}
	p.SetAppearance(theme.Appearance{Mode: display.Mode, Locale: locale, Opacity: display.Opacity, Tokens: tokens}, preset.Kit(), base)
}

func (p *Panel) applyMaterial() {
	base := p.baseTheme
	if p.ringLayout {
		base = ""
	}
	p.window.SetHasShadow(!p.ringLayout)
	if err := windowappearance.Apply(p.window, base, p.mode, false); err != nil {
		log.Printf("quick paste material: %v", err)
	}
	if err := windowappearance.SetRingFrame(p.window, p.ringLayout); err != nil {
		log.Printf("quick paste frame: %v", err)
	}
}

func (p *Panel) view(c *ui.Context) {
	tokens := theme.Select(p.mode)
	kit := uikit.Kit{Mode: p.mode}
	if p.appearance != nil {
		tokens = p.appearance.Tokens
		kit = p.kit
	}
	t := ui.LightTheme()
	if p.mode == "dark" {
		t = ui.DarkTheme()
	}
	theme.Apply(t, tokens)
	background := t.Background.Alpha(float32(p.opacity))
	t.Inverse, t.InverseText = t.Text, background
	t.Inverse.A, t.InverseText.A = 255, 255
	t.Background = background.Alpha(0)
	c.SetTheme(t)
	if p.local != nil && p.local.unavailable {
		kit.QuickPastePanel(c, background).Padding(float32(tokens.Padding)).Gap(12).Center().Children(func() {
			ui.Text(c, p.word("unavailable")).Wrap()
			if kit.Button(c, uikit.ButtonOptions{Label: p.word("close")}).Clicked() {
				p.dismiss("cancel")
			}
		})
		c.OnShortcut(0, ui.KeyEscape, func() { p.dismiss("cancel") })
		return
	}
	if !p.model.Visible {
		return
	}
	display := p.model.Display
	if p.ringLayout {
		p.revokeView()
		if p.ringExpanded != nil {
			p.drawRingEdgeToggle(c, ui.Rect{}, background, true)
			c.OnShortcut(0, ui.KeyEscape, func() { p.dismiss("cancel") })
			return
		}
		rows := p.model.CaptureView(p.word("hidden"))
		p.viewRows = rows
		layer := ui.Box(c.Key("rings-" + display)).Fill()
		x, y, over := layer.PointerPosition()
		moved := over && (!p.pointerKnown || p.pointerX != x || p.pointerY != y)
		if over {
			p.cancelRingTuck()
		} else if p.pointerKnown {
			p.scheduleRingTuck()
		}
		p.pointerKnown, p.pointerX, p.pointerY = over, x, y
		background.A = uint8(0.82*255 + 0.18*float64(background.A) + .5)
		layer.Children(func() {
			p.drawRings(c, kit, background, rows, moved)
			p.drawRingGrip(c, layer.Bounds(), background)
			if p.ringDock != "" {
				p.drawRingEdgeToggle(c, layer.Bounds(), background, false)
			}
		})
		p.bindRingKeys(c, display, rows)
		return
	}
	var rows *model.View
	panel := kit.QuickPastePanel(c.Key("display-"+display), background)
	x, y, over := panel.PointerPosition()
	pointerMoved := over && (!p.pointerKnown || p.pointerX != x || p.pointerY != y)
	p.pointerKnown, p.pointerX, p.pointerY = over, x, y
	panel.Children(func() {
		input := kit.QuickPasteSearch(c.Key("query-"+display), &p.search, p.word("search")).AutoFocus()
		input.OnTextKey(func(key ui.TextKey) bool {
			if key.Key == ui.KeyEnter {
				p.diagnosticRecord(map[string]any{"stage": "enter_gate", "visible": p.model.Visible,
					"same_display": p.model.Display == display, "modifiers_clear": key.Mods == 0, "native_text_current": key.Text() == p.search})
			}
			if !p.model.Visible || p.model.Display != display {
				return true
			}
			if key.Mods != 0 {
				return false
			}
			switch key.Key {
			case ui.KeyEscape:
				p.dismiss("cancel")
				return true
			case ui.KeyDown:
				if _, selectable := rows.SelectedID(&p.model); selectable {
					p.model.Move(1)
					p.list.ScrollTo(p.model.Selected, ui.Center)
				}
				return true
			case ui.KeyUp:
				if _, selectable := rows.SelectedID(&p.model); selectable {
					p.model.Move(-1)
					p.list.ScrollTo(p.model.Selected, ui.Center)
				}
				return true
			case ui.KeyEnter:
				if key.Text() == p.search {
					p.paste(rows)
				}
				return true
			}
			return false
		})
		p.edit(p.search, input.Composing())
		p.revokeView()
		rows = p.model.CaptureView(p.word("hidden"))
		p.viewRows = rows
		if p.list == nil {
			p.list = &ui.ListState{}
		}
		copyOnly := platform.NativeWayland()
		notice, hint := "", "hint"
		if copyOnly {
			notice, hint = "manual_paste", "copy_hint"
			if p.model.ShowNotice {
				notice = "copy_notice"
			}
		} else if p.model.ShowNotice {
			notice = "paste_notice"
		}
		if notice != "" {
			ui.Text(c, p.word(notice)).TextColor(t.Text).Padding(6).Border(1, t.Border).Radius(float32(tokens.Radius))
		}
		c.OnShortcut(0, ui.KeyEscape, func() {
			if p.model.Display == display {
				p.dismiss("cancel")
			}
		})
		p.list.Selected = &p.model.Selected
		p.list.Key = func(i int) any {
			if row, current := rows.Row(&p.model, i); current {
				return row.ID
			}
			return struct{ Index int }{i}
		}
		p.list.Label = func(i int) string {
			row, _ := rows.Row(&p.model, i)
			return row.Text
		}
		listTheme := *t
		listTheme.Accent, listTheme.AccentText, listTheme.SurfaceHover = ui.Color{}, t.Text, ui.Color{}
		c.SetTheme(&listTheme)
		clickedRow := -1
		list := ui.List(c.Key("entries-"+display), p.list, rows.Len(&p.model), func(i int) {
			row, current := rows.Row(&p.model, i)
			if !current {
				return
			}
			label := row.Text
			if strings.HasPrefix(label, "[") && strings.HasSuffix(label, "]") {
				switch label {
				case "[image]":
					label = p.word("image")
				case "[rich_text]":
					label = p.word("rich_text")
				case "[url]", "[link]":
					label = p.word("link")
				}
			}
			cell := kit.QuickPasteRow(c, label, row.SourceApp, p.model.Selected == i).Role(ui.RoleButton).Label(label).Description(row.SourceApp)
			if _, _, over := cell.PointerPosition(); over {
				if p.model.CanSelect() && pointerMoved && p.model.Selected != i {
					p.model.Selected = i
					c.Invalidate()
				}
			}
			if cell.Clicked() && cell.ClickModifiers() == 0 {
				clickedRow = i
			}
		}).Grow(1).Disabled(p.model.Loading || p.model.PendingAction != "").Children(func() {
			if rows.Len(&p.model) == 0 {
				label := p.word("empty")
				if p.model.Loading {
					label = p.word("loading")
				}
				ui.Text(c, label).TextColor(t.TextMuted).Padding(12)
			}
		})
		c.SetTheme(t)
		// Commit after all rows build: paste revokes this frame's metadata.
		// A click on the already selected row also submits, exactly once on release.
		if clickedRow >= 0 {
			p.model.Selected = clickedRow
			p.paste(rows)
		} else if list.Submitted() {
			p.paste(rows)
		}
		if p.model.Error != "" {
			ui.Text(c, p.model.Error).TextColor(t.Danger)
			if kit.Button(c, uikit.ButtonOptions{Label: p.word("retry")}).Clicked() {
				p.query(0)
			}
		}
		_, last := p.list.Visible()
		if p.window != nil {
			p.prefetch.nearEnd(&p.model, last, p.window.Update, p.query)
		}
		if p.model.Loading && len(p.model.Entries) > 0 {
			ui.Text(c, p.word("loading")).FontSize(float32(tokens.FontSize - 2)).TextColor(t.TextMuted)
		}
		ui.Text(c, p.word(hint)).FontSize(float32(tokens.FontSize - 2)).TextColor(t.TextMuted)
	})
}
