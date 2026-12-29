package application

import (
	"context"
	"github.com/MoeForge/moego/json"
	"strconv"
	"time"
)

// WindowPreferences is the subset of a Host snapshot used for startup and idle expiry.
type WindowPreferences struct {
	IdleDestroy string `json:"app.idle_destroy_enabled"`
	IdleSeconds string `json:"app.idle_destroy_seconds"`
	EdgeDocking string `json:"app.edge_docking"`
	FollowMouse string `json:"app.follow_mouse"`
	Width       string `json:"app.window_width"`
	Height      string `json:"app.window_height"`
}

func (r LibraryReader) WindowPreferences(ctx context.Context) WindowPreferences {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	values, err := r.CurrentPreferencesJSON(ctx)
	var settings WindowPreferences
	if err != nil || json.Unmarshal(values, &settings) != nil {
		return WindowPreferences{FollowMouse: "false"}
	}
	return settings
}

func (p WindowPreferences) SavedSize() (int, int) {
	width, _ := strconv.Atoi(p.Width)
	height, _ := strconv.Atoi(p.Height)
	if width < 200 || height < 200 || width > 32768 || height > 32768 {
		return 0, 0
	}
	return width, height
}
