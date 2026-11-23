// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
package tentaclewire

// Automation is a bounded sequence for the application owning this command.
// Coordinates are ten-thousandths of the foreground client rectangle.
type Automation struct {
	Actions []AutomationAction `json:"actions"`
}
type AutomationAction struct {
	Kind         string `json:"kind"`
	X            int    `json:"x,omitempty"`
	Y            int    `json:"y,omitempty"`
	Button       int    `json:"button,omitempty"`
	Modifier     string `json:"modifier,omitempty"`
	Steps        int    `json:"steps,omitempty"`
	Milliseconds int    `json:"milliseconds,omitempty"`
}

func ValidAutomation(value Automation) bool {
	if len(value.Actions) == 0 || len(value.Actions) > 16 {
		return false
	}
	delay := 0
	for index, a := range value.Actions {
		if a.Kind == "ocr-route" && index != 0 || a.Kind == "ocr-scan" && index != len(value.Actions)-1 {
			return false
		}
		clean := a
		switch a.Kind {
		case "move", "drag":
			if a.Kind == "drag" {
				if a.Milliseconds < 0 || a.Milliseconds > 1000 {
					return false
				}
				delay += 2 * a.Milliseconds
				clean.Milliseconds = 0
			}
			if a.X < 0 || a.X > 10000 || a.Y < 0 || a.Y > 10000 {
				return false
			}
			clean.X, clean.Y = 0, 0
		case "click":
			if a.Button != 1 && a.Button != 3 {
				return false
			}
			if a.Modifier != "" && a.Modifier != "control" && a.Modifier != "shift" {
				return false
			}
			if a.Milliseconds < 0 || a.Milliseconds > 1000 {
				return false
			}
			delay += a.Milliseconds
			clean.Milliseconds = 0
			clean.Button, clean.Modifier = 0, ""
		case "scroll":
			if a.Steps == 0 || a.Steps < -100 || a.Steps > 100 {
				return false
			}
			if a.Milliseconds < 0 || a.Milliseconds > 1000 {
				return false
			}
			count := a.Steps
			if count < 0 {
				count = -count
			}
			delay += (count - 1) * a.Milliseconds
			clean.Milliseconds = 0
			clean.Steps = 0
		case "delay":
			if a.Milliseconds < 1 || a.Milliseconds > 1000 {
				return false
			}
			delay += a.Milliseconds
			clean.Milliseconds = 0
		case "ocr-route", "ocr-dismiss", "ocr-scan", "tone":
		default:
			return false
		}
		clean.Kind = ""
		if clean != (AutomationAction{}) {
			return false
		}
	}
	return delay <= 2000
}
