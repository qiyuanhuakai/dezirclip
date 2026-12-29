package application

import (
	"context"
	"github.com/MoeForge/moego/json"

	"github.com/qiyuanhuakai/dezirclip/clients/go/client"
	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

type PlatformReport struct {
	NativeWayland      bool `json:"native_wayland"`
	Read, Write        PlatformCapability
	AutoPaste          PlatformCapability `json:"auto_paste"`
	ResolveSource      PlatformCapability `json:"resolve_source"`
	Wayland            *WaylandReport
	WindowInteractions struct {
		Screenshot            PlatformCapability
		ScreenshotRequestable bool `json:"screenshot_requestable"`
	} `json:"window_interactions"`
}

type PlatformCapability struct {
	Availability struct {
		Status string
		Reason string
	}
}

func (cap PlatformCapability) Available() bool {
	return cap.Availability.Status == "available"
}

type WaylandReport struct {
	Failure    string
	Connection *struct {
		Protocol     string
		BoundVersion uint32 `json:"bound_version"`
	}
	Portals []WaylandPortal
}

type WaylandPortal struct {
	Interface string
	Status    string
}

func (report *PlatformReport) HasWaylandShortcutPortal() bool {
	if report == nil || report.Wayland == nil {
		return false
	}
	for _, portal := range report.Wayland.Portals {
		if portal.Interface == "org.freedesktop.portal.GlobalShortcuts" && portal.Status == "interface_present" {
			return true
		}
	}
	return false
}

func Platform(ctx context.Context, owner *client.Client) (PlatformReport, error) {
	var result protocol.DesktopPlatformReport
	if err := owner.DesktopCall(ctx, protocol.MethodDesktopPlatformProbe, struct{}{}, "DesktopPlatformReport", &result); err != nil {
		return PlatformReport{}, err
	}
	var response struct {
		PlatformReport
		NativeWayland *bool `json:"native_wayland"`
	}
	if err := json.Unmarshal(result.Report, &response); err != nil || response.NativeWayland == nil ||
		response.Read.Availability.Status == "" || response.Write.Availability.Status == "" {
		return PlatformReport{}, client.ErrProtocol
	}
	response.PlatformReport.NativeWayland = *response.NativeWayland
	return response.PlatformReport, nil
}
