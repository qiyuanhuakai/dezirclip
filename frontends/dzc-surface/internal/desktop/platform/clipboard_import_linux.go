package platform

import (
	"encoding/base64"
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
	gtk, err := purego.Dlopen("libgtk-3.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil
	}
	gobject, err := purego.Dlopen("libgobject-2.0.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil
	}
	watch := new(clipboardImportWatch)
	purego.RegisterLibFunc(&watch.widgetDisplay, gtk, "gtk_widget_get_display")
	purego.RegisterLibFunc(&watch.clipboard, gtk, "gtk_clipboard_get_default")
	purego.RegisterLibFunc(&watch.connect, gobject, "g_signal_connect_data")
	purego.RegisterLibFunc(&watch.disconnect, gobject, "g_signal_handler_disconnect")
	watch.handler = purego.NewCallback(func(_, _, _ uintptr) { watch.changed = true })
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
	clipboard := watch.clipboard(watch.widgetDisplay(window.NativeHandle()))
	if clipboard == 0 {
		return nil, unavailable
	}
	signal := watch.connect(clipboard, "owner-change", watch.handler, 0, 0, 0)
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
