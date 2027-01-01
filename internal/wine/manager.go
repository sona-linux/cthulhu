// Package wine supervises the optional installed Wine Access accessibility
// helper. Native Wine objects stay in that process; Go receives D-Bus messages.
package wine

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"git.stormux.org/storm/cthulhu/internal/wine/identity"
)

const managedKey = "CTHULHU_WINE_ACCESS_MANAGED"

type prefix struct {
	path, loader string
	// sandboxPID is a process in the program's sandbox, such as Flatpak's,
	// or zero. path and loader are then paths inside it.
	sandboxPID  int
	environment map[string]string
	programs    map[string]bool
}

type process struct {
	cmd            *exec.Cmd
	done           chan struct{}
	started        time.Time
	seen           time.Time
	failures       int
	next           time.Time
	stopping       atomic.Bool
	controllerOnly bool
	// launchedHelper and exclusions describe the most recent launch and
	// are written only by the poll goroutine. The ready fields are written
	// by the stderr copier for the launch generation that armed them
	// and read by the poll goroutine.
	launchedHelper  string
	exclusions      map[string]bool
	generation      atomic.Uint64
	readySeen       atomic.Bool
	readyExclusions atomic.Int64
}

// Settings is one snapshot of the reader's Wine values. The manager never
// keeps its own copy across polls: each poll and helper spawn works from a
// fresh snapshot, so settings applied after startup take effect with no
// reader restart.
type Settings struct {
	ControllerOnly   bool
	ExcludedPrograms []string
}

type Manager struct {
	logger   *slog.Logger
	helper   string
	procRoot string
	cancel   context.CancelFunc
	done     chan struct{}
	// SettingsSource supplies the live Wine settings. It is installed
	// before Start and read only by the poll goroutine, once per poll;
	// spawns made by that poll use that same snapshot. A nil source
	// yields empty settings.
	SettingsSource func() Settings
	// unconfirmed remembers helper binaries whose ready record did not
	// confirm the exclusions sent, keyed by the installed helper path
	// (manager.helper), never the launched path: one binary may launch
	// directly or from a staged digest directory depending on the prefix.
	// Later spawns of such a binary go wholesale directly.
	unconfirmedMu sync.Mutex
	unconfirmed   map[string]bool
}

func (manager *Manager) helperUnconfirmed() bool {
	manager.unconfirmedMu.Lock()
	defer manager.unconfirmedMu.Unlock()
	return manager.unconfirmed[manager.helper]
}

func (manager *Manager) markUnconfirmed() {
	manager.unconfirmedMu.Lock()
	defer manager.unconfirmedMu.Unlock()
	if manager.unconfirmed == nil {
		manager.unconfirmed = make(map[string]bool)
	}
	manager.unconfirmed[manager.helper] = true
}

func New(logger *slog.Logger) *Manager {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Manager{logger: logger, helper: helperPath(), procRoot: "/proc"}
}

func helperPath() string {
	return findHelper([]string{
		filepath.Join(os.Getenv("HOME"), ".local", "libexec", "wine-access", "wine-access.exe"),
		filepath.Join(os.Getenv("HOME"), ".local", "libexec", "cthulhu", "wine", "cthulhu-wine-access.exe"),
		"/usr/local/libexec/wine-access/wine-access.exe",
		"/usr/libexec/wine-access/wine-access.exe",
		"/usr/libexec/cthulhu/wine/cthulhu-wine-access.exe",
	})
}

func findHelper(candidates []string) string {
	if path := os.Getenv("CTHULHU_WINE_ACCESS_HELPER"); executable(path) {
		return path
	}
	for _, path := range candidates {
		if executable(path) {
			return path
		}
	}
	for _, name := range []string{"wine-access.exe", "cthulhu-wine-access.exe"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

func executable(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0
}

func (manager *Manager) Start(ctx context.Context) error {
	if manager.helper == "" {
		manager.logger.Info("Wine accessibility helper unavailable")
		return nil
	}
	if manager.cancel != nil {
		return errors.New("Wine accessibility manager already started")
	}
	workerCtx, cancel := context.WithCancel(ctx)
	manager.cancel = cancel
	manager.done = make(chan struct{})
	go manager.run(workerCtx)
	return nil
}

func (manager *Manager) Stop(ctx context.Context) error {
	if manager.cancel == nil {
		return nil
	}
	manager.cancel()
	select {
	case <-manager.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (manager *Manager) run(ctx context.Context) {
	defer close(manager.done)
	active := make(map[string]*process)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	manager.poll(active)
	for {
		select {
		case <-ctx.Done():
			for _, child := range active {
				stop(child)
			}
			return
		case <-ticker.C:
			manager.poll(active)
		}
	}
}

func (manager *Manager) currentSettings() Settings {
	if manager.SettingsSource == nil {
		return Settings{}
	}
	return manager.SettingsSource()
}

func (manager *Manager) poll(active map[string]*process) {
	now := time.Now()
	// Read the live settings once per poll. Restart decisions and every
	// spawn in this poll use this snapshot, so a value applied between
	// polls governs the next poll and spawn without a reader restart.
	settings := manager.currentSettings()
	discovered := discover(manager.procRoot, uint32(os.Getuid()), os.Getenv("DISPLAY"))
	for path, source := range discovered {
		child := active[path]
		if child == nil {
			child = &process{}
			active[path] = child
		}
		child.seen = now
		if child.cmd != nil {
			select {
			case <-child.done:
				if now.Sub(child.started) < 10*time.Second {
					child.failures++
				} else {
					child.failures = 0
				}
				child.next = now.Add(backoff(child.failures))
				child.cmd = nil
			default:
				if manager.restartRunningHelper(child, source, settings) {
					stop(child)
				} else {
					continue
				}
			}
		}
		if now.Before(child.next) {
			continue
		}
		if err := manager.launch(child, source, now, settings); err != nil {
			child.failures++
			child.next = now.Add(backoff(child.failures))
			manager.logger.Warn("start Wine accessibility helper", "error", err)
		}
	}
	for path, child := range active {
		if _, found := discovered[path]; !found && now.Sub(child.seen) >= 10*time.Second {
			stop(child)
			delete(active, path)
		}
	}
}

// restartRunningHelper decides whether a running helper must restart to
// gain protection it lacks. Restarts only ever add protection: a wholesale
// helper never restarts here, and removing a listing or clearing the
// global switch never downgrades a running helper.
func (manager *Manager) restartRunningHelper(child *process, source prefix, settings Settings) bool {
	if child.controllerOnly {
		return false
	}
	if wholesaleControllerOnly(settings) || manager.helperUnconfirmed() {
		return true
	}
	if child.readySeen.Load() && int(child.readyExclusions.Load()) != len(child.exclusions) {
		manager.markUnconfirmed()
		manager.logger.Warn("Wine accessibility helper did not confirm hook exclusions; restarting without dialog reading",
			"sent", len(child.exclusions), "reported", child.readyExclusions.Load())
		return true
	}
	// A newly listed program that is currently discovered but lacks its
	// flag restarts the helper once, in the same mode, now carrying it.
	// Listings for programs that are not running wait for the next spawn.
	for _, name := range exclusionNames(settings) {
		if source.programs[name] && !child.exclusions[name] {
			return true
		}
	}
	return false
}

func backoff(failures int) time.Duration {
	if failures > 6 {
		failures = 6
	}
	return time.Duration(1<<failures) * time.Second
}

func (manager *Manager) launch(child *process, source prefix, now time.Time, settings Settings) error {
	helper := manager.helper
	if source.sandboxPID == 0 {
		staged, err := stageHelper(manager.helper, source.environment)
		if err != nil {
			return err
		}
		helper = staged
	}
	controllerOnly := child.controllerOnly || wholesaleControllerOnly(settings) ||
		manager.helperUnconfirmed()
	arguments := helperArguments(controllerOnly, settings)
	cmd := exec.Command(helper, arguments...)
	if source.sandboxPID != 0 {
		cmd = sandboxCommand(helper, source.sandboxPID, arguments)
	}
	diagnostics := newHelperDiagnostics()
	generation := child.generation.Add(1)
	child.readySeen.Store(false)
	child.readyExclusions.Store(0)
	diagnostics.onReady = func(ready helperReady) {
		if child.generation.Load() != generation {
			return
		}
		child.readyExclusions.Store(int64(ready.HookExclusions))
		child.readySeen.Store(true)
	}
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = diagnostics
	// Bound stderr draining if a Wine descendant retains the inherited pipe.
	cmd.WaitDelay = 200 * time.Millisecond
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	environment := make([]string, 0, len(os.Environ())+8)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if key != "WINEESYNC" && key != "WINEFSYNC" {
			environment = append(environment, entry)
		}
	}
	// Hooks need the application's display, but D-Bus requests go to this
	// reader's session. Applications launched from another session bus must
	// not redirect the helper away from the service supervising it.
	// The sandbox launcher takes the display from the program itself and
	// needs this reader's own runtime directory.
	for _, key := range []string{"DISPLAY", "WAYLAND_DISPLAY", "XAUTHORITY", "XDG_RUNTIME_DIR", "WINEESYNC", "WINEFSYNC"} {
		if source.sandboxPID != 0 && !strings.HasPrefix(key, "WINE") {
			continue
		}
		if value := source.environment[key]; value != "" {
			environment = append(environment, key+"="+value)
		}
	}
	environment = append(environment, "WINEPREFIX="+source.path, managedKey+"=1")
	if source.loader != "" {
		environment = append(environment, "WINELOADER="+source.loader)
	}
	cmd.Env = environment
	if err := cmd.Start(); err != nil {
		return err
	}
	child.cmd, child.done, child.started = cmd, make(chan struct{}), now
	child.stopping.Store(false)
	child.controllerOnly = controllerOnly
	child.launchedHelper = helper
	child.exclusions = make(map[string]bool)
	for _, name := range exclusionNames(settings) {
		child.exclusions[name] = true
	}
	logger := manager.logger.With("helper_pid", cmd.Process.Pid)
	// Mirror the other reader's helper-start evidence: sorted discovered
	// program names and the exact extra helper arguments.
	programs := make([]string, 0, len(source.programs))
	for name := range source.programs {
		programs = append(programs, name)
	}
	sort.Strings(programs)
	logger.Info("Wine accessibility helper started",
		"programs", mirroredStringList(programs), "extra", mirroredStringList(arguments))
	logger.Debug("Wine accessibility helper launch configuration", "executable", cmd.Path,
		"wine_loader", source.loader, "wine_prefix", source.path, "sandbox_pid", source.sandboxPID)
	go diagnostics.logRecords(logger)
	go manager.wait(cmd, child, diagnostics, logger)
	return nil
}

// mirroredStringList formats values as the other reader's spawn log does
// (a Python list of repr strings), so both readers' helper-start records
// can be compared directly.
func mirroredStringList(values []string) string {
	parts := make([]string, len(values))
	for index, value := range values {
		parts[index] = mirroredString(value)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func mirroredString(value string) string {
	quote := "'"
	if strings.Contains(value, "'") && !strings.Contains(value, `"`) {
		quote = `"`
	}
	var builder strings.Builder
	builder.WriteString(quote)
	for _, char := range value {
		if char == '\\' || string(char) == quote {
			builder.WriteByte('\\')
		}
		builder.WriteRune(char)
	}
	builder.WriteString(quote)
	return builder.String()
}

func (manager *Manager) wait(cmd *exec.Cmd, child *process, diagnostics *helperDiagnostics, logger *slog.Logger) {
	err := cmd.Wait()
	diagnostics.finish()
	// Preserve record order at normal exit without letting a slow log sink
	// hold process supervision indefinitely.
	select {
	case <-diagnostics.done:
	case <-time.After(100 * time.Millisecond):
	}
	if err != nil && !child.stopping.Load() {
		logger.Warn("Wine accessibility helper exited", "error", err)
	} else {
		logger.Info("Wine accessibility helper exited", "requested_stop", child.stopping.Load())
	}
	close(child.done)
}

func stop(child *process) {
	if child.cmd == nil {
		return
	}
	select {
	case <-child.done:
		child.cmd = nil
		return
	default:
	}
	child.stopping.Store(true)
	_ = child.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-child.done:
	case <-time.After(2 * time.Second):
		_ = child.cmd.Process.Kill()
		<-child.done
	}
	child.cmd = nil
}

// discover finds the Wine programs to serve. Programs on a display other than
// the reader's, such as a virtual one for tests, belong to another session.
func discover(root string, uid uint32, display string) map[string]prefix {
	result := make(map[string]prefix)
	entries, err := os.ReadDir(root)
	if err != nil {
		return result
	}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		base := filepath.Join(root, entry.Name())
		info, err := os.Stat(base)
		if err != nil {
			continue
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || stat.Uid != uid {
			continue
		}
		exe, err := os.Readlink(filepath.Join(base, "exe"))
		if err != nil {
			continue
		}
		if !identity.IsLoader(exe) {
			continue
		}
		commandLine, err := os.ReadFile(filepath.Join(base, "cmdline"))
		if err != nil || !applicationProcess(string(commandLine)) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(base, "environ"))
		if err != nil {
			continue
		}
		environment := make(map[string]string)
		for _, item := range strings.Split(string(raw), "\x00") {
			key, value, found := strings.Cut(item, "=")
			if found {
				environment[key] = value
			}
		}
		if environment[managedKey] == "1" {
			continue
		}
		namespace, files := sandbox(root, entry.Name())
		if !sameDisplay(files, environment["DISPLAY"], display) {
			continue
		}
		path := identity.Prefix(environment)
		if files != "" {
			path = identity.SandboxPrefix(environment)
		}
		if path == "" {
			continue
		}
		loader := wineLoader(files, exe, environment["WINELOADER"])
		key, sandboxPID := path, 0
		if files != "" {
			// The same path is another prefix in every sandbox.
			key, sandboxPID = path+" in "+namespace, pid
		}
		programs := map[string]bool{programName(string(commandLine)): true}
		if previous, ok := result[key]; ok {
			previous.programs[programName(string(commandLine))] = true
			continue
		}
		result[key] = prefix{path: path, loader: loader, sandboxPID: sandboxPID, environment: environment, programs: programs}
	}
	return result
}

// Wine services use the same Unix loader as applications and can outlive them.
// Counting them keeps the helper alive indefinitely and can open an otherwise
// unused virtual desktop when the reader starts.
func applicationProcess(commandLine string) bool {
	arguments := strings.Split(commandLine, "\x00")
	program := strings.ToLower(strings.TrimSpace(arguments[0]))
	if program == "" {
		return false
	}
	normalized := strings.ReplaceAll(program, "\\", "/")
	if strings.HasSuffix(normalized, "/windows/system32/steam.exe") || strings.HasSuffix(normalized, "/windows/syswow64/steam.exe") {
		return false
	}
	program = filepath.Base(normalized)
	switch program {
	case "", "xalia.exe", "conhost.exe", "tabtip.exe", "start.exe", "services.exe", "winedevice.exe", "svchost.exe", "plugplay.exe", "rpcss.exe", "lsass.exe", "wineboot.exe", "winemenubuilder.exe":
		return false
	case "explorer.exe":
		// Ordinary Explorer windows are applications; its desktop host is not.
		for _, argument := range arguments[1:] {
			argument = strings.ToLower(strings.TrimSpace(argument))
			if argument == "/desktop" || strings.HasPrefix(argument, "/desktop=") {
				return false
			}
		}
	}
	return true
}
