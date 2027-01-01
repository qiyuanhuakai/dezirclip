package main

import (
	"context"
	"runtime"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/ocr"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

func (n *nativeMain) ocrStatus(row protocol.DesktopEntry, body *nativeProtectedBody) string {
	var stored string
	if body != nil {
		stored = body.ocrStatus
	} else if row.OcrStatus != nil {
		stored = *row.OcrStatus
	}
	return n.ocr.Status(n.ocrSource(row), stored)
}

func nativeOCRSource(id int64) bool {
	return id > 0 || runtime.GOOS == "darwin" && id < 0
}

func (n *nativeMain) eligibleOCR(row protocol.DesktopEntry, generation uint64) bool {
	return n.session != nil && generation == n.history.Generation() && nativeOCRSource(row.Id) &&
		row.ContentType == "image" && !n.history.Failed() && !n.mutating && !n.hasHistoryDialog() &&
		(!nativeConcealed(row) || n.canUseProtectedRow(row))
}

func (n *nativeMain) ocrSource(row protocol.DesktopEntry) ocr.Source {
	return ocr.ForRow(n.history.State(), row, nativeConcealed(row))
}

func (n *nativeMain) ocrContext(row protocol.DesktopEntry) context.Context {
	if nativeConcealed(row) {
		return n.protectedContext(row)
	}
	return n.session
}

func (n *nativeMain) recognizeOCR(row protocol.DesktopEntry, generation uint64) {
	if !n.eligibleOCR(row, generation) || n.private || n.ocr.Recognizing() ||
		n.ocrStatus(row, n.protectedBody(row)) == "processing" {
		return
	}
	session := n.session
	if n.ocr.Recognize(n.ocrContext(row), n.ocrSource(row), n.library.ocrPorts().Recognize,
		func(apply func() bool) { n.updateOCRRow(session, row.Id, apply) }) {
		n.closePreview()
		n.notice = ""
		n.syncHistoryRow(row.Id)
	}
}

func (n *nativeMain) cardOCR(c *ui.Context, cards *patterns.Cards, row protocol.DesktopEntry, body *nativeProtectedBody, generation uint64) (statusSlot, detailSlot func()) {
	protected := nativeConcealed(row)
	if !nativeOCRSource(row.Id) || row.ContentType != "image" || protected && body == nil {
		return nil, nil
	}
	status := n.ocrStatus(row, body)
	var label string
	tone := patterns.ItemStatusNeutral
	switch status {
	case "processing":
		label, tone = n.text("ocr_processing"), patterns.ItemStatusPending
	case "failed":
		label, tone = n.text("ocr_failed_label"), patterns.ItemStatusNegative
	case "unsupported":
		label = n.text("ocr_unsupported_label")
	case "done":
		label, tone = n.text("ocr_done_label"), patterns.ItemStatusPositive
	default:
		return nil, nil
	}
	drawStatus := func() { cards.ItemCardStatus(c, label, tone) }
	if status != "done" {
		return drawStatus, nil
	}
	source := n.ocrSource(row)
	form := n.ocr.Preview(source)
	result := patterns.ItemCardTextDetailsOptions{
		Label: label, TriggerLabel: n.text("ocr_toggle_label"), Expanded: func() bool {
			if n.presentation != nil {
				if revision := n.presentation.rows[row.Id]; revision != nil {
					revision.Get()
				}
			}
			return n.ocr.Preview(source).Expanded
		},
		Selectable: !protected,
		OnToggle: func() {
			if n.ocr.Preview(source).Expanded {
				n.ocr.ClosePreview()
				n.syncHistoryRow(row.Id)
			} else {
				n.openOCRPreview(row, generation)
			}
		},
	}
	switch {
	case !form.Expanded:
	case form.Loading:
		result.Message = n.text("common_loading")
	case form.Failed:
		result.Failed, result.Message = true, n.text("ocr_failed_label")
	case strings.TrimSpace(form.Text) == "":
		result.Message = n.text("native_ocr_empty")
	default:
		result.Text = form.Text
	}
	return drawStatus, func() { cards.ItemCardTextDetails(c, result) }
}

func (n *nativeMain) openOCRPreview(row protocol.DesktopEntry, generation uint64) {
	if !n.eligibleOCR(row, generation) || n.ocrStatus(row, n.protectedBody(row)) != "done" {
		return
	}
	session := n.session
	n.ocr.Open(n.ocrContext(row), n.ocrSource(row), n.library.ocrPorts().Preview,
		func(apply func() bool) { n.updateOCRRow(session, row.Id, apply) })
	n.syncHistoryView()
}

func (n *nativeMain) updateOCRRow(session context.Context, id int64, apply func() bool) {
	n.updateIfChanged(session, func() bool {
		if !apply() {
			return false
		}
		n.syncHistoryRow(id)
		return true
	})
}

func (n *nativeMain) pruneOCRPreview(first, last int) {
	source, open := n.ocr.PreviewSource()
	if !open {
		return
	}
	for index := max(0, first); index <= min(last, n.history.Count()-1); index++ {
		if n.historyRowVisible(index) && n.ocrSource(n.history.Row(index)) == source {
			return
		}
	}
	n.ocr.ClosePreview()
}

func (n *nativeMain) copyOCR(row protocol.DesktopEntry, generation uint64) {
	if !n.eligibleOCR(row, generation) || n.ocrStatus(row, n.protectedBody(row)) != "done" {
		return
	}
	session, access := n.session, n.ocrContext(row)
	copyText := n.library.ocrPorts().Copy
	if n.ocr.Copy(access, n.ocrSource(row), func(ctx context.Context, params protocol.ManualOcrParams) error {
		return n.copyForegroundFallback(ctx, copyText(ctx, params), protocol.MethodDesktopClipboardOcrOffer,
			params, params.ServiceInstanceId, params.ExpectedEpoch)
	}, func(apply func() bool, err error) {
		n.updateIfChanged(session, func() bool {
			if !apply() {
				return false
			}
			n.mutating = false
			switch {
			case access.Err() != nil:
			case err != nil:
				n.notice = n.text("native_ocr_copy_failed")
			default:
				n.notice = n.text("tag_copied")
			}
			return true
		})
	}) {
		n.mutating, n.notice = true, ""
	}
}

type nativeOCREngineStatus struct {
	engine                    *protocol.OcrEngineInfo
	canProbe, loading, failed bool
}

func (n *nativeMain) drawOCREngine(c *ui.Context) {
	snapshot := nativeSettingsValue(n, func() nativeOCREngineStatus {
		return nativeOCREngineStatus{
			engine: n.ocrEngine, loading: n.ocrEngineLoading, failed: n.ocrEngineFailed,
			canProbe: n.session != nil && n.library != nil && n.window != nil,
		}
	})
	probe := n.viewAction(n.probeOCREngine)
	ui.Effect(func() {
		current := snapshot.Get()
		if current.canProbe && current.engine == nil && !current.failed && !current.loading {
			c.Post(probe)
		}
	})
	ui.DynamicOn(snapshot.Get, func(current nativeOCREngineStatus) {
		available := false
		var status string
		switch {
		case current.failed:
			status = n.text("ocr_engine_check_failed")
		case current.engine != nil:
			available = current.engine.Available
			status = n.text("ocr_engine_unavailable")
			if available {
				status = n.text("ocr_engine_available")
			}
			if name := current.engine.EngineName; name != "" {
				status = name + " (" + status + ")"
			}
		case current.canProbe:
			status = n.text("common_loading")
		default:
			status = n.text("ocr_engine_unavailable")
		}
		retry := n.text("common_retry")
		if current.loading {
			retry = n.text("processing")
		}
		n.settingsForm().Row(c, patterns.FormRowOptions{}).Style(s.ColumnSpan(-1)).Children(func() {
			n.settingsForm().DetailLabel(c, n.text("ocr_status_label"))
			n.settingsForm().StatusActions(status, available, func() {
				n.settingsForm().CompactAction(c, retry, !current.canProbe || current.loading).OnClick(probe)
			})
		})
	})
}
func (n *nativeMain) probeOCREngine() {
	if n.session == nil || n.library == nil || n.window == nil || n.ocrEngineLoading {
		return
	}
	n.ocrEngineLoading, n.ocrEngineFailed = true, false
	session := n.session
	go func() {
		ctx, cancel := context.WithTimeout(session, 7*time.Second)
		defer cancel()
		engine, err := n.library.OcrEngine(ctx)
		n.updateIfChanged(session, func() bool {
			n.ocrEngineLoading, n.ocrEngineFailed = false, err != nil
			if err == nil {
				n.ocrEngine = &engine
			}
			return n.settingsPaneVisible("tools")
		})
	}()
}
