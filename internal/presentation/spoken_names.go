// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package presentation

import (
	"strconv"

	"git.stormux.org/storm/cthulhu/internal/i18n"
)

// Role and state names are identifiers throughout Cthulhu: sound cues,
// Braille, review and verbosity rules compare them in English. Translate them
// only when the final speech is built, with the functions below. Each case
// calls i18n.T with a literal so the catalog tool extracts it.

// SpokenRole returns the speech for an AT-SPI role name. Anything else,
// such as an application's own role text, is returned unchanged.
func SpokenRole(role string) string {
	switch role {
	case "accelerator label":
		return i18n.T("accelerator label")
	case "alert":
		return i18n.T("alert")
	case "animation":
		return i18n.T("animation")
	case "application":
		return i18n.T("application")
	case "arrow":
		return i18n.T("arrow")
	case "article":
		return i18n.T("article")
	case "audio":
		return i18n.T("audio")
	case "autocomplete":
		return i18n.T("autocomplete")
	case "block quote":
		return i18n.T("block quote")
	case "button":
		return i18n.T("button")
	case "calendar":
		return i18n.T("calendar")
	case "canvas":
		return i18n.T("canvas")
	case "caption":
		return i18n.T("caption")
	case "chart":
		return i18n.T("chart")
	case "check box":
		return i18n.T("check box")
	case "check menu item":
		return i18n.T("check menu item")
	case "color chooser":
		return i18n.T("color chooser")
	case "column header":
		return i18n.T("column header")
	case "combo box":
		return i18n.T("combo box")
	case "comment":
		return i18n.T("comment")
	case "content deletion":
		return i18n.T("content deletion")
	case "content insertion":
		return i18n.T("content insertion")
	case "date editor":
		return i18n.T("date editor")
	case "definition":
		return i18n.T("definition")
	case "description list":
		return i18n.T("description list")
	case "description term":
		return i18n.T("description term")
	case "description value":
		return i18n.T("description value")
	case "desktop frame":
		return i18n.T("desktop frame")
	case "desktop icon":
		return i18n.T("desktop icon")
	case "dial":
		return i18n.T("dial")
	case "dialog":
		return i18n.T("dialog")
	case "directory pane":
		return i18n.T("directory pane")
	case "document email":
		return i18n.T("document email")
	case "document frame":
		return i18n.T("document frame")
	case "document presentation":
		return i18n.T("document presentation")
	case "document spreadsheet":
		return i18n.T("document spreadsheet")
	case "document text":
		return i18n.T("document text")
	case "document web":
		return i18n.T("document web")
	case "drawing area":
		return i18n.T("drawing area")
	case "editbar":
		return i18n.T("editbar")
	case "embedded":
		return i18n.T("embedded")
	case "entry":
		return i18n.T("entry")
	case "file chooser":
		return i18n.T("file chooser")
	case "filler":
		return i18n.T("filler")
	case "focus traversable":
		return i18n.T("focus traversable")
	case "font chooser":
		return i18n.T("font chooser")
	case "footer":
		return i18n.T("footer")
	case "footnote":
		return i18n.T("footnote")
	case "form":
		return i18n.T("form")
	case "frame":
		return i18n.T("frame")
	case "glass pane":
		return i18n.T("glass pane")
	case "grouping":
		return i18n.T("grouping")
	case "header":
		return i18n.T("header")
	case "heading":
		return i18n.T("heading")
	case "html container":
		return i18n.T("html container")
	case "icon":
		return i18n.T("icon")
	case "image":
		return i18n.T("image")
	case "image map":
		return i18n.T("image map")
	case "info bar":
		return i18n.T("info bar")
	case "input method window":
		return i18n.T("input method window")
	case "internal frame":
		return i18n.T("internal frame")
	case "label":
		return i18n.T("label")
	case "landmark":
		return i18n.T("landmark")
	case "layered pane":
		return i18n.T("layered pane")
	case "level bar":
		return i18n.T("level bar")
	case "link":
		return i18n.T("link")
	case "list":
		return i18n.T("list")
	case "list box":
		return i18n.T("list box")
	case "list item":
		return i18n.T("list item")
	case "log":
		return i18n.T("log")
	case "mark":
		return i18n.T("mark")
	case "marquee":
		return i18n.T("marquee")
	case "math":
		return i18n.T("math")
	case "math fraction":
		return i18n.T("math fraction")
	case "math root":
		return i18n.T("math root")
	case "menu":
		return i18n.T("menu")
	case "menu bar":
		return i18n.T("menu bar")
	case "menu item":
		return i18n.T("menu item")
	case "notification":
		return i18n.T("notification")
	case "option pane":
		return i18n.T("option pane")
	case "page":
		return i18n.T("page")
	case "page tab":
		return i18n.T("page tab")
	case "page tab list":
		return i18n.T("page tab list")
	case "panel":
		return i18n.T("panel")
	case "paragraph":
		return i18n.T("paragraph")
	case "password text":
		return i18n.T("password text")
	case "popup menu":
		return i18n.T("popup menu")
	case "progress bar":
		return i18n.T("progress bar")
	case "push button":
		return i18n.T("push button")
	case "push button menu":
		return i18n.T("push button menu")
	case "radio button":
		return i18n.T("radio button")
	case "radio menu item":
		return i18n.T("radio menu item")
	case "rating":
		return i18n.T("rating")
	case "redundant object":
		return i18n.T("redundant object")
	case "root pane":
		return i18n.T("root pane")
	case "row header":
		return i18n.T("row header")
	case "ruler":
		return i18n.T("ruler")
	case "scroll bar":
		return i18n.T("scroll bar")
	case "scroll pane":
		return i18n.T("scroll pane")
	case "section":
		return i18n.T("section")
	case "separator":
		return i18n.T("separator")
	case "slider":
		return i18n.T("slider")
	case "spin button":
		return i18n.T("spin button")
	case "split pane":
		return i18n.T("split pane")
	case "static":
		return i18n.T("static")
	case "status bar":
		return i18n.T("status bar")
	case "subscript":
		return i18n.T("subscript")
	case "suggestion":
		return i18n.T("suggestion")
	case "superscript":
		return i18n.T("superscript")
	case "switch":
		return i18n.T("switch")
	case "table":
		return i18n.T("table")
	case "table cell":
		return i18n.T("table cell")
	case "table column header":
		return i18n.T("table column header")
	case "table row":
		return i18n.T("table row")
	case "table row header":
		return i18n.T("table row header")
	case "tearoff menu item":
		return i18n.T("tearoff menu item")
	case "terminal":
		return i18n.T("terminal")
	case "text":
		return i18n.T("text")
	case "text frame":
		return i18n.T("text frame")
	case "timer":
		return i18n.T("timer")
	case "title bar":
		return i18n.T("title bar")
	case "toggle button":
		return i18n.T("toggle button")
	case "tool bar":
		return i18n.T("tool bar")
	case "tool tip":
		return i18n.T("tool tip")
	case "tree":
		return i18n.T("tree")
	case "tree item":
		return i18n.T("tree item")
	case "tree table":
		return i18n.T("tree table")
	case "unknown":
		return i18n.T("unknown")
	case "video":
		return i18n.T("video")
	case "viewport":
		return i18n.T("viewport")
	case "visited link":
		return i18n.T("visited link")
	case "window":
		return i18n.T("window")
	}
	return role
}

// SpokenState returns the speech for one of Cthulhu's state names. Unknown
// values are returned unchanged.
func SpokenState(state string) string {
	switch state {
	case "busy":
		return i18n.T("busy")
	case "checked":
		return i18n.T("checked")
	case "collapsed":
		return i18n.T("collapsed")
	case "editable":
		return i18n.T("editable")
	case "expanded":
		return i18n.T("expanded")
	case "grayed":
		return i18n.T("grayed")
	case "has popup":
		return i18n.T("has popup")
	case "invalid entry":
		return i18n.T("invalid entry")
	case "multi-select":
		return i18n.T("multi-select")
	case "not checked":
		return i18n.T("not checked")
	case "not pressed":
		return i18n.T("not pressed")
	case "not selected":
		return i18n.T("not selected")
	case "off":
		return i18n.T("off")
	case "on":
		return i18n.T("on")
	case "partially checked":
		return i18n.T("partially checked")
	case "pressed":
		return i18n.T("pressed")
	case "read only":
		return i18n.T("read only")
	case "required":
		return i18n.T("required")
	case "selected":
		return i18n.T("selected")
	}
	return state
}

// SpokenStates translates each state name in order.
func SpokenStates(states []string) []string {
	spoken := make([]string, 0, len(states))
	for _, state := range states {
		spoken = append(spoken, SpokenState(state))
	}
	return spoken
}

// ARIA role tokens are identifiers. Translate the known landmark labels,
// while preserving a provider's unfamiliar role token as received.
func spokenLandmark(role string) string {
	switch role {
	case "banner":
		return i18n.T("banner landmark")
	case "complementary":
		return i18n.T("complementary landmark")
	case "contentinfo":
		return i18n.T("contentinfo landmark")
	case "form":
		return i18n.T("form landmark")
	case "main":
		return i18n.T("main landmark")
	case "navigation":
		return i18n.T("navigation landmark")
	case "region":
		return i18n.T("region landmark")
	case "search":
		return i18n.T("search landmark")
	}
	return i18n.Format("{0} landmark", role)
}

// PositionText presents an item's place in its set, such as "3 of 10".
func PositionText(position, size int) string {
	return i18n.Format("{0} of {1}", strconv.Itoa(position), strconv.Itoa(size))
}

func itemCountText(count int) string {
	return i18n.NFormat("{0} item", "{0} items", count, strconv.Itoa(count))
}
