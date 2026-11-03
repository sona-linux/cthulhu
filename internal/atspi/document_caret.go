package atspi

import "unicode/utf8"

// DocumentCaretUnit selects the AT-SPI text granularity for virtual browsing.
type DocumentCaretUnit uint8

const (
	DocumentCaretCharacter DocumentCaretUnit = iota + 1
	DocumentCaretWord
	DocumentCaretLine
	DocumentCaretLineRemainder
	// DocumentCaretBrailleLine preserves native spacing for display offsets.
	DocumentCaretBrailleLine
	// DocumentCaretCharacters returns a bounded block of raw characters for
	// whitespace traversal. It does not normalize spaces or query line geometry.
	DocumentCaretCharacters
)

func (unit DocumentCaretUnit) Valid() bool {
	return unit >= DocumentCaretCharacter && unit <= DocumentCaretCharacters
}

type DocumentCaretText struct {
	TextAttributeRuns []TextAttributeRun
	Start             int
	End               int
	Text              string
	RawText           string
	Misspelled        bool
	// Expanded reports that embedded-object placeholders in Text were
	// replaced by their descendant text. Start, End, selections, attribute
	// runs, and RawText still describe the unexpanded native line, so
	// native offsets no longer map one-to-one into Text.
	Expanded                     bool
	CharacterCount               int
	SelectionStart, SelectionEnd int
	// Bounds describe this native line, including offscreen document text.
	Bounds Rectangle
}

func documentCaretCharacter(value string) string {
	if value == "" {
		return ""
	}
	character, _ := utf8.DecodeRuneInString(value)
	return string(character)
}
