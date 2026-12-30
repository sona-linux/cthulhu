# Repository Guidelines

## CRITICAL: Init-System Independence

Cthulhu must never depend on a specific Linux init system or service manager. This applies to the reader, Tentacles, process supervision, installation, packaging, and required tests. Do not require systemd, `systemd-run`, `systemctl`, or a systemd user manager. Use init-independent Linux interfaces and detect the capabilities actually available. Cthulhu and its Tentacles must work on non-systemd distributions, including Artix.

## CRITICAL: Act on Key Down

Commands act and speak when a key goes down, not when it comes up. Waiting for release makes the reader feel slow even when it is fast. Act on key up only when there is no other way, or when the feature itself is about the release, such as a modifier tapped alone. If a side effect must wait for held keys, such as a mouse click, typing into an application, or replacing keyboard grabs, speak on key down and let only that side effect wait. Say why in a comment wherever code waits for a release.

## Before Starting a Fix or Feature

Inspect `git status --short --branch`, confirm the intended branch and upstream, and complete `git pull --ff-only` before starting implementation. If local and upstream commits have diverged, resolve that divergence with a normal merge before proceeding; never discard local work to make the pull succeed. If a merge or rebase is already in progress, finish it first. Preserve uncommitted changes and diagnostic files; do not automatically stash, reset, or clean them.

On every branch other than `testing` or `master`, also fetch the maintained repository's latest `testing` branch and merge it into the working branch. With the maintained repository configured as `origin`, use `git fetch origin` followed by `git merge origin/testing`. Resolve conflicts, run the relevant checks, and finish any merge commit before starting the new work. An unresolved or failed synchronization blocks implementation. Do not merge `testing` into `master` as part of this preparation; release integration is separate.

After synchronization, check whether the reported issue still exists and inspect recent changes before implementing a fix. Another contributor may already have fixed it. See [the contributor synchronization procedure](CONTRIBUTING.md#update-your-branch-before-starting-work), including instructions for a new branch without an upstream.

## Project Structure & Module Organization

Cthulhu is a Go Linux screen reader. `cmd/` contains executables; `internal/` owns reader subsystems. Embedded audio lives in `assets/sounds/`, Tentacle libraries in `sdk/`, native harnesses in `tests/`, and parity records in `testdata/`. Go tests sit beside implementation files. Arch packaging lives in `distro-packages/Arch-Linux/cthulhu-git/`.

Touch screen support lives in `internal/touch` (gesture recognizer), `internal/platform/evdev` (direct touch screen input with `EVIOCGRAB`; needs the `input` group), `internal/platform/xorg/touch*` (window lookup and activation clicks) and `internal/app/touch.go` (service). Read [touch support](docs/touch-support.md) for its design, status, test procedure and running log before changing it, and update that file when touch behavior changes.

Reader-independent Go code shared with Fenrir lives in
`git.stormux.org/storm/screenreader-common`; check it before duplicating pure
data or behavior. Shared packages own the emoji catalog, internal interaction
toolkit, Speech Dispatcher client and language matching, date/time formatting,
phonetic spelling alphabet, tone generation, and hardware synthesizer protocols and serial/USB transport.
Change shared behavior and its unit tests in the common module. Reader integration
tests, device ownership, queues, playback, and presentation remain here.
Every reader form runs on the common `internalui` toolkit directly. Core forms
build an `internalui.Form` and open it with `internalUI.OpenUI`. Tentacle forms
arrive as `tentaclewire.Form` (the element JSON Tentacles send), which
`tentaclewire.NewSession` validates against the external limits and converts;
`tentaclewire.SubmissionValues` maps results back. That JSON is the Tentacle
wire format and must not change silently. Change control behavior and its model
tests in the common module. Keep Cthulhu's picker form,
AT-SPI insertion, clipboard choice, speech, and Braille integration here. For
shared changes, test the common package, tag a version, and update the pinned
module in `go.mod`; keep local `go.work` or `replace` paths out of commits.
The common module, Fenrir and Cthulhu share the Go 1.27.2 minimum; raise it in all three together.

## Build, Test, and Development Commands

Use Go 1.27.2 or newer with CGO and development libraries listed by the Arch `PKGBUILD`.
The DuckDB debug-log sink is optional and behind the `duckdb` build tag.
Normal builds, tests and the lint gate do not need DuckDB; only work on that
feature needs its headers.

- `go build -o build/cthulhu ./cmd/cthulhu`: build the reader.
- `go build -tags brlapi -o build/cthulhu-braille ./cmd/cthulhu-braille`: build the Braille helper.
- `go build -tags duckdb -o build/cthulhu ./cmd/cthulhu`: build the reader with `--debug-db` DuckDB debug-log support (needs duckdb headers at build time only; libduckdb is dlopen'ed at runtime and is an optional package dependency; test with `go test -tags duckdb ./internal/logging/ ./cmd/cthulhu/`). Packaged builds exclude `--debug-db`; build with `-tags duckdb` and the DuckDB headers to enable it.
- `go build -o build/cthulhu-input-helper ./cmd/cthulhu-input-helper`: build the remote input helper; install it beside the reader for incoming keyboard control.
- `go test ./... -count=1`: run default tests; native cases may skip.
- `go test -tags brlapi ./... -count=1`: run packaging checks.
- `go vet ./...`: check common Go errors.
- `golangci-lint run ./...`: run the configured lint gate (`.golangci.yml`, v2 schema; the brlapi build tag is set there; keep the linter built with a Go at least as new as the project toolchain or it reports typecheck garbage). When changing the DuckDB sink, also run `golangci-lint run --build-tags duckdb ./...`.
- `python3 tests/check_speech.py`: build all commands with `brlapi` and `CGO_CFLAGS`/`CGO_CXXFLAGS` extended by `-Wformat -Werror`, then run required speech regressions with `GOWORK=off`. Run before submission; fix native warnings rather than suppressing them. The pre-push hook runs this against each committed tip.
- `go run ./cmd/parityledger validate testdata/parity-ledger.csv`: validate parity records.
- `go run ./tools/translations check`: confirm `internal/i18n/locale/cthulhu.pot` is current and catalogs are complete (needs GNU gettext); `update` regenerates it after message changes.
- `./build/cthulhu --check-config`: validate settings; `./build/cthulhu` starts the reader.

## Coding Style & Naming Conventions

Follow Go conventions: `gofmt -s`, Effective Go, and Go Code Review Comments. Exported names are PascalCase and unexported names are camelCase, including functions and methods; do not use snake_case identifiers. Packages are lowercase, and initialisms keep one case (`ID`, `URL`). Run `go vet ./...` and `golangci-lint run ./...` before submitting. Preserve license headers. Follow existing Python conventions; run `shellcheck` for edited shell scripts. Keep complete user-facing messages separate from internal identifiers and preserve deliberate speech/Braille segmentation.

## Behavior & Accessibility Safeguards

Read [CONTRIBUTING.md](CONTRIBUTING.md) for detailed safeguards. Compare accepted behavior with Python on `legacy`; use current Orca as the primary reference for Mozilla and LibreOffice support. Follow [LIBREOFFICE_SUPPORT.md](LIBREOFFICE_SUPPORT.md) for Office integration boundaries. Preserve unrelated work and active diagnostic logs; obtain authorization before replacing a running reader.

Fix regressions in the shared subsystem when appropriate. Identify state ownership, lifetime, reset, and cancellation; keep native callbacks and input/focus handling bounded. Keep Tentacles external and responsive.

X11/Xorg is the primary supported display environment. Wayland support is secondary and must not regress Xorg behavior. Xorg regressions are critical blockers for merging and release. If a Wayland change cannot preserve Xorg correctness, defer that change. Use capability checks and graceful degradation for Wayland support.

Prefer core Go implementations for features users expect from the reader itself; use Tentacles for extensions.

Expose GUI controls through accessibility APIs. Keep outer preferences combo widgets `can-focus=False`; verify Tab/Shift+Tab, popup selection, and Apply/reload. Validate versioned TOML settings through persistence and runtime consumption. Protect passwords; redact private debug output before sharing.

## Testing Guidelines

Use Go's `testing` package, `*_test.go`, and `TestBehavior` functions. Start with the affected package. Use deterministic synchronization and generic fixtures. Native checks need their relevant harness, such as `python3 tests/native_atspi.py`. Specify a 24-bit Xvfb screen for Qt fixtures: Slint's `xvfb-run` defaults to 8-bit, which can crash Qt text-cursor painting. No numeric coverage target is configured. Report automated, installed-binary, physical-input, audible-speech, and Braille-display checks separately.

Keep tests, native harnesses, and fixtures current with each behavior change. Add regression coverage for fixes and new behavior where existing tests do not exercise them. Review affected expectations against the intended behavior, including plausible regressions, and run the relevant existing and updated tests before committing. Verify that required native tests actually ran.

Keep translations current in the same change. Wrap new or changed translatable messages with the appropriate `i18n` functions, preserving complete messages, placeholders, and deliberate speech/Braille wording. Run `GOWORK=off go run ./tools/translations check` before committing. Use `GOWORK=off go run ./tools/translations update` when message IDs or source references change, review the generated template and any affected catalogs, and repeat the check. Include necessary catalog updates with the code and report any translations still needing review. Preserve application-provided text and accessible names as supplied by the application.

For performance work, run the relevant `BenchmarkBehavior` functions before and after changes using repeated runs and allocation reporting. Add or expand representative benchmarks when investigating a new bottleneck; keep fixture construction outside timed loops and check that the intended work actually happens. Preserve announcement content, ordering, interruption, focus, and Braille behavior. Benchmark timing alone does not establish a bug or live responsiveness, and noisy timing changes must not become automatic pass/fail thresholds. See [benchmark procedures](docs/testing/benchmarks.md) for commands and measurement limits. Plain `go test` does not run benchmarks.

## Commit & Pull Request Guidelines

Use short descriptive subjects consistent with history. Confirm the intended target branch; `legacy` preserves Python. Describe behavior, issues, regressions checked, skipped checks, and remaining live acceptance. Human diff review and testing precede submission under the policy in `CONTRIBUTING.md`.

## Guide Maintenance

Update this guide when working rules, repository layout, commands, or verification requirements change. Replace stale guidance instead of appending progress reports; keep detailed procedures in `CONTRIBUTING.md`.
