# Source-built Remote input helper prerequisite

`cmd/cthulhu-input-helper` now runs the quarantined Xorg destination target in
its own process. `internal/remoteinput` supplies bounded private IPC, a separate
EOF lifeline, and a three-second heartbeat watchdog. The helper owns its X
connection and stored destination-key ledger on one locked OS thread.

At this increment, no production reader owner launched this helper or attached `remote.key`. (Superseded 2026-11-06: see [production attachment](../tentacle-remote-keyboard.md#production-attachment-2026-11-06).)
Remote's UI still offers experimental speech only and discards keyboard traffic.
The ordinary build/install script still builds the reader and Braille helper;
this additional executable is source-built by the private test harness only.
It has no manifest, catalog entry or service-manager dependency.

## Descriptors and process lifetime

The private launcher must supply three inherited anonymous pipe directions:

| Descriptor | Direction | Purpose |
| --- | --- | --- |
| stdin | Helper reads | Fixed operation records |
| stdout | Helper writes | Fixed acknowledgements |
| 3 | Helper reads | Empty lifetime pipe; EOF cancels the owner |

The launcher retains the sole write ends of control and lifetime. Neither the
helper nor unrelated descendants may inherit these write ends. The lifetime
pipe carries no bytes: any data is a protocol failure. Its EOF is observed
independently of control buffering, so a queued or incomplete key record cannot
postpone ownership cancellation until the control stream drains. Cancellation
is checked before every queued effect and after native calls return.

The helper takes no arguments. The reader launcher delivers a nonzero epoch
as the first frame over the private control pipe. That epoch is bookkeeping,
not consent or a secret. A future reader launcher must bind it to the original
approved controlled lease, check `keyboard-inject` and policy at delivery, and
keep all three pipes away from the network Tentacle. Possession of an inherited
pipe is not an OS security boundary against arbitrary same-user processes.

Terminals, regular files and wrong-direction pipe descriptors are rejected.
The helper adopts owned nonblocking pipe duplicates so Go's poller can interrupt blocked
I/O on Close, including inherited stdin/stdout. No key names, raw frames, native
diagnostics, channel keys or parser/argument excerpts are printed. Stdout is
reserved for the private acknowledgement records; failure stderr is constant.

The future launcher must put the helper outside the writer/Tentacle process
group. The private harness explicitly uses separate groups. Parent failure
must close the lifeline and allow cleanup; it must not kill the helper before
cleanup. Explicit cancellation can also use SIGTERM/SIGINT, which cancel the
helper context and attempt orderly retirement. SIGKILL of the helper itself
still cannot clean up XTEST keys.

## Private protocol version 1

All integers use unsigned big-endian representation. The frame version and all
reserved/padding bytes are validated. There is no arbitrary JSON/text dispatch,
network endpoint, path, script name or synthetic modifier fallback.

An operation is exactly 52 bytes:

| Bytes | Field |
| --- | --- |
| 0 | Version 1 |
| 1 | Kind: heartbeat=1, down=2, up=3, close=4 |
| 2 | Key-name byte length, 0–32 |
| 3 | Reserved zero |
| 4–11 | Original fixed epoch |
| 12–19 | Strictly increasing positive operation sequence |
| 20–51 | Canonical key name followed by zero padding |

Down/up require a name accepted by `input.ValidRemoteKeyName`. Heartbeat/close
require an empty name. A different epoch, replay, unsupported version/kind,
invalid name, nonzero padding or incomplete final record retires the helper.
The sequence is private to this helper and must be ordered separately from
public Tentacle RPC sequences. A running helper never accepts a new epoch.

An acknowledgement is exactly 20 bytes:

| Bytes | Field |
| --- | --- |
| 0 | Version 1 |
| 1 | Kind: ready=1, accepted=2, closed=3 |
| 2 | Closed reason; zero for other acknowledgement kinds |
| 3 | Cleanup-failed flag, 0 or 1; zero except on closed |
| 4–11 | Fixed epoch |
| 12–19 | Operation sequence; ready uses zero |

Closed reasons are explicit close=1, EOF=2, expiry=3, protocol failure=4, target
failure=5, output failure=6 and context cancellation=7. The terminal sequence is
the last processed operation, which can include a failed native attempt.
Accepted confirms operation processing; a duplicate down/unowned up can be an
idempotent native no-op. It does not confirm application/reader command delivery.
Close has no preliminary Accepted response. Only Closed with cleanup-failed=0
confirms successful native retirement; missing confirmation, failed cleanup or
an uncertain process exit must block replacement input. There is no reconnect
or automatic restart that restores consent or held state.

## Watchdog, backpressure and cleanup

Only a valid heartbeat received before the current deadline renews the fixed
three-second watchdog. Key traffic, partial input and ACK writes do not renew
it. The owner checks the absolute deadline before each frame and after native
effects, so busy traffic cannot starve expiry and a late heartbeat cannot revive
an expired helper. Parent cancellation, lifetime EOF, malformed input or output
failure also stop admission independently of control queue delivery.

One read worker retains at most a queued operation and one frame being read.
One write worker owns a 32-record ACK queue plus one in-flight record. Native
effects remain on the main owner. Full output capacity retires the helper;
acknowledgements are not silently lost while native input continues. Cleanup
runs before attempting the terminal ACK, including with stdout stalled. After
cleanup, final ACK flushing is bounded by 250 milliseconds, then owned pipe
directions close and all I/O workers join.

Native target failure triggers stored-code retirement. Failed retirement is
reported with cleanup-failed=1 and a nonzero exit, rather than a false clean
acknowledgement. The existing target ledger retains failed identities while
alive; a parent must treat helper failure as uncertain and refuse fresh input.
This helper does not solve recovery from its own death or a broken X server.

## Evidence and remaining gates

### Quarantined reader-side supervision

`internal/remoteinput.Supervisor` now launches an explicit absolute executable
with one fixed epoch and private anonymous control, acknowledgement and lifetime
pipes. The helper gets its own process group. Parent copies of child pipe ends
close immediately after launch; no control/lifetime write end is passed to the
helper or a Tentacle. It uses neither an init system nor a service manager.

One owner sequences operations and periodic heartbeats. There is no retained
key queue and only one operation can await acknowledgement. Startup, ACK reads
and control writes are bounded; a blocked ACK or control pipe stops admission.
Cancellation of an admitted Apply cancels the entire client. Lease-context
cancellation closes the independent lifetime pipe even while an operation is
blocked. This context must eventually be supplied by the reader's authenticated
lease owner; helper heartbeats grant no consent and renew no reader lease.

Retirement closes the lifetime/control writers and waits for both a valid
original-epoch Closed acknowledgement with successful cleanup and a successful
process exit. Pending Accepted records and the terminal sequence are checked
against the original sent/accepted sequence. Wrong epochs/sequences, malformed
or duplicate ACKs, unexpected EOF, cleanup failure, abnormal exit or a missing
terminal confirmation permanently block replacement on that Supervisor.
Successful retirement permits a separately authorized fresh client; stale
Client cancellation cannot affect it. A future production owner must retain
one Supervisor across sessions, including its uncertainty latch, rather than
constructing a new one to bypass failed cleanup.

The retirement wait is bounded by four seconds, separately from an in-progress
one-second control write. A timeout reports unconfirmed cleanup; it is not a
desktop recovery guarantee. The launcher never kills the helper to satisfy a
timeout. A native call may still be blocked, and its process remains eligible
for eventual cleanup and asynchronous reaping. Process exit alone, including a
zero exit status, cannot establish key release. A clean terminal ACK followed
by an abnormal exit is also rejected conservatively.

Private subprocess race tests cover healthy idle heartbeat renewal,
explicit/context cancellation, cancelled admitted calls with a withheld ACK,
clean replacement, overlapping launch refusal, stale client cancellation,
invalid ACK identities/order, cleanup failure, abrupt exit, clean ACK followed
by abnormal exit, blocked native work and private launch/validation errors.
The native harness additionally launches the actual helper through this
Supervisor: both explicit and lease-context cancellation release owned Shift
and Control on a separate X connection before fresh-helper admission.

This launcher is callable only as a quarantined prerequisite. Production reader
startup does not construct it, the mailbox has no production native owner, and
the normal build/install script still does not install the input helper. No native
delivery-time policy or physical collision safety is implied. (Superseded 2026-11-06: see [production attachment](../tentacle-remote-keyboard.md#production-attachment-2026-11-06).)

### Quarantined lease/mailbox worker

`internal/app.run_remote_keyboard` now joins an explicitly enabled reader key
mailbox to a retained Supervisor. At this increment it had no production caller. (Superseded 2026-11-06: see [production attachment](../tentacle-remote-keyboard.md#production-attachment-2026-11-06).) One worker owns
one session's mailbox and serially sends its transitions; it creates no extra
key queue. Host queued/in-flight budgets remain reserved until helper operation
completion or the full cleanup barrier, including uncertain effects.

The worker requires a native policy callback and checks the original delivery
context and `RemoteContext(lease, "keyboard-inject")` before launch and again
after readiness, immediately before supervised Apply. Startup admission cannot
authorize a later effect after deadline, consent or policy changes. The helper
context derives from the original lease and is also cancelled by worker/session
shutdown. Policy invalidation must cancel that lease or worker context even
while idle; restoring policy cannot revive input. This callback performs no
native I/O and is not itself an implemented physical-input/security policy.

Denial or failed Apply revokes only the original epoch and retires its helper;
queued old work is discarded by the host. Original-lease cancellation releases
idle held keys without waiting for another mailbox item. Replacement deliveries
cannot launch a helper until the previous helper's cleanup and process exit
are confirmed. A cancelled or failed startup with confirmed cleanup can be
retried only through fresh explicit consent; its cleanup cannot revoke a newer
epoch. An uncertain cleanup ends the worker and retains the Supervisor's
permanent replacement block. Every worker exit disables its session so no
accepting mailbox is left without a consumer. The caller must retain the same
Supervisor across sessions and serialize mailbox-owner lifecycle.

Private real SDK/host/helper-process race tests verify transition order,
replacement, policy denial before launch and after readiness, replacement during
cancelled startup, independent lease expiry, blocked Apply with queued work,
shutdown and failed cleanup. The synthetic target records logical operations;
it does not establish native key delivery or recovery.

The native harness additionally runs this worker with a real reader session,
the Go SDK child, the source-built input helper and a separate X connection.
Five private Xvfb cases inspect held Shift/Control before disconnect, policy
cancellation, session disable, worker shutdown and replacement. Both modifiers
are released; replacement letter input begins after old releases. This proves
the private mailbox-to-helper path on a responsive synthetic X server, not
physical collision safety, production lock/handoff routing or a hard recovery
bound. No source Remote command or ordinary reader startup calls this worker.

### Mailbox-owner process failure

The native harness now also compiles the application race-test executable and
runs the real SDK/host/mailbox worker and Supervisor inside a disposable process.
The source-built helper is launched by that Supervisor in its own process group;
the outer Python fixture never writes helper operations or heartbeats. A separate
X connection verifies both Shift and Control are held before failure.

Two additional scenarios send SIGKILL or SIGSTOP to the entire owner's process
group. SIGKILL closes the actual Supervisor's lifetime/control writers; SIGSTOP
leaves those writers open but stops its heartbeat owner. In both cases the
independent helper releases both modifiers without orderly reader cleanup.
The stopped process resumes only after release, then checks that the mailbox
session is disabled and the retained Supervisor refuses replacement after the
helper's unconfirmed exit. No automatic input resumption is attempted.

The outer fixture uses Linux child-subreaper support to adopt and reap orphaned
helper/SDK processes after SIGKILL, without depending on PID 1 or a service
manager. All processes, runtime files and X connections belong to the private
24-bit Xvfb/D-Bus session. Failure cleanup signals only its owned processes.

The first successful run observed release in 0.01 seconds after SIGKILL and
2.99 seconds after SIGSTOP. These are measurements on a responsive synthetic
server, not recovery deadlines. This exercises the actual quarantined reader
worker's process failure, rather than the earlier synthetic writer alone; it
does not launch or kill an installed/active reader or establish production
reader startup, physical collisions, blocked-server or helper-SIGKILL recovery.

### Earlier helper and target evidence

Run `python3 -B tests/native_remote_keys.py` from the reader checkout. It builds
the actual helper with the race detector in a disposable directory and starts
24-bit Xvfb before private D-Bus. It never uses the active display or reader.
The supervising Go test owns a synthetic writer and the helper separately, so
it can inspect key state and reap both after writer SIGKILL. The writer alone
holds both write ends. This models writer/descriptor failure; it is not a
production reader launch or actual reader-SIGKILL test.

Pure helper tests cover exact framing, fragmentation, stale epochs/sequences,
reserved fields, lifetime data/EOF, cancellation of queued downs, blocked ACKs,
key-only expiry, cleanup failure reporting, private errors and interruptible
inherited reads. Eight private native process scenarios cover explicit close,
writer SIGKILL, writer SIGSTOP with watchdog expiry, SIGTERM during a partial
frame, replay, wrong epoch, successful heartbeat renewal beyond three seconds,
and a full real ACK pipe. A separate X connection verifies owned Shift/Control
are released. The six destination-target native tests remain regressions.

Production reader attachment and mailbox ownership are still absent. The
quarantined launcher and mailbox worker above are not a production input owner.
Physical same-code collisions, the check/inject race, input
provenance, lock/AltGr/group/repeat policy and local escape/bypass remain open.
The watchdog and signals cannot interrupt an Xlib call that blocks inside the
native target; the private results require a responsive server. No hard desktop
recovery bound, physical keyboard/Braille, audible speech, installed-package or
live NVDA/Orca acceptance is established. Keyboard control remains unavailable.

The helper/input/wire/Xorg race suites, both private native harnesses, complete
external Remote race suite, affected-package vet, separate reader build,
existing speech regression harness and Tentacles `make check` passed. The
repository check now includes private helper protocol/lifecycle tests and
compiles the helper command, without launching it on a desktop. No full reader
suite or active/installed-reader replacement was performed.
