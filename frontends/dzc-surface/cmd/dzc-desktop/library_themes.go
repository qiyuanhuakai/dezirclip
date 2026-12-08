package main

import (
	"context"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/application"
)

func (l *Library) ImportTheme(ctx context.Context, path string, epoch uint64) (protocol.DesktopThemePackage, error) {
	return application.ImportTheme(ctx, l.owner, path, epoch)
}

func (l *Library) InspectTheme(ctx context.Context, path string, epoch uint64) (protocol.ThemeInspection, error) {
	return application.InspectThemeOwned(ctx, l.owner, path, protocol.LibraryStateParams{
		ServiceInstanceId: l.owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch,
	})
}

func (l *Library) ImportInspectedTheme(ctx context.Context, path, digest string, epoch uint64) (protocol.DesktopThemePackage, error) {
	return application.ImportInspectedThemeOwned(ctx, l.owner, path, protocol.LibraryStateParams{
		ServiceInstanceId: l.owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch,
	}, &digest)
}

func (l *Library) ExportTheme(ctx context.Context, id, path string, epoch uint64) error {
	return application.ExportTheme(ctx, l.owner, id, path, epoch)
}

func (l *Library) RemoveTheme(ctx context.Context, id string, epoch uint64) error {
	return application.RemoveTheme(ctx, l.owner, id, epoch)
}
