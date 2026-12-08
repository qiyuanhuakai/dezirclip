package application

import (
	"context"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func ImportTheme(ctx context.Context, owner *client.Client, path string, epoch uint64) (protocol.DesktopThemePackage, error) {
	return ImportThemeOwned(ctx, owner, path, protocol.LibraryStateParams{
		ServiceInstanceId: owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch,
	})
}

func InspectThemeOwned(ctx context.Context, owner *client.Client, path string, scope protocol.LibraryStateParams) (protocol.ThemeInspection, error) {
	params := protocol.ThemeImportParams{ServiceInstanceId: scope.ServiceInstanceId, ExpectedEpoch: scope.ExpectedEpoch, Path: path}
	var inspection protocol.ThemeInspection
	err := owner.DesktopCall(ctx, protocol.MethodDesktopThemesInspect, params, "ThemeInspection", &inspection)
	return inspection, err
}

func ImportThemeOwned(ctx context.Context, owner *client.Client, path string, scope protocol.LibraryStateParams) (protocol.DesktopThemePackage, error) {
	return ImportInspectedThemeOwned(ctx, owner, path, scope, nil)
}

func ImportInspectedThemeOwned(ctx context.Context, owner *client.Client, path string, scope protocol.LibraryStateParams, digest *string) (protocol.DesktopThemePackage, error) {
	params := protocol.ThemeImportParams{ServiceInstanceId: scope.ServiceInstanceId, ExpectedEpoch: scope.ExpectedEpoch, Path: path, ExpectedSha256: digest}
	var theme protocol.DesktopThemePackage
	err := owner.DesktopCall(ctx, protocol.MethodDesktopThemesImport, params, "DesktopThemePackage", &theme)
	return theme, err
}

func ExportTheme(ctx context.Context, owner *client.Client, id, path string, epoch uint64) error {
	return ExportThemeOwned(ctx, owner, id, path, protocol.LibraryStateParams{
		ServiceInstanceId: owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch,
	})
}

func ExportThemeOwned(ctx context.Context, owner *client.Client, id, path string, scope protocol.LibraryStateParams) error {
	params := protocol.ThemeExportParams{ServiceInstanceId: scope.ServiceInstanceId, ExpectedEpoch: scope.ExpectedEpoch, Id: id, Path: path}
	return ApplyOperation(ctx, owner, protocol.MethodDesktopThemesExport, params)
}

func RemoveTheme(ctx context.Context, owner *client.Client, id string, epoch uint64) error {
	return RemoveThemeOwned(ctx, owner, id, protocol.LibraryStateParams{
		ServiceInstanceId: owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch,
	})
}

func RemoveThemeOwned(ctx context.Context, owner *client.Client, id string, scope protocol.LibraryStateParams) error {
	params := protocol.ThemeIdParams{ServiceInstanceId: scope.ServiceInstanceId, ExpectedEpoch: scope.ExpectedEpoch, Id: id}
	var result protocol.ThemeRemoved
	return owner.DesktopCall(ctx, protocol.MethodDesktopThemesRemove, params, "ThemeRemoved", &result)
}

func (r LibraryReader) Background(ctx context.Context, epoch uint64, expected string) (*string, error) {
	var result protocol.BackgroundResource
	params := protocol.BackgroundParams{ServiceInstanceId: r.owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch, ExpectedPath: expected}
	_, err := r.ReadSnapshot(ctx, protocol.MethodDesktopAppearanceBackground, params, "BackgroundResource", &result, epoch)
	return result.Src, err
}

// BackgroundSelected checks that an already held image is still selected.
func (r LibraryReader) BackgroundSelected(ctx context.Context, epoch uint64, expected string) (bool, error) {
	state := r.owner.Hello().State
	state.PrivacyEpoch = epoch
	settings, err := r.PreferenceValues(ctx, state)
	if err != nil {
		return false, err
	}
	return expected != "" && settings["app.custom_background"] == expected, nil
}

func SystemFonts(ctx context.Context, owner *client.Client) ([]protocol.DesktopFont, error) {
	var list protocol.DesktopFontList
	err := owner.DesktopCall(ctx, protocol.MethodDesktopSettingsFonts, protocol.ToolCatalogParams{}, "DesktopFontList", &list)
	return list.Fonts, err
}

func (r LibraryReader) SourceIcon(ctx context.Context, params protocol.DesktopEntryParams) (*string, error) {
	var icon protocol.SourceAppIcon
	_, err := r.ReadSnapshot(ctx, protocol.MethodDesktopHistorySourceIcon, params, "SourceAppIcon", &icon, params.ExpectedEpoch)
	return icon.Src, err
}
