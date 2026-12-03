package main

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/emojifavorites"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func (n *nativeMain) emojiPanel() *nativeEmojiPanel {
	if n.emoji == nil {
		n.emoji = &nativeEmojiPanel{}
	}
	return n.emoji
}

func (n *nativeMain) ensureEmojiFavorites(panel *nativeEmojiPanel) {
	if !panel.favoriteModel.Ready() && !panel.favoriteModel.Loading() && !panel.favoriteModel.Failed() && !n.mutating {
		n.loadEmojiFavorites(panel)
	}
}

func (n *nativeMain) emojiFavoritesView(c *ui.Context, contentWidth float32, pending bool) {
	panel := n.emojiPanel()
	kit := n.mainKit()
	options := uikit.EmojiFavoritesOptions{
		ContentWidth: contentWidth, Count: panel.favoriteModel.Count(), Label: n.text("emoji_favorites"),
		AddLabel: n.text("emoji_add_files"), DropLabel: n.text("emoji_fav_drop"),
		EmptyTitle: n.text("emoji_empty"), Hint: n.text("emoji_fav_tip"),
		Disabled: n.mutating || n.private || pending,
		OnAdd:    func() { n.changeEmojiFavorites("import", nil, true) },
		OnDrop:   n.importEmojiPaths,
		Item: func(c *ui.Context, index int, width float32) {
			n.emojiFavoriteCard(c, kit, panel, panel.favoriteModel.Path(index), width, pending)
		},
	}
	if options.Count == 0 {
		options.Hint = n.text("emoji_fav_hint")
	}
	switch {
	case n.private:
		options.Status = n.text("native_favorites_read_only")
	case panel.favoriteModel.Changing() || panel.favoriteModel.Loading():
		options.Status = n.text("common_loading")
	case panel.favoriteModel.Failed():
		options.Status = n.text("native_favorites_failed")
	}
	kit.EmojiFavorites(c, &panel.favorites, options)
	if panel.favoriteModel.Failed() && kit.Button(c, uikit.ButtonOptions{
		Label: n.text("common_retry", "Retry loading favorites"), Disabled: pending,
	}).Clicked() {
		n.loadEmojiFavorites(panel)
	}
}

func (n *nativeMain) emojiFavoriteCard(c *ui.Context, kit uikit.Kit, panel *nativeEmojiPanel, path string, width float32, pending bool) {
	name := filepath.Base(path)
	preview, loaded := panel.thumbnails.Lookup(path)
	if !loaded && !pending {
		n.loadEmojiThumbnail(panel, path)
	}
	options := uikit.EmojiFavoriteOptions{
		Name: name, Width: width, Disabled: n.mutating || pending, RemoveLabel: n.text("native_remove_favorite"),
		OnChoose: func() { n.sendEmoji("image", path) },
		Preview: func() {
			if preview != nil {
				ui.Image(c, preview).Fill().Fit(ui.Contain).PassThrough()
			} else {
				ui.Text(c, name).FontSize(11).MaxLines(2).PassThrough()
			}
		},
	}
	if !n.private {
		options.OnRemove = func() { n.changeEmojiFavorites("remove", []string{path}, false) }
	}
	kit.EmojiFavoriteTile(c.Key(path), options)
}

func (n *nativeMain) emojiFavoriteScope() emojifavorites.Scope {
	state := n.history.State()
	return emojifavorites.Scope{Instance: state.ServiceInstanceId, Epoch: state.PrivacyEpoch}
}

func emojiFavoritePort(library *Library) emojifavorites.Port {
	return emojifavorites.Port{
		List: func(ctx context.Context, scope emojifavorites.Scope) ([]string, error) {
			result, err := library.FavoriteRequest(ctx, protocol.EmojiFavoritesParams{
				ServiceInstanceId: scope.Instance, ExpectedEpoch: scope.Epoch,
			})
			return result.Paths, err
		},
		Mutate: func(ctx context.Context, scope emojifavorites.Scope, action, path string) (string, error) {
			return application.MutateFavoriteOwned(ctx, library.owner, scope.Instance, scope.Epoch, action, path)
		},
		SaveOrder: func(ctx context.Context, scope emojifavorites.Scope, order string) error {
			return application.ApplyOperation(ctx, library.owner, protocol.MethodDesktopSettingsViewSet, protocol.ViewSettingParams{
				ServiceInstanceId: scope.Instance, ExpectedEpoch: scope.Epoch, Key: "app.emoji_favorites", Value: order,
			})
		},
	}
}

func (n *nativeMain) loadEmojiFavorites(panel *nativeEmojiPanel) {
	if n.session == nil {
		return
	}
	scope := n.emojiFavoriteScope()
	request, ok := panel.favoriteModel.BeginRead(scope)
	if !ok {
		return
	}
	session, port := n.session, emojiFavoritePort(n.library)
	go func() {
		ctx, cancel := context.WithTimeout(session, 5*time.Second)
		defer cancel()
		paths, err := port.List(ctx, scope)
		n.updateIfChanged(session, func() bool {
			if n.emoji != panel || !panel.favoriteModel.FinishRead(request, n.emojiFavoriteScope(),
				paths, n.preferences["app.emoji_favorites"], err) {
				return false
			}
			return n.showEmoji && n.emojiTab() == "favorites"
		})
	}()
}

func (n *nativeMain) loadEmojiThumbnail(panel *nativeEmojiPanel, path string) {
	if n.session == nil {
		return
	}
	session, scope, library := n.session, n.emojiFavoriteScope(), n.library
	load := panel.thumbnails.Begin(session, path)
	if load == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(load.Context(), 5*time.Second)
		defer cancel()
		result, err := library.FavoriteRequest(ctx, protocol.EmojiFavoritesParams{
			ServiceInstanceId: scope.Instance, ExpectedEpoch: scope.Epoch, Path: &path,
		})
		var preview ui.ImageSource
		if err == nil && ctx.Err() == nil && result.Preview != nil {
			preview = previewSourceImage(*result.Preview)
		}
		n.updateIfChanged(session, func() bool {
			if n.emoji != panel {
				panel.thumbnails.Discard(load)
				return false
			}
			visible := n.showEmoji && panel.visibleTab == "favorites"
			if n.emojiFavoriteScope() != scope || !panel.favoriteModel.Contains(path) {
				return panel.thumbnails.Discard(load) && visible
			}
			return panel.thumbnails.Complete(load, preview) && visible
		})
	}()
}

func (n *nativeMain) importEmojiPaths(paths []string) {
	if fileDragPending.Load() || len(paths) == 0 || len(paths) > 256 {
		return
	}
	paths = slices.DeleteFunc(slices.Clone(paths), func(path string) bool {
		switch strings.ToLower(filepath.Ext(path)) {
		case ".png", ".jpg", ".jpeg", ".webp", ".gif":
			return false
		default:
			return true
		}
	})
	if len(paths) > 0 {
		n.changeEmojiFavorites("import", paths, false)
	}
}

func (n *nativeMain) changeEmojiFavorites(action string, paths []string, choose bool) {
	if n.session == nil || n.mutating || n.private || n.history.State().ServiceInstanceId == "" {
		return
	}
	panel := n.emojiPanel()
	change, ok := panel.favoriteModel.BeginChange(n.emojiFavoriteScope(), n.preferences["app.emoji_favorites"])
	if !ok {
		return
	}
	n.mutating, n.notice = true, ""
	session, window, port := n.session, n.window, emojiFavoritePort(n.library)
	language := n.language()
	go func() {
		var err error
		var order []string
		if choose {
			endDialog := n.shell.beginNativeDialog(window)
			paths, err = mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent: window, Title: language.text("emoji_add_files", "Add favorite images"), Multiple: true,
				Filters: []mygo.FileFilter{{Name: language.text("native_images"), Extensions: []string{"png", "jpg", "jpeg", "webp", "gif"}}},
			})
			endDialog()
		}
		if err == nil && len(paths) > 0 {
			ctx, cancel := context.WithTimeout(session, 30*time.Second)
			defer cancel()
			order, err = change.Run(ctx, port, action, paths)
		}
		n.update(session, func() {
			n.mutating = false
			if n.emoji != panel || !panel.favoriteModel.FinishChange(change, n.emojiFavoriteScope(), order) {
				return
			}
			if err != nil {
				n.notice = n.text("native_favorites_failed")
			}
			if order == nil && len(paths) > 0 {
				n.loadEmojiFavorites(panel)
			}
		})
	}()
}
