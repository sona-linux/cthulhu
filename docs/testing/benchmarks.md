# Performance benchmarks

Benchmarks measure time and Go allocations for repeatable operations. Run the
relevant cases before and after performance changes, alongside correctness tests.
Normal `go test` runs do not execute benchmarks; add `-bench` explicitly.

## Browser document benchmarks

Run from the repository root:

```sh
go test ./internal/review -run '^$' -bench '^BenchmarkDocument(Snapshot|HeadingNavigation|LineAssembly)$' -benchmem -count=10 > /tmp/cthulhu-bench-before.txt
```

Repeat after the change with the same command and
`/tmp/cthulhu-bench-after.txt` as the output file. Choose distinct filenames when
retaining earlier measurements. To check that the benchmarks execute quickly,
use `-benchtime=1x -count=1`; that is a smoke check, not a useful timing baseline.

The initial cases use 100, 1,000 and 10,000 content objects, plus one section per
twenty objects and a document root. Fixtures contain headings, links and Unicode
text, with two objects on each visual row. Each benchmark iteration performs:

- `BenchmarkDocumentSnapshot`: one document snapshot from an existing tree,
  including traversal and derived metadata.
- `BenchmarkDocumentHeadingNavigation`: a forward/backward heading round trip
  on an existing tree. The `adjacent` case visits two headings near the middle;
  `wrap` moves between the last and first headings. Each iteration returns to
  the same position, keeping the workload independent of the loop count.
  Time and allocations are per round trip (two moves), including snapshot
  construction and navigation bookkeeping.
- `BenchmarkDocumentLineAssembly`: one line lookup in the middle of a document,
  combining the two text objects on that row. This includes snapshot construction.
- `BenchmarkDocumentCaretNavigation`: a character forward/backward round trip
  within the same text object. Reusable caret ranges are warmed before timing.
- `BenchmarkDocumentWorkerHeadingNavigation`: a heading forward/backward round
  trip through the review worker, including focus synchronization, diagnostics
  and placement dispatch, with an in-memory provider. It performs no browser IPC.

Include the additional cases with
`-bench '^BenchmarkDocument(Snapshot|HeadingNavigation|LineAssembly|CaretNavigation|WorkerHeadingNavigation)$'`.
Navigation shares an immutable indexed view; `BenchmarkDocumentSnapshot`
continues to measure the independently owned node copy returned by `Document`.
The first view construction is included in snapshot and line measurements and
amortized over subsequent iterations. A short run can therefore overstate the
steady allocation rate. See [document navigation validation](browser-navigation-performance.md)
for cache ownership, invalidation and real-browser checks.

Fixture construction and initial focus synchronization are outside the timed
loops. The benchmarks fail on errors, missing work or invalid result shapes.
They use owned tree data and do not start a browser, access the desktop reader,
query native AT-SPI objects, or produce speech or Braille output. They do not
measure browser capture, native caret placement, input queues or audible latency.
Expand the suite when a reproduced bottleneck needs a different workload, such
as nested documents, tables, long text or event bursts.

### Read All time to first line

Read All reads and speaks in batches: one line, then 8, then 32 at a time, each
fetched when speech reaches the start of the batch before it.
`BenchmarkReadAllFirstBatch` measures, with the in-memory provider:

- `first`: from a browse cursor that has not navigated by caret until the
  first line is ready to speak. Read All builds the page's caret ranges once.
- `first-warm`: the same after the browse cursor has navigated by caret, so
  the ranges already exist and Read All shares them.
- `entire`: every batch to the end of the page, the total reading work.

```sh
go test ./internal/review -run '^$' -bench '^BenchmarkReadAllFirstBatch$' -benchmem -count=6
```

On 2026-12-16, on an AMD Ryzen 9 PRO 5945 with six samples each, the mean time
to the first line at 10,000 objects fell from 180 ms (the old code collected the
whole page before speaking) to 13.6 ms, and to 0.018 ms from a warm cursor. At
1,000 objects it fell from 18 ms to 1.5 ms, and 0.020 ms warm. Total reading
work was unchanged: about 172 ms at 10,000 objects against 180 ms before. The
benchmark performs no browser IPC. On a real page each line also costs several
native AT-SPI calls, which batching moves out of the wait for the first word.

### Native cold document capture

The catalog benchmark measures a real Chromium-family provider, including native
IPC, capture and validation of at least 4,800 objects and the final heading:

```sh
CTHULHU_NATIVE_BROWSER_TESTS=catalog-benchmark python3 tests/native_browser.py
```

Repeat that command in separate runs for comparable cold samples. The harness
starts a fresh browser, profile, reader adapter, X server and private bus for
each run, and uses `-benchmem -benchtime=1x -count=1`. Browser launch and adapter
startup precede timing. Longer benchmark runs in one process retain libatspi's
native cache and measure a different workload. These allocations include Go
capture/validation data but exclude browser/native C allocations, speech and
Braille output. No automatic timing threshold is imposed by the benchmark.

Cold capture prepares the provider cache before copying Go cache entries.
libatspi deliberately avoids dispatching a connection during synchronous calls
inside a GLib callback. Without preparation, its asynchronous private-bus and
`Cache.GetItems` replies can remain queued for the entire capture, forcing
individual metadata calls for every descendant. Preparation dispatches the
shared and provider D-Bus connections on the GLib owner, without recursively
running the general GLib context. It checks cancellation between short dispatch
batches, stops waiting after about 100 ms if caching is unavailable, and retains
ordinary capture as the fallback. Native callbacks themselves are not preempted
by that wait budget. A fresh native query flushes libatspi's deferred events
before taking the incremental Go cache copy, so queued changes are included.

A page opened after the reader has met the browser is not in that cache, so each
of its objects used to cost about 14 separate requests, each waiting for its
reply, in one GLib callback that handled no events until the page was finished.
`late-catalog-benchmark` measures that case: F8 reloads the fixture with 1,800
cards, and the capture of 14,405 objects is timed once the page is quiet.

Before the walk, `document_read_native.go` now reads the page level by level, up
to 64 objects at a time, with all their requests in flight together
(`adapter_answers.c`). The walk then uses those answers, and asks the provider
itself for anything missing. Reading returns to the GLib loop after 50 ms at
first and then every 10 ms, so focus and other events are handled meanwhile. The
turns run at idle priority because libatspi queues incoming events there; at a
higher priority, events wait until the whole page is read. One batch is never
interrupted, so a turn can last longer. An object which changes
during the read loses its answers and is read again. Empty cached names are asked
for again too: Firefox can publish an object before its name and send no change
afterwards, which made browse mode skip pictures on a newly loaded page. Keys still wait for the
capture if they need the document.

Batches store states and interfaces in libatspi's cache through three functions
which libatspi exports but does not document. They are looked up at run time; if
one is missing, or `ATSPI_NO_CACHE` is set, every object is read one request at a
time as before. Check `late-catalog-benchmark` after a libatspi update: a return
to the old time means that the lookup failed.

On 2027-01-01, on an AMD Ryzen 9 PRO 5945 with Go 1.27.5, libatspi 2.62.2 and
Brave 1.101.68, three alternating fresh-browser samples per version against
`f2a292b` gave these medians:

- page opened while the reader runs, 14,405 objects: 10.03 s before, 2.64 s after
- page open when the reader starts, 4,805 objects: 1.86 s before, 0.59 s after

Nearly all of the remaining time is the browser answering requests.

`batched-capture` and `batched-capture-controls` read a page one request at a
time, reload it, read it in batches, and require both trees to match.
`capture-events` checks that focus is reported promptly while a page opened
after the reader started is being read, and
that a page changing at that moment is captured correctly. `capture-interrupted`
abandons reads halfway, then captures the page, then stops the adapter with a
read unfinished.

The existing `catalog` proof uses the reader's 15-second capture deadline and
checks all content, final-heading text, target sound geometry, renamed/inserted
content and removal of the old final heading. The former fixed two-second test
budget was machine dependent; record the benchmark timing separately instead
of interpreting a successful correctness test as acceptable responsiveness.

After changing this path, run `catalog`, `batched-capture`,
`batched-capture-controls`, `capture-events`, `capture-interrupted`, `replaced-feed`, `tabs`, `document`,
`tables`, `editing`, `selection` and `modes` through the browser harness, plus
`python3 tests/native_firefox.py`. For human acceptance, rebuild and reopen the
reported large page, read lines and headings in both directions, update page
content, switch tabs and return from the address bar. Check interruption and
speech/Braille output. Preserve the log and active reader until replacement is
authorized; private fixture timing does not establish responsiveness on the
reported page.

On 2026-12-16, three fresh-browser samples per version on an Intel Core i5-1035G1
with Go 1.27.5 compared `bbfaa51`'s capture path through a Go overlay with cache
preparation enabled. The same new benchmark ran on both versions. Median cold
capture fell from 19.529 seconds to 6.626 seconds (2.95 times faster), retaining
all 4,805 objects. Median Go allocation traffic was about 47.2 MB in both cases;
the change reduces native round trips rather than Go allocations. Raw samples
are `/tmp/cthulhu-native-capture-before-{1,2,3}.txt` and
`/tmp/cthulhu-native-capture-after-{1,2,3}.txt`. Initial capture still visits the
whole document; larger pages can remain slow, and the reported page's live
acceptance is still separate.

The earlier browser-fixture failures were investigated separately and addressed
by focus/load synchronization, waiting for native grab release, and preserving
manual mode commands during a pending focus lookup. See
[navigation validation](browser-navigation-performance.md) for the fixes,
repeat-run evidence and remaining human acceptance checks. The actual-reader
fixture reads applied browse readiness from `GetRuntimeStateSnapshot` under
`[command_manager]`, `browse-navigation-ready`; it does not infer readiness from
queued speech. Firefox was not installed. Review and live testing of the reported
page, speech and physical Braille remain required before submission.

Existing benchmarks also cover speech text preparation, in `screenreader-common`,
and Tentacle commands. Run the first from a `screenreader-common` checkout and the
second here:

```sh
go test ./speechdispatcher -run '^$' -bench '^BenchmarkNormalizeSpeakText$' -benchmem -count=10
go test ./internal/tentacle -run '^$' -bench '^BenchmarkCommandRoundTrip$' -benchmem -count=10
```

The Tentacle benchmark starts disposable test peers and measures one completed
command at a time across 1, 8 or 16 processes; it does not measure concurrent
command saturation.

## Comparing changes

Record the revision, uncommitted changes, Go version, machine and benchmark
command with results. Compare repeated measurements on the same machine and
toolchain, under similar load and power settings. Do not run performance
comparisons with the race detector or coverage instrumentation enabled. Use
`benchstat` from `golang.org/x/perf/cmd/benchstat`, if installed, to compare files:

```sh
benchstat /tmp/cthulhu-bench-before.txt /tmp/cthulhu-bench-after.txt
```

`ns/op` is elapsed time per operation, `B/op` is Go bytes allocated per operation,
and `allocs/op` counts Go allocations. These are not total process memory or
native C allocation measurements. A benchmark's `PASS` means it executed without
failure; it does not mean its performance is acceptable or improved.

Investigate substantial, repeatable regressions before changing code. Profile
the affected operation when the cause is unclear. Preserve the full workload
and result checks when optimizing; do not improve scores by dropping required
content or bypassing validation. Initially keep timings informational rather
than adding timing gates to tests or push hooks. These commands can be run by
automation later; no scheduled job or CI timing gate is configured here.

For this benchmark-only change, run the existing affected correctness tests:

```sh
go test ./internal/review ./internal/atspi -count=1
```

Future browser performance fixes also need the relevant native browser harness
and human checks: navigate headings forward and backward through wrapping, read
lines with arrows, move through links and editable fields, return from browser
chrome, and verify fresh input interrupts old output. Check speech and physical
Braille where available. Automated timing does not replace those checks or the
human review required by `CONTRIBUTING.md`.

## Live latency logs

Benchmarks and debug logs cannot measure what a user hears. Debug logs can
locate delays inside the reader: start it with `--debug-file <log>`, which
turns on debug logging, then reproduce the case that feels slow. Debug logs
contain application text; redact private content before sharing them.
Each stage has a record:

- `accessibility event timing`: one per AT-SPI event. `snapshot_duration`
  is time spent querying the application on the AT-SPI thread, `queue_wait`
  is time the event waited for the event loop, and `handling_duration` is
  presentation work in the event loop.
- `delivering accessible presentation`: one per utterance, written just
  before it goes to the speech backend. `queue_wait` is time in the speech
  queue until dequeue. It stays the same across chunks of one request.
  `delivery_elapsed` is time since dequeue, including earlier chunks and any
  playback waits within the request. `since_key_press` is time since the input
  loop processed the most recent key press. `key_press_sequence` counts these
  presses, including repeats. These fields show recency, not causality: unrelated
  notifications also report the latest key, and later input can arrive before
  earlier feedback is delivered.
- `speech backend returned`: how long the backend took to accept the
  utterance. With `waits_for_end` true, it includes playback.

The logs do not include when audio starts playing in Speech Dispatcher or the
synthesizer, or how long the X server took to deliver the key. Times are
read from the monotonic clock and are unaffected by wall clock changes. These
records exist only at the debug level; normal logging is unchanged.
