// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package wayland

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/sessionbus"
	"github.com/godbus/dbus/v5"
)

const (
	managerName      = "org.freedesktop.a11y.Manager"
	managerPath      = dbus.ObjectPath("/org/freedesktop/a11y/Manager")
	monitorInterface = "org.freedesktop.a11y.KeyboardMonitor"
)

// godbus's default handler can reorder signals after a channel fills. Keyboard
// events need a bounded FIFO: overflow terminates the backend and releases grabs.
type signalQueue struct {
	keyboard *Keyboard
	signals  chan queuedSignal
	overflow chan struct{}
	once     sync.Once
}

type queuedSignal struct {
	signal     *dbus.Signal
	generation uint64
}

func (queue *signalQueue) DeliverSignal(_ string, _ string, signal *dbus.Signal) {
	if signal.Path != managerPath && signal.Name != "org.freedesktop.DBus.NameOwnerChanged" {
		return
	}
	generation := queue.keyboard.secureGeneration.Load()
	if signal.Name == monitorInterface+".KeyEvent" && queue.keyboard.secure.Load() {
		return
	}
	select {
	case queue.signals <- queuedSignal{signal: signal, generation: generation}:
	default:
		queue.once.Do(func() { close(queue.overflow) })
	}
}
func (*signalQueue) Terminate() {}

type keyboardOwner struct {
	keyboard      *Keyboard
	connection    *dbus.Conn
	owner         string
	ctx           context.Context
	configuration keyboardConfiguration
	policy        keyboardPolicy
	bindings      input.CommandBindings
	router        *input.CommandRouter
	held          map[uint16]uint32
	captured      map[uint16]bool
	uiOpening     map[uint16]bool // Keys already held when the form opened.
	learning      bool
	uiSession     uint64
	uiNested      bool
	grabbed       bool
	grabKnown     bool
	// grabUnsupported latches when the compositor reports the exclusive
	// grab methods as unknown/unsupported: learn and internal UI then
	// degrade instead of retrying an impossible GrabKeyboard forever.
	grabUnsupported bool
	// syncFailureReported bounds transient-sync logging to once per
	// failure episode; a successful configure re-arms it.
	syncFailureReported bool
	started             time.Time
	sequence            uint32
	generation          uint64
}

func (owner *keyboardOwner) call(ctx context.Context, method string, arguments ...any) error {
	deadline, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return owner.connection.Object(owner.owner, managerPath).CallWithContext(deadline, monitorInterface+"."+method, 0, arguments...).Err
}

func (owner *keyboardOwner) requestedPolicy() keyboardPolicy {
	keyboard := owner.keyboard
	if !keyboard.enabled.Load() || keyboard.secure.Load() || owner.grabUnsupported {
		owner.learning = false
		keyboard.learn.Store(false)
		if owner.uiSession != 0 {
			session := owner.uiSession
			owner.dismissInternalUi()
			select {
			case keyboard.commands <- input.CommandEvent{Command: input.InternalUIDismiss, UISession: session}:
			default:
			}
		}
	}
	return keyboardPolicy{enabled: keyboard.enabled.Load(), browse: keyboard.browse.Load(), table: keyboard.table.Load(), button: keyboard.nativeButton.Load(), secure: keyboard.secure.Load(), learn: owner.learning, bypass: keyboard.bypass.Load(), ui: owner.uiSession != 0}
}

func (owner *keyboardOwner) retireSecureGeneration() {
	generation := owner.keyboard.secureGeneration.Load()
	if generation == owner.generation {
		return
	}
	// A complete lock/unlock can occur before the owner wakes. Retire held
	// keys even when the final secure boolean is unchanged.
	owner.generation = generation
	owner.router.Reset()
	clear(owner.held)
	clear(owner.captured)
	owner.learning = false
	owner.keyboard.learn.Store(false)
	if owner.uiSession != 0 {
		session := owner.uiSession
		owner.dismissInternalUi()
		select {
		case owner.keyboard.commands <- input.CommandEvent{Command: input.InternalUIDismiss, UISession: session}:
		default:
		}
	}
	owner.keyboard.active.Store(false)
}

// isGrabUnsupported reports whether a D-Bus error means the compositor
// does not implement the exclusive GrabKeyboard/UngrabKeyboard pair at
// all, as opposed to a transient failure worth retrying.
func isGrabUnsupported(err error) bool {
	name := ""
	var valueError dbus.Error
	var pointerError *dbus.Error
	switch {
	case errors.As(err, &valueError):
		name = valueError.Name
	case errors.As(err, &pointerError) && pointerError != nil:
		name = pointerError.Name
	}
	switch name {
	case "org.freedesktop.DBus.Error.UnknownMethod",
		"org.freedesktop.DBus.Error.UnknownInterface",
		"org.freedesktop.DBus.Error.UnknownObject",
		"org.freedesktop.DBus.Error.NotSupported":
		return true
	}
	return false
}

// noteSyncFailure keeps one failed policy/secure synchronization from
// killing the backend. The applied grab state is marked unknown so the
// next loop tick forces the compositor back to the desired state,
// exclusively-held learn/UI sessions that this sync could not apply
// are dropped (and announced through their existing command events),
// and the failure is logged once until a configure succeeds again.
// It never reports on the failures channel: that stays reserved for
// terminal backend loss.
func (owner *keyboardOwner) noteSyncFailure(ctx context.Context, err error) {
	if err == nil || ctx.Err() != nil {
		return
	}
	owner.grabKnown = false
	if owner.learning {
		owner.learning = false
		owner.keyboard.learn.Store(false)
		select {
		case owner.keyboard.commands <- input.CommandEvent{Command: input.ToggleLearnMode}:
		default:
		}
	}
	if owner.uiSession != 0 {
		session := owner.uiSession
		owner.dismissInternalUi()
		select {
		case owner.keyboard.commands <- input.CommandEvent{Command: input.InternalUIDismiss, UISession: session}:
		default:
		}
	}
	if !owner.syncFailureReported {
		owner.syncFailureReported = true
		owner.keyboard.logger.Warn("Wayland keyboard policy synchronization failed; retrying", "error", err)
	}
}

func (owner *keyboardOwner) configure(ctx context.Context, configuration keyboardConfiguration, policy keyboardPolicy) error {
	symbols, grabs, bindings := makeGrabs(configuration, policy)
	if err := owner.call(ctx, "SetKeyGrabs", symbols, grabs); err != nil {
		// The compositor may have applied the new grabs before the
		// reply was lost. Force the whole policy, grab transition
		// included, to be re-asserted by the next synchronization.
		owner.grabKnown = false
		return err
	}
	grabKeyboard := policy.enabled && !policy.secure && (policy.learn || policy.ui)
	if owner.grabUnsupported {
		// The compositor has no exclusive grab to apply or release;
		// exclusive sessions are refused or dropped by the callers
		// that would need one, and ordinary grabs above still apply.
		owner.grabbed, owner.grabKnown = false, true
	} else if !owner.grabKnown || grabKeyboard != owner.grabbed {
		method := "UngrabKeyboard"
		if grabKeyboard {
			method = "GrabKeyboard"
		}
		if err := owner.call(ctx, method); err != nil {
			// A timeout can mean the compositor applied the transition
			// anyway. Keep the applied grab state unknown so the next
			// policy sync forces the compositor back to the desired state
			// instead of trusting a diff against stale policy.
			owner.grabKnown = false
			if isGrabUnsupported(err) {
				owner.grabUnsupported = true
				owner.grabbed = false
			}
			return err
		}
		owner.grabbed = grabKeyboard
		owner.grabKnown = true
	}
	owner.configuration, owner.policy, owner.bindings = configuration, policy, bindings
	owner.syncFailureReported = false
	if owner.router == nil {
		owner.router = input.NewCommandRouter(symbols, bindings)
	} else {
		owner.router.ReplaceConfiguration(symbols, bindings)
	}
	owner.keyboard.applied.Store(policy.enabled && !policy.secure)
	owner.keyboard.browseApplied.Store(policy.browse && !policy.bypass && policy.enabled && !policy.secure)
	owner.keyboard.bypassApplied.Store(policy.bypass && policy.enabled && !policy.secure)
	owner.keyboard.learnEcho.Store(policy.learn)
	owner.keyboard.uiEcho.Store(policy.ui && owner.grabbed)
	return nil
}

func (keyboard *Keyboard) run(ctx context.Context, configuration keyboardConfiguration, setup chan<- error) {
	defer close(keyboard.done)
	defer keyboard.applied.Store(false)
	defer keyboard.browseApplied.Store(false)
	defer keyboard.bypassApplied.Store(false)
	defer keyboard.uiSession.Store(0)
	defer keyboard.uiEcho.Store(false)
	defer keyboard.active.Store(false)
	defer keyboard.learn.Store(false)
	defer keyboard.learnEcho.Store(false)
	queue := &signalQueue{keyboard: keyboard, signals: make(chan queuedSignal, 256), overflow: make(chan struct{})}
	connection, err := sessionbus.Connect(keyboard.logger, "Wayland keyboard", dbus.WithSignalHandler(queue))
	if err != nil {
		setup <- err
		return
	}
	defer connection.Close() // Also releases grabs if setup only partly succeeded.
	owner := &keyboardOwner{keyboard: keyboard, connection: connection, configuration: configuration, grabKnown: true,
		held: make(map[uint16]uint32), captured: make(map[uint16]bool), started: time.Now()}
	deadline, cancel := context.WithTimeout(ctx, callTimeout)
	err = connection.BusObject().CallWithContext(deadline, "org.freedesktop.DBus.GetNameOwner", 0, managerName).Store(&owner.owner)
	cancel()
	if err != nil {
		setup <- fmt.Errorf("shared accessibility keyboard interface unavailable: %w", err)
		return
	}
	if err := connection.AddMatchSignal(dbus.WithMatchSender("org.freedesktop.DBus"), dbus.WithMatchInterface("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, managerName)); err != nil {
		setup <- err
		return
	}
	if err := connection.AddMatchSignal(dbus.WithMatchSender(owner.owner), dbus.WithMatchObjectPath(managerPath), dbus.WithMatchInterface(monitorInterface), dbus.WithMatchMember("KeyEvent")); err != nil {
		setup <- err
		return
	}
	// Some implementations authorize watches through the client's well-known
	// accessibility name. Use a Cthulhu identity, never claim another reader's.
	if result, err := connection.RequestName("org.stormux.Cthulhu.KeyboardMonitor", dbus.NameFlagDoNotQueue); err != nil || result != dbus.RequestNameReplyPrimaryOwner {
		if err == nil {
			err = errors.New("Cthulhu keyboard name is already owned")
		}
		setup <- err
		return
	}
	policy := owner.requestedPolicy()
	if !policy.secure {
		if err := owner.call(ctx, "WatchKeyboard"); err != nil {
			setup <- err
			return
		}
	}
	if err := owner.configure(ctx, configuration, policy); err != nil {
		setup <- err
		return
	}
	keyboard.logger.Info("using shared Wayland accessibility keyboard interface")
	setup <- nil
	if err := owner.loop(ctx, queue); err != nil && ctx.Err() == nil {
		keyboard.fail(err)
	}
}

func (owner *keyboardOwner) loop(ctx context.Context, queue *signalQueue) error {
	owner.ctx = ctx
	keyboard := owner.keyboard
	var pending *keyboardUpdate
	var pendingUI *uiUpdate
	defer func() {
		if pending != nil {
			pending.result <- errors.New("Wayland keyboard stopped")
		}
		if pendingUI != nil {
			pendingUI.result <- uiReply{err: errors.New("Wayland keyboard stopped")}
		}
	}()
	timer := time.NewTicker(20 * time.Millisecond)
	defer timer.Stop()
	var drainUntil time.Time
	for {
		stopping := ctx.Err() != nil
		if stopping {
			if len(owner.captured) == 0 {
				return nil
			}
			if drainUntil.IsZero() {
				drainUntil = time.Now().Add(callTimeout)
			}
			if time.Now().After(drainUntil) {
				return nil
			}
		}
		owner.retireSecureGeneration()
		policy := owner.requestedPolicy()
		if policy.secure != owner.policy.secure {
			owner.learning, policy.learn = false, false
			keyboard.learn.Store(false)
			clear(owner.held)
			clear(owner.captured)
			keyboard.active.Store(false)
			method := "WatchKeyboard"
			if policy.secure {
				method = "UnwatchKeyboard"
			}
			// A transient watch/configure failure must not kill the
			// reader. Applied policy stays at the previous secure
			// state, so this branch retries on the next tick; key
			// signals are discarded while secure either way.
			if err := owner.call(ctx, method); err != nil {
				owner.noteSyncFailure(ctx, err)
			} else if err := owner.configure(ctx, owner.configuration, policy); err != nil {
				owner.noteSyncFailure(ctx, err)
			}
		}
		// A close request revokes the session identity promptly. The held==0 policy
		// sync below retains the compositor grab until those releases
		// arrive, mirroring the Escape path and the Xorg owner.
		if owner.uiSession != 0 && keyboard.uiClose.Load() >= owner.uiSession {
			owner.dismissInternalUi()
			policy = owner.requestedPolicy()
		}
		// While a secure transition is still unapplied, no other
		// configure this tick may adopt its policy and thereby lose
		// the pending Watch/Unwatch retry.
		secureTransitionPending := policy.secure != owner.policy.secure
		// A form may open or close while the reader still owns the held
		// shortcut. Other changes wait for its release.
		released := len(owner.held) == 0
		uiReady := pendingUI != nil && (released || pendingUI.closeSession != 0 || len(owner.captured) != 0)
		if !stopping && !secureTransitionPending && (released || uiReady) {
			if uiReady {
				update := pendingUI
				pendingUI = nil
				reply := uiReply{err: update.ctx.Err()}
				if reply.err == nil {
					if update.closeSession != 0 {
						if update.closeSession == owner.uiSession {
							owner.dismissInternalUi()
						}
						if released && owner.policy.ui {
							reply.err = owner.configure(update.ctx, owner.configuration, owner.requestedPolicy())
						}
					} else {
						reply.session, reply.err = owner.beginInternalUi(update.ctx, update.nested)
					}
				}
				update.result <- reply
			} else if pending != nil {
				update := pending
				pending = nil
				err := update.ctx.Err()
				if err == nil {
					err = owner.configure(update.ctx, update.configuration, policy)
				}
				if err != nil {
					// SetKeyGrabs may have reached the compositor before a timeout.
					// Restore the complete previous configuration before reporting failure.
					if rollback := owner.configure(ctx, owner.configuration, policy); rollback != nil {
						update.result <- errors.Join(err, rollback)
						return rollback
					}
				} else {
					keyboard.mutex.Lock()
					keyboard.configuration = update.configuration
					keyboard.mutex.Unlock()
				}
				update.result <- err
			} else if policy != owner.policy || !owner.grabKnown {
				// Transient grab/configure failures (including one
				// 750ms D-Bus timeout) are reconciled next tick via
				// grabKnown=false instead of terminating the reader.
				if err := owner.configure(ctx, owner.configuration, policy); err != nil {
					owner.noteSyncFailure(ctx, err)
				}
			}
		}
		updates := keyboard.updates
		if pending != nil || stopping {
			updates = nil
		}
		uiUpdates := keyboard.uiUpdates
		if pendingUI != nil || stopping {
			uiUpdates = nil
		}
		var canceled <-chan struct{}
		if pending != nil {
			canceled = pending.ctx.Done()
		}
		var canceledUI <-chan struct{}
		if pendingUI != nil {
			canceledUI = pendingUI.ctx.Done()
		}
		select {
		case <-timer.C:
		case <-keyboard.wake:
		case <-canceled:
			pending.result <- pending.ctx.Err()
			pending = nil
		case <-canceledUI:
			pendingUI.result <- uiReply{err: pendingUI.ctx.Err()}
			pendingUI = nil
		case update := <-updates:
			pending = &update
		case update := <-uiUpdates:
			pendingUI = &update
		case <-queue.overflow:
			return errors.New("Wayland keyboard signal queue overflow")
		case <-owner.connection.Context().Done():
			return errors.New("Wayland keyboard connection closed")
		case queued := <-queue.signals:
			signal := queued.signal
			if signal.Name == "org.freedesktop.DBus.NameOwnerChanged" && signal.Sender == "org.freedesktop.DBus" {
				var name, previous, next string
				if dbus.Store(signal.Body, &name, &previous, &next) == nil && name == managerName && previous == owner.owner && next != owner.owner {
					return errors.New("Wayland accessibility keyboard service disappeared; restart Cthulhu after the service returns")
				}
				continue
			}
			if signal.Sender != owner.owner || signal.Path != managerPath || signal.Name != monitorInterface+".KeyEvent" {
				continue
			}
			if queued.generation != keyboard.secureGeneration.Load() {
				continue
			}
			var key keyEvent
			if err := dbus.Store(signal.Body, &key.released, &key.state, &key.symbol, &key.character, &key.code); err != nil {
				return fmt.Errorf("invalid accessibility key event: %w", err)
			}
			if stopping {
				if key.released {
					delete(owner.captured, key.code)
				}
				continue
			}
			if err := owner.handleKey(key); err != nil {
				return err
			}
		}
	}
}
