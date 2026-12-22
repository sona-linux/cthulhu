package presentation

import (
	"strconv"
	"strings"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/i18n"
	"git.stormux.org/storm/cthulhu/internal/sound"
)

// DocumentLineText mirrors the web script's content presentation: join the
// displayed text for each same-line object and speak common role/state details.
func DocumentLineText(line atspi.DocumentLine) string {
	return DocumentLineTextWithOptions(line, DefaultOptions())
}

func DocumentLineTextWithOptions(line atspi.DocumentLine, options Options) string {
	return DocumentLineSpeechWithOptions(line, options).Text
}

func DocumentLineSpeechWithOptions(line atspi.DocumentLine, options Options) Speech {
	reading := readingOptions(options)
	var parts []string
	seen := make(map[atspi.ObjectID]bool)
	var previous atspi.ObjectID
	var popup string
	type rowKey struct {
		bus, path string
		row       int
	}
	rows := make(map[rowKey]bool)
	for _, content := range line.Contents {
		text := strings.TrimSpace(content.Text)
		if content.Snapshot.Role == "table cell" && content.Snapshot.TableRowText != "" && FullRowEnabled(content.Snapshot, options) {
			key := rowKey{content.Snapshot.BusName, content.Snapshot.TablePath, content.Snapshot.TableRowIndex}
			if key.path != "" {
				if rows[key] {
					continue
				}
				rows[key] = true
			}
			text = content.Snapshot.TableRowText
		}
		if text == "" {
			text = strings.TrimSpace(content.Snapshot.Name)
		}
		if reading.OnlySpeakDisplayedText {
			appendPart(&parts, text)
			continue
		}
		id := content.Snapshot.ID()
		if id != previous {
			appendPart(&parts, popup)
			popup = ""
		}
		previous = id
		if seen[id] {
			appendPart(&parts, text)
			continue
		}
		_, roleCue := roleSoundCue(content.Snapshot, options)
		_, stateCue := stateSoundCue(content.Snapshot, options)
		role := lineRole(content.Snapshot)
		if options.SpeechVerbosityLevel == 0 && (role == "icon" || role == "canvas") {
			role = ""
		}
		if (roleCue || stateCue) && options.RoleSoundPresentation == "sound_only" {
			role = ""
		}
		role = SpokenRole(role)
		if reading.SpeakRoleBeforeContent {
			appendPart(&parts, role)
		}
		appendPart(&parts, text)
		if !reading.SpeakRoleBeforeContent {
			appendPart(&parts, role)
		}
		states := controlStates(content.Snapshot)
		if stateCue && options.RoleSoundPresentation == "sound_only" {
			states = removeReplacedState(states)
		}
		for _, state := range states {
			appendPart(&parts, SpokenState(state))
		}
		appendPart(&parts, controlValue(content.Snapshot))
		for _, indicator := range TextErrorIndicators(content.Snapshot, options) {
			appendPart(&parts, indicator)
		}
		// A control can contribute several consecutive ranges to this line.
		// Speak the optional hint once, after its final range.
		if options.SpeechVerbosityLevel != 0 && presentsPopupState(content.Snapshot) {
			popup = SpokenState("has popup")
		}
		seen[id] = true
	}
	appendPart(&parts, popup)
	if len(parts) == 0 {
		if !options.SpeakBlankLines {
			return Speech{}
		}
		return Speech{Text: i18n.T("blank")}
	}
	return SpeechWithOptions(parts, options)
}

// A text object can contribute several ranges to a visual line. Present its
// role and state sounds once, in document order.
func DocumentLineSoundCues(line atspi.DocumentLine, options Options) []sound.Cue {
	var cues []sound.Cue
	seen := make(map[atspi.ObjectID]bool)
	for _, content := range line.Contents {
		id := content.Snapshot.ID()
		if !seen[id] {
			cues = append(cues, SoundCues(content.Snapshot, options)...)
			seen[id] = true
		}
	}
	return cues
}

func appendPart(parts *[]string, part string) {
	if part == "" {
		return
	}
	*parts = append(*parts, part)
}

// Keep this deliberately small: line reading presents displayed text plus
// the role/state details Python's web generator keeps for common content.
func lineRole(snapshot atspi.Snapshot) string {
	switch snapshot.Role {
	case "heading":
		if snapshot.HeadingLevel > 0 {
			return i18n.Format("heading level {0}", strconv.Itoa(snapshot.HeadingLevel))
		}
		return "heading"
	case "link":
		if snapshot.Visited {
			return "visited link"
		}
		return "link"
	case "footer", "form", "label", "menu item", "paragraph", "section",
		"redundant object", "unknown", "table cell", "text", "static",
		"content suggestion", "list item", "list", "document frame",
		"document web", "alert", "row header", "toggle button":
		return ""
	}
	return snapshot.Role
}
