# OCR

`internal/ocr` captures a window, object, desktop or clipboard image in a helper
process and runs `tesseract` on it. `internal/app` owns the OCR session, and
`internal/input/ocr.go` holds its temporary keys.

## Automated checks

`go test ./internal/ocr ./internal/input ./internal/app -run OCR -count=1` needs no
display. The native checks use a private display and accessibility bus. They need
`xvfb-run`, GTK 3 for Python, `xclip`, `tesseract` and its English data:

```sh
go build -o /tmp/cthulhu-ocr ./cmd/cthulhu
export CTHULHU_OCR_CAPTURE_BINARY=/tmp/cthulhu-ocr
python3 tests/native_test_session.py env CTHULHU_NATIVE_OCR=1 CTHULHU_NATIVE_OCR_CAPTURE=1 go test ./internal/ocr -run '^TestNative' -count=1 -v
python3 tests/native_test_session.py env CTHULHU_NATIVE_OCR_REVIEW=1 CTHULHU_NATIVE_OCR_CLICK=1 go test ./internal/platform/xorg -run '^TestNativeOCR' -count=1 -v
python3 tests/native_test_session.py env CTHULHU_NATIVE_OCR_SESSION=1 CTHULHU_NATIVE_OCR_COPY=1 go test ./internal/app -run '^TestNativeOCR' -count=1 -v
python3 tests/native_test_session.py env CTHULHU_NATIVE_OCR_GEOMETRY=1 go test ./internal/atspi -run '^TestNativeOCRProviderGeometry$' -count=1 -v
```

They cover capture, recognition, review and selection in both keyboard layouts,
clicking, copying, and closing when focus moves. `CTHULHU_PREFS_OCR_ONLY=1 python3
tests/native_preferences.py` checks the preferences page.

## Live check

Recognize a window with known text. Review it by line, word and character, copy a
selection, click a word with Enter, scan again, and close with Escape and with Tab.
Confirm that keys reach the program afterwards and that Braille follows the review.
