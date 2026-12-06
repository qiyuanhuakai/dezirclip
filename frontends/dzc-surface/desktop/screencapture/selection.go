package screencapture

import (
	"slices"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

// Capabilities describes which operations can complete a capture for this Host.
type Capabilities struct {
	Available, Region, SaveToHistory bool
}

func FromMethods(methods []string) Capabilities {
	has := func(method protocol.Method) bool { return slices.Contains(methods, string(method)) }
	canCopy := has(protocol.MethodDesktopScreenFinish)
	canSave := has(protocol.MethodDesktopScreenSave)
	available := has(protocol.MethodDesktopScreenBegin) && (canCopy || canSave)
	return Capabilities{
		Available: available, Region: available && has(protocol.MethodDesktopScreenCrop),
		SaveToHistory: available && !canCopy,
	}
}

type phase uint8

const (
	preparing phase = iota
	shown
	delivering
)

// Selection is the identity of one capture. It remains valid across the
// resident and region view until completion or cancellation.
type Selection struct {
	full bool
}

func (s *Selection) Full() bool { return s.full }

// Selections owns the ordering of capture actions. Callers serialize its
// transitions on the presentation thread and perform I/O outside it.
type Selections struct {
	active       *Selection
	phase        phase
	queuedRegion bool
}

func (s *Selections) Begin(full, shortcut bool) *Selection {
	if s.active != nil {
		if shortcut && s.active.full && !full {
			s.queuedRegion = true
		}
		return nil
	}
	s.active = &Selection{full: full}
	s.phase = preparing
	return s.active
}

func (s *Selections) Current(selection *Selection) bool {
	return selection != nil && selection == s.active
}

func (s *Selections) Present(selection *Selection) bool {
	if !s.Current(selection) || s.phase != preparing || selection.full {
		return false
	}
	s.phase = shown
	return true
}

func (s *Selections) Submit(selection *Selection) bool {
	if !s.Current(selection) || s.phase != shown {
		return false
	}
	s.phase = delivering
	return true
}

func (s *Selections) Finish(selection *Selection, succeeded bool, authority Authority) (accepted bool, nextRegion *Authority) {
	if !s.Current(selection) {
		return false, nil
	}
	if succeeded && s.queuedRegion && authority.Instance != "" {
		nextRegion = &authority
	}
	s.Cancel()
	return true, nextRegion
}

func (s *Selections) Cancel() {
	s.active = nil
	s.queuedRegion = false
}
