# Browse visual lines

Cthulhu previously made every link and list item a line boundary, even when
several appeared on the same rendered row. The local Orca reference
`src/orca/scripts/web/script_utilities.py:_get_line_contents_at_offset` uses
geometry plus block ancestry. Its `ax_utilities.py:get_nearest_block_ancestor`
treats links and non-grid list items as inline for this purpose.

Cthulhu now lets ordinary links inherit their block and list items inherit
their list. Native text rectangles still determine whether fragments share
a line. Headings, paragraphs, lists, table cells, block sections, hard
newlines, code and editable controls retain their boundaries. Grid list
items stay independent using the captured AT-SPI display attribute. Explicitly
named atomic links and other whole controls retain their existing stops.
The paragraph, heading or other block that opens a list item shares the line of
the item's bullet or number, so `<li><p>Text</p></li>` reads as "• Text" in one
stop. Chromium exposes the marker as its own object and Firefox as the item's
own text. Code blocks stay separate. In Firefox a bullet that the page writes
itself, instead of a list style, also stays separate.
A line break that only ends a row with content is not a stop of its own. Rows
that are really empty stay blank stops, as do blank table cells and everything
in editors. Brave exposes each break as an object, placed at the end of its row;
breaks inside highlighted code have no position, so the text before them
decides. Firefox keeps breaks in the block's text. Skipping a blank line there
continues with the text after it instead of leaving the whole block.
Chromium exposes bold, italic and cited words as sections. As in NVDA, their CSS
display decides: inline ones read with the sentence around them, and block ones
keep their own line. Inline elements that can be clicked keep their own stop, so
each can be activated. The colored parts of one line of highlighted code read
together, and code never joins text outside its block. Padding before closing
punctuation does not add a space.
A block of up to 100 characters reads as one line however narrow the page shows
it; only the page's own line breaks split it. Longer blocks keep the rows of the
screen, except that a word the screen splits, such as `text-to-speech` at a
hyphen, is read whole on the row it starts on. Words over 300 characters and
writing without spaces still split with the screen. Text on a new row with no
space, hyphen or similar before it follows a line break that the page hides from
accessibility, so it starts a new line. Images up to 64 pixels high
that cannot be clicked read on the line of the text before them in their block,
or else the text after them. Other images and all controls keep their own stop.
These rules need the block's CSS display; without it, and in editors, lines keep
the rows of the screen. Lines of code still end at their own line breaks.
A browser scrolls some time after the cursor moves, so rows of one line can be
measured before and after that. They then look like different rows, and part of
the line was skipped, mostly when reading up. After reading a line, its first row
is measured again; if it moved, the line is read again, up to five times in all.
This is a focused improvement, not full parity with Orca's layout policy.

The move owns temporary assembled lines; the retained cursor, activation and
braille routing still use actual objects and native offsets. Say All retains
fragments and their privacy ancestry. Speech coalesces plain spans but keeps
inline link roles, visited states and role sounds, plus heading announcements.

## Automated checks

- Review, AT-SPI, presentation and application package tests.
- `CTHULHU_NATIVE_BROWSER_TESTS=fragments,lists,namedlinks,linkedheadings,document,selection python3 tests/native_browser.py`
- `python3 tests/native_firefox.py`
- `CTHULHU_NATIVE_BROWSER_TESTS=text-flow python3 tests/native_browser.py` and
  `CTHULHU_FIREFOX_TEXT_FLOW=1 python3 tests/native_firefox.py`
- `CTHULHU_NATIVE_BROWSER_TESTS=list-markers,line-breaks python3 tests/native_browser.py`,
  `CTHULHU_FIREFOX_LIST_MARKERS=1 python3 tests/native_firefox.py` and
  `CTHULHU_FIREFOX_LINE_BREAKS=1 python3 tests/native_firefox.py`

The fragments fixture covers adjacent links, text around a link, a horizontal
list, vertical list items, separate headings, reverse navigation, wrapped
spans, code, Say All and native braille routing. Firefox's existing baseline
covers browser navigation and tabs; the new horizontal fixture is tested in
Brave. Tests use private Xvfb/D-Bus sessions without replacing the live reader.

## Live acceptance

1. Quit the current reader with Cthulhu+Q.
2. Press Ctrl+Escape, then Shift+G. These are separate key presses. The second
   rebuilds and launches Cthulhu through `~/devel/cthulhu-go.sh`.
3. Open `file:///home/angus/devel/cthulhu/tests/browser-fragments.html` in the
   browser. In browse mode, press Ctrl+Home, then 3 to reach “Line grouping”.
4. Press Down once: hear First link, Second link and trailing text together,
   with link announcements according to the configured speech/sound settings.
   Down again reads East and West together. Up returns to the full link row.
5. Continue Down: North and South remain separate, followed by Separate
   heading and Final paragraph as separate lines. The browser must stay in
   browse mode and keyboard focus must not jump into an unrelated control.
6. Use K/Shift+K to select individual links and Enter to activate one. Each
   link still targets Split heading. Check Home/End and Left/Right within a
   combined row, then Down to leave that whole row.
7. With braille, confirm the row contains both links; route to characters in
   each link and check the caret and subsequent activation target. Run Say
   All and listen for missing/repeated content and retained link roles.
8. Repeat on the original page in Brave and Firefox. Report exact speech,
   braille content, focused control and keys whose behavior differs. Inspect
   `~/devel/cthulhu-go.log` if anything is unexpected.

Physical keyboard, audible speech and physical braille acceptance remain
pending. Human review and live testing are required before submission.
