package application

import (
	"context"
	"encoding/json"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func ProfileInfo(ctx context.Context, host *client.Client) (protocol.DesktopProfileInfo, error) {
	var profile protocol.DesktopProfileInfo
	err := host.DesktopCall(ctx, protocol.MethodDesktopProfileInfo, protocol.ToolCatalogParams{}, "DesktopProfileInfo", &profile)
	return profile, err
}

func OpenDataFolder(ctx context.Context, host *client.Client, openPath func(string) error) error {
	profile, err := ProfileInfo(ctx, host)
	if err != nil {
		return err
	}
	return openPath(profile.DataDirectory)
}

func Platform(ctx context.Context, owner *client.Client) (json.RawMessage, error) {
	var result protocol.DesktopPlatformReport
	err := owner.DesktopCall(ctx, protocol.MethodDesktopPlatformProbe, struct{}{}, "DesktopPlatformReport", &result)
	return result.Report, err
}

func WaylandShortcutPortal(report json.RawMessage) bool {
	var desktop struct {
		Wayland struct {
			Portals []struct {
				Interface string
				Status    string
			}
		}
	}
	if json.Unmarshal(report, &desktop) != nil {
		return false
	}
	for _, portal := range desktop.Wayland.Portals {
		if portal.Interface == "org.freedesktop.portal.GlobalShortcuts" && portal.Status == "interface_present" {
			return true
		}
	}
	return false
}
