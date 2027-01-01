package xorg

/*
#cgo pkg-config: x11 xtst
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <X11/Xlib.h>
#include <X11/keysym.h>
#include <X11/extensions/record.h>

void cthulhuRecordInput(uintptr_t closure, int type, int detail, uint32_t timestamp, int x, int y);

static void cthulhuRecordCallback(XPointer closure, XRecordInterceptData *data) {
	if (data->category != XRecordFromServer || data->data_len < 8) {
		XRecordFreeData(data);
		return;
	}

	const unsigned char *event = (const unsigned char *)data->data;
	if (event[0] == KeyPress || event[0] == KeyRelease || event[0] == MotionNotify) {
		uint32_t timestamp;
		uint16_t x, y;
		memcpy(&timestamp, event + 4, sizeof(timestamp));
		memcpy(&x, event + 20, sizeof(x));
		memcpy(&y, event + 22, sizeof(y));
		if (data->client_swapped) {
			timestamp = __builtin_bswap32(timestamp);
			x = __builtin_bswap16(x);
			y = __builtin_bswap16(y);
		}
		cthulhuRecordInput((uintptr_t)closure, event[0], event[1], timestamp, (int16_t)x, (int16_t)y);
	}
	XRecordFreeData(data);
}

static unsigned char *cthulhuModifierKeycodes(Display *display) {
	unsigned char *modifiers = calloc(256, sizeof(unsigned char));
	if (modifiers == NULL) {
		return NULL;
	}
	int minKeycode = 0;
	int maxKeycode = 0;
	XDisplayKeycodes(display, &minKeycode, &maxKeycode);

	for (int keycode = minKeycode; keycode <= maxKeycode; keycode++) {
		int symbolCount = 0;
		KeySym *symbols = XGetKeyboardMapping(display, keycode, 1, &symbolCount);
		if (symbols == NULL) {
			continue;
		}
		for (int index = 0; index < symbolCount; index++) {
			KeySym symbol = symbols[index];
			if (symbol == XK_Control_L || symbol == XK_Control_R ||
				symbol == XK_Shift_L || symbol == XK_Shift_R) {
				modifiers[keycode] = 1;
			}
		}
		XFree(symbols);
	}
	return modifiers;
}

static char **cthulhuKeyNames(Display *display) {
	char **names = calloc(256, sizeof(char *));
	if (names == NULL) {
		return NULL;
	}
	int minKeycode = 0;
	int maxKeycode = 0;
	XDisplayKeycodes(display, &minKeycode, &maxKeycode);
	int symbolsPerKeycode = 0;
	KeySym *symbols = XGetKeyboardMapping(
		display, minKeycode, maxKeycode - minKeycode + 1, &symbolsPerKeycode);
	if (symbols == NULL) {
		free(names);
		return NULL;
	}
	for (int keycode = minKeycode; keycode <= maxKeycode; keycode++) {
		int offset = (keycode - minKeycode) * symbolsPerKeycode;
		for (int index = 0; index < symbolsPerKeycode; index++) {
			KeySym symbol = symbols[offset + index];
			if (symbol == NoSymbol) {
				continue;
			}
			const char *name = XKeysymToString(symbol);
			if (name != NULL) {
				names[keycode] = strdup(name);
				break;
			}
		}
	}
	XFree(symbols);
	return names;
}

static XRecordRange *cthulhuAllocKeyRange(Display *display) {
	XRecordRange *range = XRecordAllocRange();
	if (range != NULL) {
		range->device_events.first = KeyPress;
		range->device_events.last = MotionNotify;
	}
	return range;
}

static XRecordContext cthulhuCreateKeyContext(Display *display, XRecordRange *range) {
	XRecordClientSpec client = XRecordAllClients;
	return XRecordCreateContext(display, 0, &client, 1, &range, 1);
}

static XPointer cthulhuClosure(uintptr_t closure) {
	return (XPointer)(uintptr_t)closure;
}

static XRecordInterceptProc cthulhuRecordProc() {
	return cthulhuRecordCallback;
}
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	"git.stormux.org/storm/cthulhu/internal/input"
)

const eventQueueCapacity = 32

type Listener struct {
	pointerObserver func(input.Event) // Set before Start, called in XRecord order.
	secureMutex     sync.Mutex
	secure          atomic.Bool
	intent          input.IntentTracker
	keyRepeats      input.RepeatTracker // XRecord owner, under secureMutex.
	controlDisplay  *C.Display
	recordDisplay   *C.Display
	recordContext   C.XRecordContext
	enableDone      chan int
	stopDone        chan error
	events          chan input.Event
	modifierCodes   input.ModifierKeycodes
	keyNames        [256]string
	overflow        atomic.Uint64
	started         bool
	stopping        bool
	stopped         bool
	stopError       error
	registryID      uint64
	mutex           sync.Mutex
}

var listenerRegistry = struct {
	mutex     sync.Mutex
	nextID    uint64
	listeners map[uint64]*Listener
}{listeners: make(map[uint64]*Listener)}

func New() *Listener {
	return &Listener{events: make(chan input.Event, eventQueueCapacity)}
}

func (listener *Listener) Start(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	listener.mutex.Lock()
	if listener.started {
		listener.mutex.Unlock()
		return errors.New("X11 listener already started")
	}
	listener.mutex.Unlock()

	controlDisplay := C.XOpenDisplay(nil)
	if controlDisplay == nil {
		return errors.New("X11 listener startup: no display")
	}
	recordDisplay := C.XOpenDisplay(nil)
	if recordDisplay == nil {
		C.XCloseDisplay(controlDisplay)
		return errors.New("X11 listener startup: no record display")
	}

	var major, minor C.int
	if C.XRecordQueryVersion(controlDisplay, &major, &minor) == 0 {
		C.XCloseDisplay(recordDisplay)
		C.XCloseDisplay(controlDisplay)
		return errors.New("X11 listener startup: XRecord unavailable")
	}

	keyRange := C.cthulhuAllocKeyRange(controlDisplay)
	if keyRange == nil {
		C.XCloseDisplay(recordDisplay)
		C.XCloseDisplay(controlDisplay)
		return errors.New("X11 listener startup: allocate record range")
	}
	recordContext := C.cthulhuCreateKeyContext(controlDisplay, keyRange)
	C.XFree(unsafe.Pointer(keyRange))
	if recordContext == 0 {
		C.XCloseDisplay(recordDisplay)
		C.XCloseDisplay(controlDisplay)
		return errors.New("X11 listener startup: create record context")
	}

	listenerRegistry.mutex.Lock()
	listenerRegistry.nextID++
	listener.registryID = listenerRegistry.nextID
	listenerRegistry.listeners[listener.registryID] = listener
	listenerRegistry.mutex.Unlock()

	listener.mutex.Lock()
	listener.controlDisplay = controlDisplay
	listener.recordDisplay = recordDisplay
	listener.recordContext = recordContext
	modifierCodes := C.cthulhuModifierKeycodes(controlDisplay)
	if modifierCodes == nil {
		listener.mutex.Unlock()
		listenerRegistry.mutex.Lock()
		delete(listenerRegistry.listeners, listener.registryID)
		listenerRegistry.mutex.Unlock()
		C.XRecordFreeContext(controlDisplay, recordContext)
		C.XCloseDisplay(recordDisplay)
		C.XCloseDisplay(controlDisplay)
		return errors.New("X11 listener startup: allocate modifier keycodes")
	}
	keyNames := C.cthulhuKeyNames(controlDisplay)
	if keyNames == nil {
		C.free(unsafe.Pointer(modifierCodes))
		listener.mutex.Unlock()
		listenerRegistry.mutex.Lock()
		delete(listenerRegistry.listeners, listener.registryID)
		listenerRegistry.mutex.Unlock()
		C.XRecordFreeContext(controlDisplay, recordContext)
		C.XCloseDisplay(recordDisplay)
		C.XCloseDisplay(controlDisplay)
		return errors.New("X11 listener startup: allocate key names")
	}
	for keycode := range listener.modifierCodes {
		listener.modifierCodes[keycode] = (*[256]C.uchar)(unsafe.Pointer(modifierCodes))[keycode] != 0
		keyName := (*[256]*C.char)(unsafe.Pointer(keyNames))[keycode]
		if keyName != nil {
			listener.keyNames[keycode] = C.GoString(keyName)
			C.free(unsafe.Pointer(keyName))
		}
	}
	C.free(unsafe.Pointer(modifierCodes))
	C.free(unsafe.Pointer(keyNames))
	listener.enableDone = make(chan int, 1)
	listener.started = true
	listener.stopped = false
	listener.mutex.Unlock()

	closure := C.cthulhuClosure(C.uintptr_t(uintptr(listener.registryID)))
	go func() {
		runtime.LockOSThread()
		status := C.XRecordEnableContext(
			recordDisplay,
			recordContext,
			C.cthulhuRecordProc(),
			closure,
		)
		listener.enableDone <- int(status)
	}()
	return nil
}

func (listener *Listener) Stop(ctx context.Context) error {
	listener.mutex.Lock()
	if !listener.started {
		listener.mutex.Unlock()
		return nil
	}
	if listener.stopped {
		stopError := listener.stopError
		listener.mutex.Unlock()
		return stopError
	}
	if listener.stopping {
		stopDone := listener.stopDone
		listener.mutex.Unlock()
		select {
		case stopError := <-stopDone:
			return stopError
		case <-ctx.Done():
			return fmt.Errorf("wait for X11 listener stop: %w", ctx.Err())
		}
	}
	controlDisplay := listener.controlDisplay
	recordDisplay := listener.recordDisplay
	recordContext := listener.recordContext
	enableDone := listener.enableDone
	listener.stopping = true
	stopDone := make(chan error, 1)
	listener.stopDone = stopDone
	listener.mutex.Unlock()

	go listener.stop(controlDisplay, recordDisplay, recordContext, enableDone, stopDone)

	select {
	case stopError := <-stopDone:
		return stopError
	case <-ctx.Done():
		return fmt.Errorf("wait for X11 listener stop: %w", ctx.Err())
	}
}

func (listener *Listener) stop(
	controlDisplay *C.Display,
	recordDisplay *C.Display,
	recordContext C.XRecordContext,
	enableDone <-chan int,
	stopDone chan<- error,
) {
	var stopError error
	if C.XRecordDisableContext(controlDisplay, recordContext) == 0 {
		stopError = errors.New("X11 listener stop: disable record context")
	}
	C.XSync(controlDisplay, 0)

	if status := <-enableDone; status == 0 {
		stopError = errors.Join(stopError, errors.New("X11 listener stop: record loop exited with failure"))
	}

	if C.XRecordFreeContext(controlDisplay, recordContext) == 0 {
		stopError = errors.Join(stopError, errors.New("X11 listener stop: free record context"))
	}
	C.XCloseDisplay(recordDisplay)
	C.XCloseDisplay(controlDisplay)

	listenerRegistry.mutex.Lock()
	delete(listenerRegistry.listeners, listener.registryID)
	listenerRegistry.mutex.Unlock()

	listener.mutex.Lock()
	listener.stopped = true
	listener.stopError = stopError
	listener.mutex.Unlock()
	stopDone <- stopError
}

func (listener *Listener) RecentInput() input.Activity { return listener.intent.RecentInput() }

func (listener *Listener) RecentIntent() input.Intent { return listener.intent.RecentIntent() }

func (listener *Listener) Events() <-chan input.Event {
	return listener.events
}

func (listener *Listener) SetPointerObserver(observer func(input.Event)) {
	listener.pointerObserver = observer
}

func (listener *Listener) ModifierKeycodes() input.ModifierKeycodes {
	listener.mutex.Lock()
	defer listener.mutex.Unlock()
	return listener.modifierCodes
}

func (listener *Listener) Overflow() uint64 {
	return listener.overflow.Load()
}

//export cthulhuRecordInput
func cthulhuRecordInput(closure uintptr, kind C.int, keycode C.int, timestamp C.uint32_t, x, y C.int) {
	listenerRegistry.mutex.Lock()
	listener := listenerRegistry.listeners[uint64(closure)]
	listenerRegistry.mutex.Unlock()
	if listener == nil {
		return
	}
	listener.secureMutex.Lock()
	defer listener.secureMutex.Unlock()
	if listener.secure.Load() {
		return
	}

	if kind == C.MotionNotify {
		if listener.pointerObserver != nil {
			event := input.Event{Motion: true, Timestamp: uint32(timestamp)}
			event.Pointer.X, event.Pointer.Y = int(x), int(y)
			listener.pointerObserver(event)
		}
		return
	}
	eventKeycode := uint8(keycode)
	event := input.NewKeyEvent(eventKeycode, kind == C.KeyPress, listener.keyNames[eventKeycode])
	event.Timestamp = uint32(timestamp)
	event.Repeat = listener.keyRepeats.Observe(event)
	listener.intent.Observe(event)
	if listener.pointerObserver != nil {
		listener.pointerObserver(event)
	}
	select {
	case listener.events <- event:
	default:
		listener.overflow.Add(1)
	}
}

func (listener *Listener) SetSecureInputActive(active bool) {
	listener.secureMutex.Lock()
	defer listener.secureMutex.Unlock()
	listener.secure.Store(active)
	listener.intent.Reset()
	listener.keyRepeats.Reset()
	for {
		select {
		case <-listener.events:
		default:
			return
		}
	}
}
