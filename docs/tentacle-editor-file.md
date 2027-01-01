# Editors and file controls in Tentacle forms

Transient interaction forms can use two more control kinds:

- `kind: 5`, an editor: multiline text. Enter inserts a newline,
  Ctrl+Tab inserts a tab, and Tab or Shift+Tab leave it. Ctrl+Enter submits
  the form with the editor's ID as `activated`, as Enter does in an entry.
  Give the form a button too, for users who do not know Ctrl+Enter. Pasted
  text keeps its newlines and tabs. `max_length` defaults to, and may not
  exceed, 16,384 characters.
  `text` may hold newlines and tabs but no other control characters.
- `kind: 6`, a file control: holds a path chosen in the reader's file
  browser. Enter or Space opens the browser; Delete clears the path. The
  submitted `values[id].text` is the absolute path, or empty.

A file control may list `filters`, which become a "Files of type" combo box
in the browser. The first filter is selected when it opens. Patterns are
case-insensitive shell patterns and may not contain a slash. The browser
always adds "All files" last, so the user keeps the final choice; typed names
are never filtered. A Tentacle must still handle any file the user picks.

```go
tentacle.Element{ID: "prompt", Label: "Prompt", Kind: tentacle.Editor, Required: true}
tentacle.Element{ID: "file1", Label: "Attach file 1", Kind: tentacle.File,
    Filters: []tentacle.FileFilter{{Label: "Images", Patterns: []string{"*.png", "*.jpg"}}}}
```

```python
{"id": "prompt", "label": "Prompt", "kind": 5, "required": True}
{"id": "file1", "label": "Attach file 1", "kind": 6,
 "filters": [{"label": "Images", "patterns": ["*.png", "*.jpg"]}]}
```

Limits: up to 32 filters per control, 1 to 64 patterns per filter, labels up
to 1,024 bytes and patterns up to 256 bytes. Neither kind may be secret, and
neither is allowed on persistent preference pages.

Interactive commands (`interaction: true`) now accept arguments up to 48 KiB,
the limit reader commands already had, so an editor's text fits in the
submission. If a submission still encodes past that limit, the reader says
"The text is too long to send" and keeps the form open so the user can edit
the text and try again.

Explicit clipboard writes support up to 48 KiB of UTF-8 text, subject to the
same 64 KiB JSON frame limit, so a multiline message can be copied again.

There is no protocol version bump, following the secret entry precedent.
Older readers reject the unknown kind or property, so the whole form fails
rather than showing the wrong control. A Tentacle that gets no form should
tell the user to update Cthulhu, not retry with an ordinary entry.

## Verification

```sh
go test -race ./internal/tentaclewire -count=1
go test -race ./internal/tentacle -run 'TestSDKSecretFormConformance|TestReader' -count=1
go test ./internal/app -run TestEditorSubmissionFits -count=1
```

The browser and editor behavior is tested in the common module's
`internalui` package.
