package quickpaste

import (
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/skinlayout"
)

// SampleView draws into the authoring renderer only. The panel has no
// native window, shortcut, clipboard or service, and receives no live input.
func (p *Panel) SampleView(layout, dock string, slots int, shape *skinlayout.Shape) func() {
	p.model.Visible, p.model.Display, p.model.Session = true, "preview", "synthetic"
	p.model.Selected = 0
	p.ringLayout, p.singleRing, p.ringDock, p.ringSlots = layout != "quick", layout == "single-ring", dock, slots
	if !p.ringLayout {
		p.outline = shape
	}
	for i, content := range []string{"设计笔记", "制作样张", "下午两点", "去植物园", "项目会议", "借阅清单", "新建文档", "未读消息", "插画", "周五", "云栖", "冬日", "图像", "链接", "剪贴簿"} {
		kind := "text"
		if i >= 12 {
			kind = []string{"image", "link", "file"}[i-12]
		}
		p.model.Entries = append(p.model.Entries, protocol.EntrySummary{Id: int64(i + 1), Kind: kind, Preview: &content, SourceApp: "Notes", PrivacyVisibility: "ordinary"})
	}
	return p.windowContent()
}
