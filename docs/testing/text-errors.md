# Spelling and grammar feedback

Cthulhu reports errors marked by an application's checker through AT-SPI;
it does not run a dictionary or grammar checker itself. Enable the application's
checker and install its dictionaries where needed.

The Reading preference **Report spelling and grammar errors** uses the existing
`speak-misspelled-indicator` setting, preserving saved profiles. It controls both
error types. **Only speak displayed text** suppresses these annotations.

Word and line navigation scan the spoken native range, including later attribute
runs and embedded browser text objects. Grammar is reported as **grammar error**;
a grammar-only error underline is not classified as a misspelling. Chromium's
combined `invalid=spelling,grammar` marker reports both error types. Native
text-attribute changes inspect the caret's word, or the preceding word when the
caret is on whitespace, so a checker can report a word after a delimiter is typed.
Only changes in the focused editable object or its owned editable descendant are
presented. Repeated updates for the same word are suppressed. Provider work stays
on the GLib owner with bounded run and embedded-child traversal.

The default theme includes `misspelled.wav`, copied unchanged from Fenrir's
`config/sound/default/mispell.wav` (GPL-3.0-or-later project). The Sounds preference
for state sounds controls this cue. Presentation modes behave as follows:

- Speech only: speak **misspelled**.
- Sound and speech: play the cue and speak **misspelled**.
- Sound only: play the cue without speaking **misspelled**. The word or line is
  still read. Disabled/unavailable sounds or a rejected sound batch retain spoken
  feedback. Grammar retains speech because it has no separate sound.

Say All retains spoken control roles and states. Its proofing cues are delivered
as reading reaches the affected line, rather than playing for unread lines in
advance. Interruption cancels remaining reading and cues. Character navigation
retains its existing character/phonetic behavior; error annotations accompany
word/line navigation and checker updates.

## Automated checks

Run with the pinned shared module, outside a local Go workspace:

```sh
GOWORK=off go test ./internal/atspi ./internal/presentation ./internal/review ./internal/app ./internal/sound -count=1
GOWORK=off CTHULHU_NATIVE_BROWSER_TESTS=text-errors python3 tests/native_browser.py
GOWORK=off CTHULHU_NATIVE_TEXT_ERRORS=1 python3 tests/native_firefox.py
```

The private Brave proof checks explicit spelling/grammar spans on child Text
objects and their parent editor. The Firefox proof uses its actual spell checker
and verifies delivery of a spelling attribute-change event after Space. It needs
an installed English dictionary. The tested Firefox build does not expose the
fixture's `aria-invalid` spelling/grammar spans as AT-SPI text attributes; that
fixture cannot prove native Firefox grammar reporting. Grammar markers are
covered by parser/presentation regressions and the Brave native proof.

Sound decoding uses a test sink and produces no audible output. These checks do
not replace listening, physical keyboard or Braille acceptance.

## Application acceptance

After reviewing and building the changes, with replacement of the active reader
separately authorized:

1. In Brave/Chromium and Firefox, enable spell checking in a textarea and a rich
   editor. Type a clearly incorrect word followed by Space. Confirm one spelling
   indicator after the checker marks it, without rereading the whole field.
2. Read marked and unmarked words with Control+Left/Right, and read lines whose
   first word is correct but a later word is marked. Repeat in browse mode and
   focus mode; check both forward and backward movement. Verify normal character
   reading, typing echo, selections, focus transitions and password privacy.
3. In an application or browser checker that exposes grammar markers, read a
   grammar-only error and a combined spelling/grammar error. Confirm **grammar
   error**, and no spelling sound for a grammar-only error.
4. Exercise all three presentation modes, disabled state sounds and a theme
   without `misspelled.wav`. Confirm that sound-only omits the spoken spelling
   indicator when the sound is available, and unavailable cues preserve speech.
5. Start Say All across clean and marked lines, then interrupt before a later
   marked line. Confirm cue timing and that unread lines produce no cue.
6. With a physical Braille display, confirm spelling marks and cursor placement
   still follow native character offsets, including rich-editor child spans.
