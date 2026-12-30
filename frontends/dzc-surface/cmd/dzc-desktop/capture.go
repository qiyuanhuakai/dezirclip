package main

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/winv"
	desktopruntime "github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/runtime"
)

// The resident owns the tray and native selector. Only its main child has these pipes.
type residentRequest struct {
	Preview   *pinPreviewRequest `json:"preview,omitempty"`
	ID        uint64             `json:"request_id"`
	Instance  string             `json:"service_instance_id,omitempty"`
	Epoch     uint64             `json:"epoch"`
	Operation string             `json:"operation"`
	Directory string             `json:"directory,omitempty"`
	Panel     string             `json:"panel,omitempty"`
	Hotkey    string             `json:"hotkey,omitempty"`
	Disabled  bool               `json:"disabled,omitempty"`
	Full      bool               `json:"full,omitempty"`
	Visible   bool               `json:"visible,omitempty"`

	UpdateNow      bool          `json:"update_now,omitempty"`
	UpdateChannel  string        `json:"update_channel,omitempty"`
	UpdateVersion  string        `json:"update_version,omitempty"`
	UpdateArtifact *mygoArtifact `json:"update_artifact,omitempty"`
}
type residentReply struct {
	ID               uint64               `json:"request_id"`
	Reconnect        bool                 `json:"reconnect,omitempty"`
	RegionLayer      *bool                `json:"region_layer,omitempty"`
	ShortcutBindings *map[string]string   `json:"shortcut_bindings,omitempty"`
	WinVEnabled      bool                 `json:"win_v_enabled,omitempty"`
	WinVRetryAfter   time.Duration        `json:"win_v_retry_after,omitempty"`
	ActionFailure    desktopActionFailure `json:"action_failure,omitempty"`
	Success          bool                 `json:"success"`
	Error            string               `json:"error,omitempty"`

	UpdateCheck    *nativeUpdateCheck    `json:"update_check,omitempty"`
	UpdateChannel  string                `json:"update_channel,omitempty"`
	UpdateStatus   *residentUpdateStatus `json:"update_status,omitempty"`
	UpdateChecking bool                  `json:"update_checking,omitempty"`
}
type residentBridge struct {
	local      func(context.Context, residentRequest) error
	output     io.Writer
	grantFocus func() error
	requests   desktopruntime.ResidentRequests[residentReply]
}

var errReconnect = errors.New("ProfileReconnectRequired")

func (s *DesktopShell) MoveProfile(ctx context.Context, directory, instance string, epoch uint64) (bool, error) {
	err := s.resident.send(ctx, residentRequest{Operation: "move-profile", Directory: directory, Instance: instance, Epoch: epoch}, 15*time.Minute)
	if errors.Is(err, errReconnect) {
		return true, nil
	}
	return false, err
}

func (s *DesktopShell) RelaunchProfile(ctx context.Context) error {
	return s.resident.send(ctx, residentRequest{Operation: "relaunch-profile"}, 60*time.Second)
}

func (s *DesktopShell) Capture(ctx context.Context, full bool, instance string, epoch uint64) error {
	return s.resident.send(ctx, residentRequest{Operation: "capture", Full: full, Instance: instance, Epoch: epoch}, 115*time.Second)
}

func (s *DesktopShell) ShowQuickPaste(ctx context.Context) error {
	return s.resident.send(ctx, residentRequest{Operation: "show-quick-paste"}, 5*time.Second)
}

func (s *DesktopShell) SetTrayVisible(ctx context.Context, visible bool, epoch uint64) error {
	return s.resident.send(ctx, residentRequest{Operation: "tray", Visible: visible, Epoch: epoch}, 10*time.Second)
}

func (s *DesktopShell) SetNativePanelEnabled(ctx context.Context, panel string, enabled bool, epoch uint64) error {
	if panel != "quick-paste" && panel != "screenshot" {
		return errors.New("InvalidNativePanel")
	}
	return s.resident.send(ctx, residentRequest{Operation: "native-panel", Panel: panel, Disabled: !enabled, Epoch: epoch}, 15*time.Second)
}

func (s *DesktopShell) TestHotkeyAvailable(ctx context.Context, hotkey string) (bool, error) {
	err := s.resident.send(ctx, residentRequest{Operation: "test-hotkey", Hotkey: hotkey}, 6*time.Second)
	return err == nil, err
}

func (c *residentBridge) send(ctx context.Context, request residentRequest, deadline time.Duration) error {
	return c.exchange(ctx, request, deadline, nil)
}

func (c *residentBridge) exchange(ctx context.Context, request residentRequest, deadline time.Duration, response *residentReply) error {
	if c.local != nil {
		if deadline > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, deadline)
			defer cancel()
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return c.local(ctx, request)
	}
	reply, err := c.requests.Exchange(ctx, request.Operation, deadline, func(id uint64) error {
		request.ID = id
		if request.Operation == "capture" && !request.Full && c.grantFocus != nil {
			if err := c.grantFocus(); err != nil {
				return err
			}
		}
		return json.NewEncoder(c.output).Encode(request)
	})
	if err != nil {
		return err
	}
	if request.Operation == "move-profile" && reply.Success && reply.Reconnect {
		return errReconnect
	}
	if !reply.Success {
		if request.Operation == "win-v-status" || request.Operation == "main-hotkeys" {
			switch reply.Error {
			case winv.ErrClaim.Error():
				return winv.ErrClaim
			case winv.ErrSystemChanged.Error():
				return winv.ErrSystemChanged
			}
		}
		if request.Operation == "restart-admin" {
			if reply.Error != "" {
				return errors.New(reply.Error)
			}
			return errors.New("ElevationUnavailable")
		}
		if request.Operation == "recording" || request.Operation == "native-panel" || request.Operation == "test-hotkey" || request.Operation == "main-hotkeys" || request.Operation == "win-v-status" || request.Operation == "panel-hotkey" || request.Operation == "search-hotkey" || request.Operation == "paste-hotkey" {
			if reply.Error != "" {
				return errors.New(reply.Error)
			}
			return errors.New("NativeShortcutUnavailable")
		}
		if request.Operation == "move-profile" || request.Operation == "relaunch-profile" {
			if reply.Error != "" {
				return errors.New(reply.Error)
			}
			return errors.New("ProfileMoveUnavailable")
		}
		if request.Operation == "capture" {
			return errors.New("ScreenshotUnavailable")
		}
		if request.Operation == "pin-preview" {
			return errors.New("PreviewUnavailable")
		}
		if (request.Operation == "install-update" || request.Operation == "update-check") && reply.Error != "" {
			return errors.New(reply.Error)
		}
		return errors.New("TrayUnavailable")
	}
	if response != nil {
		*response = reply
	}
	return nil
}

func (c *residentBridge) accept(line string) residentReply {
	var reply residentReply
	if json.Unmarshal([]byte(line), &reply) != nil {
		return residentReply{}
	}
	c.requests.Accept(reply.ID, reply)
	return reply
}
