package main

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"time"

	"github.com/egoist/mygo"
)

type windowPreferences struct {
	IdleDestroy string `json:"app.idle_destroy_enabled"`
	IdleSeconds string `json:"app.idle_destroy_seconds"`
	EdgeDocking string `json:"app.edge_docking"`
	GpuDisabled string `json:"app.disable_webview_gpu"`
	FollowMouse string `json:"app.follow_mouse"`
	Width       string `json:"app.window_width"`
	Height      string `json:"app.window_height"`
}

func (l *Library) windowPreferences(ctx context.Context) windowPreferences {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	values, err := l.Preferences(ctx)
	var settings windowPreferences
	if err != nil || json.Unmarshal(values, &settings) != nil {
		return windowPreferences{FollowMouse: "false"}
	}
	return settings
}

func (p windowPreferences) savedSize() mygo.Size {
	width, _ := strconv.Atoi(p.Width)
	height, _ := strconv.Atoi(p.Height)
	if width < 200 || height < 200 || width > 32768 || height > 32768 {
		return mygo.Size{}
	}
	return mygo.Size{Width: width, Height: height}
}

func scaledSize(width, height int, scale float64) mygo.Size {
	return mygo.Size{Width: int(math.Round(float64(width) * scale)), Height: int(math.Round(float64(height) * scale))}
}
