package main

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/emojifavorites"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

func (n *nativeMain) emojiPanel() *nativeEmojiPanel {
	if n.emoji == nil {
		n.emoji = &nativeEmojiPanel{}
	}
	n.emoji.ensureDisplay(n.emojiTab())
	return n.emoji
}

func (n *nativeMain) ensureEmojiFavorites(panel *nativeEmojiPanel) {
	if !panel.favoriteModel.Ready() && !panel.favoriteModel.Loading() && !panel.favoriteModel.Failed() && !n.mutating {
		n.loadEmojiFavorites(panel)
	}
}

func (n *nativeMain) emojiFavoritesView(c *ui.Context, kit *patterns.Characters, panel *nativeEmojiPanel, width func() float32) {

	readOnly := func() bool { return panel.display.status.Get().readOnly }
	disabled := func() bool {
		status := panel.display.status.Get()
		return status.disabled || status.readOnly || status.pending
	}
	options := patterns.FavoritesOptions{
		ContentWidth: width, Label: n.text("emoji_favorites"),
		Count: func() int {
			panel.display.favorites.Get()
			return panel.favoriteModel.Count()
		},
		Status: func() string {
			panel.display.favorites.Get()
			switch {
			case readOnly():
				return n.text("native_favorites_read_only")
			case panel.favoriteModel.Changing() || panel.favoriteModel.Loading():
				return n.text("common_loading")
			case panel.favoriteModel.Failed():
				return n.text("native_favorites_failed")
			}
			return ""
		},
		AddLabel: n.text("emoji_add_files"), DropLabel: n.text("emoji_fav_drop"),
		EmptyTitle: n.text("emoji_empty"), Hint: n.text("emoji_fav_tip"), EmptyHint: n.text("emoji_fav_hint"),
		Disabled: disabled,
		OnAdd:    func() { n.changeEmojiFavorites("import", nil, true) },
		OnDrop:   n.importEmojiPaths,
		Item: func(c *ui.Context, index int, width float32) {
			ui.Dynamic(func() {
				panel.display.favorites.Get()
				path := panel.favoriteModel.Path(index)
				if path != "" {
					n.emojiFavoriteCard(c, kit, panel, path, width, readOnly())
				}
			})
		},
	}
	kit.Favorites(c, &panel.favorites.list, options)
	panel.favorites.trackScroll()
	ui.Show(func() bool {
		panel.display.favorites.Get()
		return panel.favoriteModel.Failed()
	}, func() {
		n.mainDialogs().Button(c, controls.CommandOptions{Label: n.text("common_retry", "Retry loading favorites")}).
			Disabled(func() bool { return panel.display.status.Get().pending }).
			OnClick(func() { n.loadEmojiFavorites(panel) })
	})
}

func (n *nativeMain) emojiFavoriteCard(c *ui.Context, kit *patterns.Characters, panel *nativeEmojiPanel, path string, width float32, readOnly bool) {
	name := filepath.Base(path)
	options := patterns.FavoriteOptions{
		Name: name, Width: width, RemoveLabel: n.text("native_remove_favorite"),
		Disabled: func() bool {
			status := panel.display.status.Get()
			return status.disabled || status.pending
		},
		OnChoose: func() {
			if panel.favoriteModel.Contains(path) {
				n.sendEmoji("image", path)
			}
		},
		Preview: func() {
			ui.Dynamic(func() {
				panel.display.previews.Get()
				preview, loaded := panel.thumbnails.Lookup(path)
				if !loaded && !panel.display.status.Get().pending {
					n.loadEmojiThumbnail(panel, path)
				}
				if preview != nil {
					ui.Image(func() ui.ImageSource { return preview }).Fit(ui.Contain).
						Style(style.Width(style.Fill), style.Height(style.Fill)).PassThrough(true)
				} else {
					ui.Text(name).Style(style.FontSize(11), style.MaxLines(2)).PassThrough(true)
				}
			})
		},
	}
	if !readOnly {
		options.OnRemove = func() {
			if panel.favoriteModel.Contains(path) {
				n.changeEmojiFavorites("remove", []string{path}, false)
			}
		}
	}
	kit.FavoriteTile(c, options)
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
	panel.display.favorites.Notify()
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
			panel.display.favorites.Notify()
			n.refreshEmojiPanel()
			return false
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
				if panel.thumbnails.Discard(load) && visible {
					panel.display.previews.Notify()
				}
				return false
			}
			if panel.thumbnails.Complete(load, preview) && visible {
				panel.display.previews.Notify()
			}
			return false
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
	panel.display.favorites.Notify()
	n.refreshEmojiPanel()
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
			panel.display.favorites.Notify()
			n.refreshEmojiPanel()
			if err != nil {
				n.notice = n.text("native_favorites_failed")
			}
			if order == nil && len(paths) > 0 {
				n.loadEmojiFavorites(panel)
			}
		})
	}()
}
