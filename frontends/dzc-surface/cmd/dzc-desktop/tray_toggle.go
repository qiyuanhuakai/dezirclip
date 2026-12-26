package main

// A replacement Host still needs a new resident after recovery, but a cancelled
// presentation must not become an unconditional --show in that new process.
func recoveredActivation(command string) string {
	if command == "" {
		return "minimized"
	}
	switch command {
	case "settings", "search", quickPasteActivation, togglePrivacyActivation, screenshotActivation, regionScreenshotActivation:
		return command
	}
	return "show"
}

// Only the two keyboard destinations need foreground on first presentation.
// The instance id is still verified by the child against the Host handshake.
func mainLaunchArguments(instance, command string) []string {
	args := []string{"--main-window", instance}
	if command == "search" || command == "settings" {
		args = append(args, "--"+command)
	}
	return args
}

func mainLaunchCommand(args []string) (string, bool) {
	if len(args) < 2 || args[0] != "--main-window" || args[1] == "" {
		return "", false
	}
	if len(args) == 2 {
		return "", true
	}
	if command := desktopActivation(args[2:]); command == "search" || command == "settings" {
		return command, true
	}
	return "", false
}

// UI-thread owned. A second tray click cancels a show awaiting Host recovery.
type trayToggleState struct {
	sequence uint64
	pending  bool
}

func (s *trayToggleState) toggle(shown bool) (uint64, bool) {
	s.sequence++
	if shown || s.pending {
		s.pending = false
		return 0, true
	}
	s.pending = true
	return s.sequence, false
}

func (s *trayToggleState) accept(sequence uint64) bool {
	if !s.pending || s.sequence != sequence {
		return false
	}
	s.pending = false
	return true
}

func (s *trayToggleState) cancel() { s.sequence++; s.pending = false }
