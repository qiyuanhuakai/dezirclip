package client

import (
	"bytes"
	"context"
	"errors"
	"github.com/MoeForge/moego/json"
	"os/exec"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

// PackageTool addresses only this distribution's CLI, even if another is on PATH.
func PackageTool(ctx context.Context, action string) (json.RawMessage, error) {
	switch action {
	case "gnome-clipboard-status", "gnome-clipboard-enable", "gnome-clipboard-disable",
		"info", "add-to-path", "open-cli-guide", "open-theme-guide", "open-install-folder",
		"login-status", "enable-login", "disable-login", "installed-apps", "running-paste-apps", "default-apps", "update-support":
	default:
		return nil, ErrProtocol
	}
	return packageTool(ctx, action, nil)
}

// InspectTheme uses the bundled offline compiler. It never opens the database
// or grants filesystem or clipboard access to the preview.
func InspectTheme(ctx context.Context, source []byte) (*protocol.DesktopThemePackage, error) {
	if len(source) == 0 || len(source) > 8<<20 {
		return nil, errors.New("expected a non-empty theme up to 8 MiB")
	}
	raw, err := packageTool(ctx, "preview-theme", source)
	if err != nil {
		return nil, err
	}
	return DecodePreviewTheme(raw)
}

// DecodePreviewTheme decodes the existing offline compiler DTO. The returned
// package owns its data even when the input is a short-lived native buffer.
func DecodePreviewTheme(raw []byte) (*protocol.DesktopThemePackage, error) {
	var entry protocol.DesktopThemePackage
	if err := json.Unmarshal(raw, &entry); err != nil {
		return nil, err
	}
	if entry.Id == "" || entry.Version < 1 || entry.Version > 3 {
		return nil, ErrProtocol
	}
	return &entry, nil
}

// EvaluateUpdate passes only already downloaded channel metadata to the offline Rust policy.
func EvaluateUpdate(ctx context.Context, channel string, indexes []json.RawMessage) (json.RawMessage, error) {
	var input bytes.Buffer
	encoder := json.NewEncoder(&input)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(struct {
		Channel string            `json:"channel"`
		Indexes []json.RawMessage `json:"indexes"`
		MyGo    bool              `json:"mygo"`
	}{channel, indexes, true}); err != nil {
		return nil, errors.New("update_invalid_manifest")
	}
	return packageTool(ctx, "evaluate-update", input.Bytes())
}

func packageTool(ctx context.Context, action string, input []byte) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd, err := packageToolCommand(ctx, action)
	if err != nil {
		return nil, err
	}
	cmd.Stdin = bytes.NewReader(input)
	raw, err := cmd.Output()
	if err != nil {
		var failed *exec.ExitError
		if errors.As(err, &failed) && len(failed.Stderr) > 0 {
			return nil, errors.New(strings.TrimPrefix(strings.TrimSpace(string(failed.Stderr)), "error: "))
		}
		return nil, err
	}
	if !json.Valid(raw) {
		return nil, ErrProtocol
	}
	return json.RawMessage(raw), nil
}
