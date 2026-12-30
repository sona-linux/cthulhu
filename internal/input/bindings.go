// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package input

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// An override replaces all shortcuts for one command in one layout and scope.
// An empty Keys slice disables it; removing the override restores defaults.
type BindingOverride struct {
	Layout      KeyboardLayout `toml:"layout"`
	Scope       string         `toml:"scope"`
	Command     Command        `toml:"command"`
	Keys        []string       `toml:"keys"`
	Application string         `toml:"-"` // Runtime Tentacle selector; never persisted.
}

type BindingRow struct {
	Scope       string
	Command     Command
	Label       string
	Keys        string
	DefaultKeys string
}

func CloneBindingOverrides(overrides []BindingOverride) []BindingOverride {
	if len(overrides) == 0 {
		return nil
	}
	copy := append([]BindingOverride{}, overrides...)
	for i := range copy {
		copy[i].Keys = append([]string{}, overrides[i].Keys...)
	}
	return copy
}

// yieldsDefault reports commands added after users could assign their keys. An
// explicit assignment takes such a default instead of conflicting with it.
func yieldsDefault(command Command) bool {
	switch command {
	case PointerLeftClick, PointerRightClick, PointerMoveToItem,
		RepeatSpeech, ToggleLiveRegions, CycleLivePoliteness, ToggleSingleLetters,
		ReadSelectedText, ReadWindow, ReadStatusBar, ReadLinkAddress, ShowElementList,
		DocumentContainerStart, DocumentContainerEnd,
		TableRowStart, TableRowEnd, TableColumnTop, TableColumnBottom, ReadTableRow, ReadTableColumn:
		return true
	}
	_, _, chat := MessageCommandIndex(command)
	return chat
}

func bindingDefaults(layout KeyboardLayout, scope string) CommandBindings {
	global := DefaultCommandBindings(layout)
	if scope == "global" {
		return global
	}
	browse := BrowseCommandBindings(layout)
	for chord := range global {
		delete(browse, chord)
	}
	return browse
}

func CommandLabel(command Command) string {
	if index, copyMessage, ok := MessageCommandIndex(command); ok {
		action := "Review"
		if copyMessage {
			action = "Copy"
		}
		return fmt.Sprintf("%s chat message %d", action, index+1)
	}
	if binding, ok := LookupDocumentList(command); ok {
		return "List " + strings.ToLower(binding.Title)
	}
	switch command {
	case ToggleCommandBypass:
		return "Toggle passing command keys to the application"
	case PresentCurrentLine:
		return "Read the current line"
	case RepeatSpeech:
		return "Repeat the last thing spoken"
	case CopyLastSpeech:
		return "Copy the last thing spoken"
	case ToggleLiveRegions:
		return "Turn live region announcements on or off"
	case CycleLivePoliteness:
		return "Change how the current live region interrupts"
	case ToggleSingleLetters:
		return "Turn single letter navigation on or off"
	case ReadSelectedText:
		return "Read the selected text"
	case ReadWindow:
		return "Read the current window"
	case ReadStatusBar:
		return "Read the status bar"
	case ReadLinkAddress:
		return "Read the address of the current link"
	case ShowElementList:
		return "List links, headings and other page elements"
	case DocumentTableLeft:
		return "Move one table cell left"
	case DocumentTableRight:
		return "Move one table cell right"
	case DocumentTableUp:
		return "Move one table cell up"
	case DocumentTableDown:
		return "Move one table cell down"
	case DocumentTableFirst:
		return "Move to the first cell of the table"
	case DocumentTableLast:
		return "Move to the last cell of the table"
	case TableRowStart:
		return "Move to the first cell of the row"
	case TableRowEnd:
		return "Move to the last cell of the row"
	case TableColumnTop:
		return "Move to the top cell of the column"
	case TableColumnBottom:
		return "Move to the bottom cell of the column"
	case ReadTableRow:
		return "Read the current table row"
	case ReadTableColumn:
		return "Read the current table column"
	case DocumentContainerStart:
		return "Move to the start of the current container"
	case DocumentContainerEnd:
		return "Move past the end of the current container"
	case PresentWindowTitle:
		return "Read the current window title"
	case PresentCellFormula:
		return "Present the formula for the current cell"
	case SetColumnHeadersRow:
		return "Use the current row as Calc column headers"
	case ClearColumnHeadersRow:
		return "Clear Calc column headers"
	case SetRowHeadersColumn:
		return "Use the current column as Calc row headers"
	case ClearRowHeadersColumn:
		return "Clear Calc row headers"
	case PointerLeftClick:
		return "Left click the current item"
	case PointerRightClick:
		return "Right click the current item"
	case PointerMoveToItem:
		return "Move the mouse pointer to the current item"
	case OCRObject:
		return "Recognize object of interest"
	case OCRWindow:
		return "Recognize active window"
	case OCRDesktop:
		return "Recognize desktop"
	case OCRClipboard:
		return "Recognize clipboard image"
	case OCRRefresh:
		return "Refresh OCR result"
	}
	words := strings.Split(string(command), "-")
	if len(words) > 0 && words[0] != "" {
		words[0] = strings.ToUpper(words[0][:1]) + words[0][1:]
	}
	return strings.Join(words, " ")
}

// ResolveCommandBindings removes replaced defaults before inserting any custom
// chords, allowing swaps while rejecting collisions with unchanged commands.
func ResolveCommandBindings(layout KeyboardLayout, browse bool, overrides []BindingOverride) (CommandBindings, error) {
	global := bindingDefaults(layout, "global")
	document := bindingDefaults(layout, "browse")
	applicationKeys := make(map[CommandChord]bool)
	for _, override := range overrides {
		if override.Layout != layout {
			continue
		}
		// Chat and mouse defaults fill unassigned keys. An explicit assignment must
		// keep working when the reader gains a new default shortcut. Do
		// this before inserting any overrides so two explicit assignments
		// still conflict, including overrides of these commands.
		for _, key := range override.Keys {
			chord, err := ParseCommandChord(key)
			if err != nil {
				return nil, err
			}
			if yieldsDefault(global[chord]) {
				delete(global, chord)
			}
			if yieldsDefault(document[chord]) {
				delete(document, chord)
			}
		}
		bindings := global
		if override.Scope == "browse" {
			bindings = document
		}
		for chord, command := range bindings {
			if command == override.Command {
				delete(bindings, chord)
			}
		}
	}
	for _, override := range overrides {
		if override.Layout != layout {
			continue
		}
		bindings := global
		if override.Scope == "browse" {
			bindings = document
		}
		for _, key := range override.Keys {
			chord, err := ParseCommandChord(key)
			if err != nil {
				return nil, err
			}
			if previous := bindings[chord]; previous != "" {
				return nil, fmt.Errorf("%s conflicts with %s", key, CommandLabel(previous))
			}
			bindings[chord] = override.Command
			if override.Application != "" {
				applicationKeys[chord] = true
			}
		}
	}
	for chord, command := range document {
		if applicationKeys[chord] {
			continue
		}
		if previous := global[chord]; previous != "" {
			return nil, fmt.Errorf("%s conflicts with %s in browse mode", FormatCommandChord(chord), CommandLabel(previous))
		}
		if browse {
			global[chord] = command
		}
	}
	return global, nil
}

func ValidateBindingOverrides(overrides []BindingOverride) error {
	if len(overrides) > 256 {
		return fmt.Errorf("too many key binding overrides")
	}
	seen := make(map[string]bool)
	type scopedCommand struct {
		scope   string
		command Command
	}
	known := make(map[KeyboardLayout]map[scopedCommand]bool)
	for _, override := range overrides {
		if override.Layout != DesktopKeyboardLayout && override.Layout != LaptopKeyboardLayout {
			return fmt.Errorf("invalid binding layout")
		}
		if override.Scope != "global" && override.Scope != "browse" {
			return fmt.Errorf("invalid binding scope")
		}
		if known[override.Layout] == nil {
			known[override.Layout] = make(map[scopedCommand]bool)
			for _, row := range BindingRows(override.Layout, nil) {
				known[override.Layout][scopedCommand{row.Scope, row.Command}] = true
			}
		}
		if !known[override.Layout][scopedCommand{override.Scope, override.Command}] {
			return fmt.Errorf("unknown %s command %q", override.Scope, override.Command)
		}
		id := fmt.Sprintf("%d/%s/%s", override.Layout, override.Scope, override.Command)
		if seen[id] {
			return fmt.Errorf("duplicate override for %s", CommandLabel(override.Command))
		}
		seen[id] = true
		if len(override.Keys) > 8 {
			return fmt.Errorf("too many shortcuts for %s", CommandLabel(override.Command))
		}
	}
	for _, layout := range []KeyboardLayout{DesktopKeyboardLayout, LaptopKeyboardLayout} {
		if _, err := ResolveCommandBindings(layout, true, overrides); err != nil {
			return err
		}
	}
	return nil
}

func BindingRows(layout KeyboardLayout, overrides []BindingOverride) []BindingRow {
	var rows []BindingRow
	effective, _ := ResolveCommandBindings(layout, true, overrides)
	for _, scope := range []string{"global", "browse"} {
		groups := make(map[Command][]string)
		for chord, command := range bindingDefaults(layout, scope) {
			groups[command] = append(groups[command], FormatCommandChord(chord))
		}
		if scope == "browse" {
			for _, binding := range DocumentListBindings() {
				if _, exists := groups[binding.Command]; !exists {
					groups[binding.Command] = nil
				}
			}
		}
		if scope == "global" {
			for _, command := range []Command{PresentCellFormula, SetColumnHeadersRow, ClearColumnHeadersRow, SetRowHeadersColumn, ClearRowHeadersColumn, PresentDate, StickyFocusMode, StickyBrowseMode, PresentPreviousNotification, PresentNextNotification, OCRObject, OCRWindow, OCRDesktop, OCRClipboard, CopyLastSpeech} {
				if _, exists := groups[command]; !exists {
					groups[command] = nil
				}
			}
		}
		for command, keys := range groups {
			sort.Strings(keys)
			defaults := strings.Join(keys, "; ")
			for _, override := range overrides {
				if override.Layout == layout && override.Scope == scope && override.Command == command {
					keys = override.Keys
					break
				}
			}
			if yieldsDefault(command) {
				keys = nil
				for chord, bound := range effective {
					if bound == command {
						keys = append(keys, FormatCommandChord(chord))
					}
				}
				sort.Strings(keys)
			}
			rows = append(rows, BindingRow{scope, command, CommandLabel(command), strings.Join(keys, "; "), defaults})
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Scope != rows[j].Scope {
			return rows[i].Scope < rows[j].Scope
		}
		return rows[i].Label < rows[j].Label
	})
	return rows
}

var namedKeySymbols = map[string]uint32{
	"Space": 0x20, "Tab": 0xff09, "Return": 0xff0d, "Escape": 0xff1b,
	"BackSpace": 0xff08, "Delete": 0xffff, "Home": 0xff50, "End": 0xff57,
	"Left": 0xff51, "Up": 0xff52, "Right": 0xff53, "Down": 0xff54,
	"Page_Up": 0xff55, "Page_Down": 0xff56, "Pause": 0xff13, "Print": 0xff61,
	"KP_Enter": 0xff8d, "KP_Home": 0xff95, "KP_Left": 0xff96, "KP_Up": 0xff97,
	"KP_Right": 0xff98, "KP_Down": 0xff99, "KP_Page_Up": 0xff9a, "KP_Page_Down": 0xff9b,
	"KP_End": 0xff9c, "KP_Begin": 0xff9d, "KP_Delete": 0xff9f,
	"KP_Multiply": 0xffaa, "KP_Add": 0xffab, "KP_Separator": 0xffac,
	"KP_Subtract": 0xffad, "KP_Decimal": 0xffae, "KP_Divide": 0xffaf,
	"semicolon": ';', "plus": '+',
}

func ParseCommandChord(text string) (CommandChord, error) {
	var chord CommandChord
	if len(text) > 128 {
		return chord, fmt.Errorf("shortcut is too long")
	}
	parts := strings.Split(strings.TrimSpace(text), "+")
	for _, part := range parts[:len(parts)-1] {
		switch strings.ToLower(strings.TrimSpace(part)) {
		case "cthulhu":
			if chord.CthulhuModifier {
				return chord, fmt.Errorf("duplicate Cthulhu modifier")
			}
			chord.CthulhuModifier = true
		case "ctrl", "control":
			if chord.Modifiers&4 != 0 {
				return chord, fmt.Errorf("duplicate Control modifier")
			}
			chord.Modifiers |= 4
		case "shift":
			if chord.Modifiers&1 != 0 {
				return chord, fmt.Errorf("duplicate Shift modifier")
			}
			chord.Modifiers |= 1
		case "alt":
			if chord.Modifiers&8 != 0 {
				return chord, fmt.Errorf("duplicate Alt modifier")
			}
			chord.Modifiers |= 8
		case "super":
			if chord.Modifiers&64 != 0 {
				return chord, fmt.Errorf("duplicate Super modifier")
			}
			chord.Modifiers |= 64
		default:
			return chord, fmt.Errorf("unknown modifier %q", part)
		}
	}
	name := strings.TrimSpace(parts[len(parts)-1])
	for key, symbol := range namedKeySymbols {
		if strings.EqualFold(key, name) {
			chord.Symbol = symbol
			return chord, nil
		}
	}
	if len(name) > 1 && (name[0] == 'F' || name[0] == 'f') {
		if number, err := strconv.Atoi(name[1:]); err == nil && number >= 1 && number <= 35 {
			chord.Symbol = uint32(0xffbd + number)
			return chord, nil
		}
	}
	if len(name) == 1 && name[0] >= 33 && name[0] <= 126 {
		chord.Symbol = uint32(strings.ToLower(name)[0])
		return chord, nil
	}
	return chord, fmt.Errorf("unknown key %q; use a letter, function key, or named key such as Space", name)
}

func FormatCommandChord(chord CommandChord) string {
	var parts []string
	if chord.CthulhuModifier {
		parts = append(parts, "Cthulhu")
	}
	for _, modifier := range []struct {
		mask uint16
		name string
	}{{4, "Ctrl"}, {1, "Shift"}, {8, "Alt"}, {64, "Super"}} {
		if chord.Modifiers&modifier.mask != 0 {
			parts = append(parts, modifier.name)
		}
	}
	name := ""
	for key, symbol := range namedKeySymbols {
		if symbol == chord.Symbol {
			name = key
			break
		}
	}
	if name == "" {
		if chord.Symbol >= 0xffbe && chord.Symbol <= 0xffe0 {
			name = fmt.Sprintf("F%d", chord.Symbol-0xffbd)
		} else {
			name = string(rune(chord.Symbol))
		}
	}
	return strings.Join(append(parts, name), "+")
}
