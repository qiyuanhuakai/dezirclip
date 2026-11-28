package application

import (
	"context"
	"encoding/json"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func ImportTheme(ctx context.Context, owner *client.Client, path string, epoch uint64) (protocol.DesktopThemePackage, error) {
	params := protocol.ThemeImportParams{ServiceInstanceId: owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch, Path: path}
	var theme protocol.DesktopThemePackage
	err := owner.DesktopCall(ctx, protocol.MethodDesktopThemesImport, params, "DesktopThemePackage", &theme)
	return theme, err
}

func ExportTheme(ctx context.Context, owner *client.Client, id, path string, epoch uint64) error {
	params := protocol.ThemeExportParams{ServiceInstanceId: owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch, Id: id, Path: path}
	var result protocol.OperationResult
	err := owner.DesktopCall(ctx, protocol.MethodDesktopThemesExport, params, "OperationResult", &result)
	if err == nil && !result.Performed {
		return client.ErrProtocol
	}
	return err
}

func RemoveTheme(ctx context.Context, owner *client.Client, id string, epoch uint64) error {
	params := protocol.ThemeIdParams{ServiceInstanceId: owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch, Id: id}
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
	var result protocol.DesktopPreferences
	params := protocol.LibraryStateParams{ServiceInstanceId: r.owner.Hello().State.ServiceInstanceId, ExpectedEpoch: epoch}
	if _, err := r.ReadSnapshot(ctx, protocol.MethodDesktopSettingsPreferences, params, "DesktopPreferences", &result, epoch); err != nil {
		return false, err
	}
	var settings map[string]string
	if err := json.Unmarshal(result.Values, &settings); err != nil {
		return false, err
	}
	return expected != "" && settings["app.custom_background"] == expected, nil
}

func SystemFonts(ctx context.Context, owner *client.Client) ([]protocol.DesktopFont, error) {
	var list protocol.DesktopFontList
	err := owner.DesktopCall(ctx, protocol.MethodDesktopSettingsFonts, protocol.ToolCatalogParams{}, "DesktopFontList", &list)
	return list.Fonts, err
}
