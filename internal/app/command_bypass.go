package app

import (
	"sync"

	"git.stormux.org/storm/cthulhu/internal/platform/xorg"
)

// commandBypass owns the temporary command policy shared by command dispatch
// and focus observation. It lasts until another toggle, application departure,
// screen lock, or reader shutdown. Output policy is independent of bypass.
type commandBypass struct {
	mutex     sync.Mutex
	keys      interface{ SetCommandBypass(bool) }
	active    bool
	pid       int
	bus       string
	nativePID bool
}

func (bypass *commandBypass) enabled() bool {
	if bypass == nil {
		return false
	}
	bypass.mutex.Lock()
	defer bypass.mutex.Unlock()
	return bypass.active
}

func (bypass *commandBypass) toggle() string {
	if bypass == nil {
		return "Command bypass is unavailable on this display backend."
	}
	bypass.mutex.Lock()
	defer bypass.mutex.Unlock()
	bypass.active = !bypass.active
	bypass.keys.SetCommandBypass(bypass.active)
	if bypass.active {
		return "Cthulhu command keys off."
	}
	return "Cthulhu command keys on."
}

func (bypass *commandBypass) restore() {
	if bypass == nil {
		return
	}
	bypass.mutex.Lock()
	defer bypass.mutex.Unlock()
	bypass.restoreLocked()
}

func (bypass *commandBypass) restoreLocked() {
	if bypass.active {
		bypass.active = false
		bypass.keys.SetCommandBypass(false)
	}
}

func (bypass *commandBypass) observeForeground(client xorg.Foreground) {
	if bypass == nil || !client.Known {
		return
	}
	bypass.mutex.Lock()
	defer bypass.mutex.Unlock()
	if client.Window == 0 || bypass.pid > 0 && client.PID > 0 && bypass.pid != client.PID {
		bypass.restoreLocked()
		bypass.bus = ""
	}
	bypass.nativePID = client.Window != 0 && client.PID > 0
	if client.Window == 0 || client.PID > 0 {
		bypass.pid = client.PID
	}
}

func (bypass *commandBypass) observeApplication(bus string) {
	if bypass == nil || bus == "" {
		return
	}
	bypass.mutex.Lock()
	defer bypass.mutex.Unlock()
	// Native process identity also covers applications without AT-SPI and
	// keeps browser content processes from looking like application switches.
	if !bypass.nativePID && bypass.bus != "" && bypass.bus != bus {
		bypass.restoreLocked()
	}
	bypass.bus = bus
}
