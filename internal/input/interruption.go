package input

import "git.stormux.org/storm/screenreader-common/interruption"

// Speech interruption settings and key lists are shared with Fenrir through
// screenreader-common, so the same choice interrupts on the same keys.
type InterruptionSettings = interruption.Settings

const (
	InterruptAllKeys    = interruption.All
	InterruptCommonKeys = interruption.Common
	InterruptCustomKeys = interruption.Custom
	MaxInterruptionKeys = interruption.MaxKeys
)

// ShouldInterrupt applies the shared policy to a key press or repeat. Reader
// commands retain their own explicit cancellation.
func ShouldInterrupt(settings InterruptionSettings, event Event) bool {
	return event.Pressed && settings.ShouldInterrupt(event.Name)
}
