package quickpaste

import (
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/skinlayout"
)

// SampleView draws into the authoring renderer only. The panel has no
// native window, shortcut, clipboard or service, and receives no live input.
func (p *Panel) SampleView(language, layout, dock string, slots int, shape *skinlayout.Shape) func() {
	p.locale = language
	p.model.Visible, p.model.Display, p.model.Session = true, "preview", "synthetic"
	p.model.Selected = 0
	p.ringLayout, p.singleRing, p.ringDock, p.ringSlots = layout != "quick", layout == "single-ring", dock, slots
	if !p.ringLayout {
		p.outline = shape
	}
	texts := []string{"Design notes", "Print proofs", "2 pm", "Gardens", "Planning", "Reading list", "New document", "Unread", "Illustration", "Friday", "Cedar", "Winter", "Image", "Link", "Document"}
	switch language {
	case "zh":
		texts = []string{"设计笔记", "制作样张", "下午两点", "去植物园", "项目会议", "借阅清单", "新建文档", "未读消息", "插画", "周五", "云栖", "冬日", "图像", "链接", "剪贴簿"}
	case "tw":
		texts = []string{"設計筆記", "製作樣張", "下午兩點", "去植物園", "專案會議", "借閱清單", "新增文件", "未讀訊息", "插畫", "週五", "雲棲", "冬日", "圖片", "連結", "剪貼簿"}
	}
	for i, content := range texts {
		kind := "text"
		if i >= 12 {
			kind = []string{"image", "link", "file"}[i-12]
		}
		p.model.Entries = append(p.model.Entries, protocol.EntrySummary{Id: int64(i + 1), Kind: kind, Preview: &content, SourceApp: "Notes", PrivacyVisibility: "ordinary"})
	}
	return p.windowContent()
}
