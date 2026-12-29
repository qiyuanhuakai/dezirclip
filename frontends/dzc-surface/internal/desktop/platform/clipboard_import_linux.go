package platform

import (
	"github.com/MoeForge/moego/base64"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

const passwordHintFormat = "x-kde-passwordManagerHint"

type clipboardImportWatch struct {
	widgetDisplay func(uintptr) uintptr
	clipboard     func(uintptr) uintptr
	connect       func(uintptr, string, uintptr, uintptr, uintptr, uint32) uintptr
	disconnect    func(uintptr, uintptr)
	changed       bool
	reading       bool
	handler       uintptr
}

var importWatch = sync.OnceValue(func() *clipboardImportWatch {
	gobject, err := purego.Dlopen("libgobject-2.0.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil
	}
	watch := new(clipboardImportWatch)
	if !bindNativeSymbols(gtk4Library(),
		nativeBinding{"gtk_widget_get_display", &watch.widgetDisplay},
		nativeBinding{"gdk_display_get_clipboard", &watch.clipboard},
	) || !bindNativeSymbols(gobject,
		nativeBinding{"g_signal_connect_data", &watch.connect},
		nativeBinding{"g_signal_handler_disconnect", &watch.disconnect},
	) {
		return nil
	}
	watch.handler = purego.NewCallback(func(_, _ uintptr) { watch.changed = true })
	return watch
})

// ReadForegroundClipboard runs on the UI thread and retains the owner-change
// fence across both format negotiation and the toolkit's native read.
func ReadForegroundClipboard(window *mygo.Window) ([]protocol.ClipboardRepresentation, error) {
	unavailable := errors.New("ClipboardForegroundUnavailable")
	if !NativeWayland() || !WindowFocused(window) {
		return nil, unavailable
	}
	watch := importWatch()
	if watch == nil || watch.reading {
		return nil, unavailable
	}
	widget := window.NativeHandle()
	if widget == 0 {
		return nil, unavailable
	}
	display := watch.widgetDisplay(widget)
	if display == 0 {
		return nil, unavailable
	}
	clipboard := watch.clipboard(display)
	if clipboard == 0 {
		return nil, unavailable
	}
	signal := watch.connect(clipboard, "changed", watch.handler, 0, 0, 0)
	if signal == 0 {
		return nil, unavailable
	}
	watch.reading, watch.changed = true, false
	defer func() { watch.disconnect(clipboard, signal); watch.reading = false }()
	offered := mygo.Clipboard.Formats()
	for _, format := range offered {
		if strings.EqualFold(string(format), passwordHintFormat) {
			return nil, errors.New("SensitiveAccessDenied")
		}
	}
	var formats []transfer.Format
	for _, format := range []transfer.Format{transfer.URIList, transfer.Text, transfer.HTML, transfer.PNG} {
		if slices.Contains(offered, format) {
			formats = append(formats, format)
		}
	}
	if watch.changed || !WindowFocused(window) {
		return nil, unavailable
	}
	if len(formats) == 0 {
		return nil, nil
	}
	data, err := mygo.Clipboard.Read(formats...)
	if err != nil || watch.changed || !WindowFocused(window) {
		return nil, unavailable
	}
	representations := make([]protocol.ClipboardRepresentation, 0, len(formats))
	remaining := 16 * 1024 * 1024
	for _, format := range formats {
		bytes, err := data.Read(format)
		if err != nil {
			return nil, unavailable
		}
		if len(bytes) > remaining {
			return nil, errors.New("ClipboardForegroundTooLarge")
		}
		remaining -= len(bytes)
		mime := string(format)
		if format == transfer.Text {
			mime = "text/plain"
		}
		representations = append(representations, protocol.ClipboardRepresentation{Mime: mime, DataBase64: base64.StdEncoding.EncodeToString(bytes)})
	}
	return representations, nil
}
