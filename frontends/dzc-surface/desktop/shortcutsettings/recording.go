package shortcutsettings

import "context"

// Record waits for the resident recording mode to stop before returning a chord.
// setMode must outlive lifetime cancellation and bound the two acknowledgements.
func Record(lifetime context.Context, setMode func(bool) error, capture func(context.Context) string) (string, error) {
	if lifetime.Err() != nil {
		return "", nil
	}
	err := setMode(true)
	var chord string
	if err == nil && lifetime.Err() == nil {
		chord = capture(lifetime)
	}

	// A window may close while the start acknowledgement is in flight.
	// A failed or lost acknowledgement can also follow a successful start.
	stopErr := setMode(false)
	if err == nil {
		err = stopErr
	}
	if err != nil || lifetime.Err() != nil {
		chord = ""
	}
	return chord, err
}
