package wine

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDiscoverWinePrefixesAndExcludeManagedHelper(t *testing.T) {
	root := t.TempDir()
	loader := filepath.Join(root, "wine-preloader")
	if err := os.WriteFile(loader, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	prefixPath := filepath.Join(root, "prefix")
	if err := os.Mkdir(prefixPath, 0700); err != nil {
		t.Fatal(err)
	}
	procRoot := filepath.Join(root, "proc")
	if err := os.Mkdir(procRoot, 0700); err != nil {
		t.Fatal(err)
	}
	makeProcess := func(pid int, exe, environment string) {
		t.Helper()
		path := filepath.Join(procRoot, strconv.Itoa(pid))
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(exe, filepath.Join(path, "exe")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "environ"), []byte(environment), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "cmdline"), []byte("C:\\app\\application.exe\x00"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	makeProcess(101, loader, "WINEPREFIX="+prefixPath+"\x00DISPLAY=:7\x00")
	makeProcess(102, loader, "WINEPREFIX="+prefixPath+"\x00"+managedKey+"=1\x00")
	makeProcess(103, "/bin/sleep", "WINEPREFIX="+prefixPath+"\x00")
	makeProcess(104, loader, "WINEPREFIX="+filepath.Join(root, "idle-prefix")+"\x00")
	if err := os.WriteFile(filepath.Join(procRoot, "104", "cmdline"), []byte("C:\\windows\\system32\\winedevice.exe\x00"), 0600); err != nil {
		t.Fatal(err)
	}
	got := discover(procRoot, uint32(os.Getuid()), "")
	if len(got) != 1 {
		t.Fatalf("prefixes = %+v, want one unmanaged Wine prefix", got)
	}
	selected := got[prefixPath]
	if selected.path != prefixPath || selected.environment["DISPLAY"] != ":7" {
		t.Fatalf("prefix = %+v", selected)
	}
	if selected.loader != "" {
		t.Fatalf("missing derived wine loader should fall back to launcher default, got %q", selected.loader)
	}
}

func TestDiscoverDefaultWinePrefix(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, test := range []struct {
		name, extra, want string
	}{
		{name: "unset prefix", want: "home/.wine"},
		{name: "empty prefix", extra: "WINEPREFIX=\x00", want: "home/.wine"},
		{name: "explicit prefix", extra: "WINEPREFIX={root}/custom\x00STEAM_COMPAT_DATA_PATH={root}/steam\x00", want: "custom"},
		{name: "Steam prefix", extra: "STEAM_COMPAT_DATA_PATH={root}/steam\x00", want: "steam/pfx"},
		{name: "managed helper", extra: managedKey + "=1\x00"},
		{name: "missing home", extra: "HOME=\x00"},
		{name: "relative home", extra: "HOME=relative\x00"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			loader := filepath.Join(root, "wine")
			if err := os.WriteFile(loader, []byte("#!/bin/sh\n"), 0700); err != nil {
				t.Fatal(err)
			}
			proc := filepath.Join(root, "200")
			if err := os.Mkdir(proc, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(loader, filepath.Join(proc, "exe")); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(proc, "cmdline"), []byte("application.exe\x00"), 0600); err != nil {
				t.Fatal(err)
			}
			environment := "HOME=" + filepath.Join(root, "home") + "\x00DISPLAY=:7\x00" +
				strings.ReplaceAll(test.extra, "{root}", root)
			if err := os.WriteFile(filepath.Join(proc, "environ"), []byte(environment), 0600); err != nil {
				t.Fatal(err)
			}
			got := discover(root, uint32(os.Getuid()), "")
			if test.want == "" {
				if len(got) != 0 {
					t.Fatalf("prefixes = %+v, want none", got)
				}
				return
			}
			want := filepath.Join(root, test.want)
			if len(got) != 1 {
				t.Fatalf("prefixes = %+v, want only %q", got, want)
			}
			selected := got[want]
			if selected.path != want || selected.loader != loader || selected.environment["DISPLAY"] != ":7" {
				t.Fatalf("prefix = %+v, want %q with its loader and display", selected, want)
			}
		})
	}
}

func TestHelperPathPrefersConfiguredThenLocalHelper(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("CTHULHU_WINE_ACCESS_HELPER", "")

	legacy := filepath.Join(root, ".local", "libexec", "cthulhu", "wine", "cthulhu-wine-access.exe")
	if err := os.MkdirAll(filepath.Dir(legacy), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if got := helperPath(); got != legacy {
		t.Fatalf("helperPath() = %q, want existing user helper %q", got, legacy)
	}

	local := filepath.Join(root, ".local", "libexec", "wine-access", "wine-access.exe")
	if err := os.MkdirAll(filepath.Dir(local), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(local, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if got := helperPath(); got != local {
		t.Fatalf("helperPath() = %q, want %q", got, local)
	}

	configured := filepath.Join(root, "configured-helper")
	if err := os.WriteFile(configured, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CTHULHU_WINE_ACCESS_HELPER", configured)
	if got := helperPath(); got != configured {
		t.Fatalf("helperPath() = %q, want %q", got, configured)
	}
}

func TestFindHelperPrecedenceAndExecutableFiltering(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CTHULHU_WINE_ACCESS_HELPER", "")
	t.Setenv("PATH", root)
	candidates := []string{
		filepath.Join(root, "user", "wine-access.exe"),
		filepath.Join(root, "usr-local", "wine-access.exe"),
		filepath.Join(root, "usr", "wine-access.exe"),
	}
	for _, path := range candidates {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if got := findHelper(candidates); got != "" {
		t.Fatalf("missing helpers = %q, want empty", got)
	}
	legacy := filepath.Join(root, "cthulhu-wine-access.exe")
	pathHelper := filepath.Join(root, "wine-access.exe")
	for _, path := range []string{legacy, pathHelper, candidates[2], candidates[1], candidates[0]} {
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0700); err != nil {
			t.Fatal(err)
		}
		if got := findHelper(candidates); got != path {
			t.Fatalf("findHelper() = %q, want %q", got, path)
		}
	}
	if err := os.Chmod(candidates[0], 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CTHULHU_WINE_ACCESS_HELPER", candidates[0])
	if got := findHelper(candidates); got != candidates[1] {
		t.Fatalf("non-executable override/user helper = %q, want %q", got, candidates[1])
	}
	t.Setenv("CTHULHU_WINE_ACCESS_HELPER", root)
	if got := findHelper(candidates); got != candidates[1] {
		t.Fatalf("directory override = %q, want %q", got, candidates[1])
	}
	t.Setenv("CTHULHU_WINE_ACCESS_HELPER", pathHelper)
	if got := findHelper(candidates); got != pathHelper {
		t.Fatalf("executable override = %q, want %q", got, pathHelper)
	}
}

func TestManagerLaunchesAndStopsHelperForActivePrefix(t *testing.T) {
	root := t.TempDir()
	procRoot := filepath.Join(root, "proc")
	if err := os.Mkdir(procRoot, 0700); err != nil {
		t.Fatal(err)
	}
	loader := filepath.Join(root, "wine")
	if err := os.WriteFile(loader, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	prefixPath := filepath.Join(root, "prefix")
	if err := os.Mkdir(prefixPath, 0700); err != nil {
		t.Fatal(err)
	}
	proc := filepath.Join(procRoot, "300")
	if err := os.Mkdir(proc, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(loader, filepath.Join(proc, "exe")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proc, "cmdline"), []byte("application.exe\x00"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proc, "environ"), []byte("WINEPREFIX="+prefixPath+"\x00WINELOADER="+loader+"\x00DBUS_SESSION_BUS_ADDRESS=unix:path=/application-bus\x00DISPLAY=:7\x00"), 0600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(root, "helper-output")
	t.Setenv("CTHULHU_TEST_WINE_OUTPUT", output)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/reader-bus")
	helper := filepath.Join(root, "helper")
	// Publish the complete environment atomically; printf can issue multiple writes.
	script := "#!/bin/sh\nprintf '%s\\n' \"$WINEPREFIX\" \"$CTHULHU_WINE_ACCESS_MANAGED\" \"$DBUS_SESSION_BUS_ADDRESS\" \"$DISPLAY\" > \"$CTHULHU_TEST_WINE_OUTPUT.tmp\"\nmv \"$CTHULHU_TEST_WINE_OUTPUT.tmp\" \"$CTHULHU_TEST_WINE_OUTPUT\"\nexec sleep 30\n"
	if err := os.WriteFile(helper, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	manager := &Manager{logger: slog.New(slog.DiscardHandler), helper: helper, procRoot: procRoot}
	if err := manager.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer manager.Stop(context.Background())
	deadline := time.Now().Add(time.Second)
	var contents []byte
	for time.Now().Before(deadline) {
		contents, _ = os.ReadFile(output)
		if len(contents) != 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if string(contents) != prefixPath+"\n1\nunix:path=/reader-bus\n:7\n" {
		t.Fatalf("helper environment = %q", contents)
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := manager.Stop(stopCtx); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverSteamCompatPrefix(t *testing.T) {
	root := t.TempDir()
	loader := filepath.Join(root, "wine")
	if err := os.WriteFile(loader, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	proc := filepath.Join(root, "200")
	if err := os.Mkdir(proc, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(loader, filepath.Join(proc, "exe")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proc, "cmdline"), []byte("application.exe\x00"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proc, "environ"), []byte(strings.Join([]string{
		"STEAM_COMPAT_DATA_PATH=" + root, "WINELOADER=" + loader, ""}, "\x00")), 0600); err != nil {
		t.Fatal(err)
	}
	got := discover(root, uint32(os.Getuid()), "")
	selected := got[filepath.Join(root, "pfx")]
	if selected.loader != loader {
		t.Fatalf("Steam loader = %q, want %q", selected.loader, loader)
	}
}

func TestApplicationProcessExcludesWineServices(t *testing.T) {
	for _, program := range []string{"services.exe", "winedevice.exe", "svchost.exe", "plugplay.exe", "rpcss.exe", "lsass.exe", "wineboot.exe", "winemenubuilder.exe"} {
		if applicationProcess("C:\\windows\\system32\\" + strings.ToUpper(program) + "\x00") {
			t.Errorf("Wine service %q counted as an application", program)
		}
	}
	for _, test := range []struct {
		commandLine string
		want        bool
	}{
		{"", false},
		{"C:\\windows\\explorer.exe\x00/desktop\x00", false},
		{"C:\\windows\\explorer.exe\x00/DESKTOP=Default,1024x768\x00", false},
		{"C:\\windows\\explorer.exe\x00C:\\documents\x00", true},
		{"C:\\Program Files\\Application\\app.exe\x00/desktop\x00", true},
		{"C:\\windows\\system32\\notepad.exe\x00", true},
		{"/usr/bin/wine\x00application.exe\x00", true},
	} {
		if got := applicationProcess(test.commandLine); got != test.want {
			t.Errorf("applicationProcess(%q) = %v, want %v", test.commandLine, got, test.want)
		}
	}
}

func TestManagerStopsHelperWhenOnlyWineServicesRemain(t *testing.T) {
	root := t.TempDir()
	proc := filepath.Join(root, "101")
	if err := os.Mkdir(proc, 0700); err != nil {
		t.Fatal(err)
	}
	loader := filepath.Join(root, "wine")
	helper := filepath.Join(root, "helper")
	for _, path := range []string{loader, helper} {
		if err := os.WriteFile(path, []byte("#!/bin/sh\nexec sleep 30\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(loader, filepath.Join(proc, "exe")); err != nil {
		t.Fatal(err)
	}
	prefixPath := filepath.Join(root, "prefix")
	if err := os.WriteFile(filepath.Join(proc, "environ"), []byte("WINEPREFIX="+prefixPath+"\x00"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proc, "cmdline"), []byte("application.exe\x00"), 0600); err != nil {
		t.Fatal(err)
	}
	manager := &Manager{logger: slog.New(slog.DiscardHandler), helper: helper, procRoot: root}
	active := make(map[string]*process)
	manager.poll(active)
	child := active[prefixPath]
	if child == nil || child.cmd == nil {
		t.Fatal("application did not start a helper")
	}
	defer stop(child)
	if err := os.WriteFile(filepath.Join(proc, "cmdline"), []byte("C:\\windows\\system32\\winedevice.exe\x00"), 0600); err != nil {
		t.Fatal(err)
	}
	manager.poll(active)
	if child.cmd == nil {
		t.Fatal("helper stopped before the idle grace period")
	}
	child.seen = time.Now().Add(-11 * time.Second)
	manager.poll(active)
	if len(active) != 0 || child.cmd != nil {
		t.Fatal("Wine service kept the helper alive after the idle grace period")
	}
	manager.poll(active)
	if len(active) != 0 {
		t.Fatal("Wine service restarted the helper")
	}
}

func TestUnconfirmedHelperMemorySpansStagedAndUnstagedLaunches(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	helper := filepath.Join(root, "installed", "wine-access.exe")
	writeHelperFile(t, helper, "#!/bin/sh\nexec sleep 30\n")
	for _, name := range []string{"wine-access.exe.so", "wine-access-menu.dll", "wine-access-menu32.dll", "wine-access-menu-host32.exe"} {
		writeHelperFile(t, filepath.Join(filepath.Dir(helper), name), name)
	}
	manager := &Manager{helper: helper, logger: slog.New(slog.DiscardHandler)}
	settings := Settings{ExcludedPrograms: []string{"game.exe"}}

	// First launch is staged (pressure-vessel) and does not confirm its
	// exclusions, so the installed binary is remembered as unconfirmed.
	staged := &process{}
	source := prefix{path: root, environment: map[string]string{"PRESSURE_VESSEL_RUNTIME": "runtime"}}
	if err := manager.launch(staged, source, time.Now(), settings); err != nil {
		t.Fatal(err)
	}
	defer stop(staged)
	if staged.launchedHelper == helper {
		t.Fatal("pressure-vessel launch was not staged")
	}
	if staged.controllerOnly {
		t.Fatal("first launch went wholesale before any mismatch")
	}
	staged.readySeen.Store(true)
	staged.readyExclusions.Store(0)
	if !manager.restartRunningHelper(staged, source, settings) {
		t.Fatal("unconfirmed staged helper did not restart wholesale")
	}

	// The same installed binary launched unstaged must go wholesale
	// directly, not get a fresh non-wholesale start.
	unstaged := &process{}
	if err := manager.launch(unstaged, prefix{path: root}, time.Now(), settings); err != nil {
		t.Fatal(err)
	}
	defer stop(unstaged)
	if unstaged.launchedHelper != helper {
		t.Fatalf("unstaged launch used %q, want installed %q", unstaged.launchedHelper, helper)
	}
	if !unstaged.controllerOnly {
		t.Fatal("unconfirmed memory did not carry from staged to unstaged launch")
	}
}

// A Wine launcher process can outlive the helper main process it
// started (for example when the helper exits against the desktop
// singleton). Liveness of that launcher must not count as a running
// helper: a launch that never publishes its ready record is stopped,
// backed off, and relaunched, while a ready launch is left alone.
func TestManagerRestartsHelperThatNeverBecomesReady(t *testing.T) {
	t.Setenv("WINE_ACCESS_NO_DIALOG_READER", "")
	root := t.TempDir()
	procRoot := filepath.Join(root, "proc")
	loader := filepath.Join(root, "wine")
	writeHelperFile(t, loader, "loader")
	base := filepath.Join(procRoot, "101")
	writeHelperFile(t, filepath.Join(base, "cmdline"), "launcher.exe\x00")
	writeHelperFile(t, filepath.Join(base, "environ"), "WINEPREFIX="+root+"\x00")
	if err := os.Symlink(loader, filepath.Join(base, "exe")); err != nil {
		t.Fatal(err)
	}
	helper := filepath.Join(root, "helper")
	writeHelperFile(t, helper, "#!/bin/sh\nexec sleep 30\n")

	manager := New(nil)
	manager.helper, manager.procRoot = helper, procRoot
	manager.readyTimeout = time.Minute
	active := map[string]*process{}
	defer func() {
		for _, child := range active {
			stop(child)
		}
	}()

	manager.poll(active)
	child := active[root]
	if child == nil || child.cmd == nil {
		t.Fatal("helper did not start")
	}
	firstPID := child.cmd.Process.Pid

	// Still inside the ready window: the launch is left alone.
	manager.poll(active)
	if child.cmd == nil || child.cmd.Process.Pid != firstPID {
		t.Fatal("helper restarted before its ready timeout")
	}

	// Past the window with no ready record: the launch is stopped and
	// backed off instead of trusted for the prefix's lifetime.
	child.started = time.Now().Add(-2 * time.Minute)
	manager.poll(active)
	if child.cmd != nil {
		t.Fatal("unready helper was not stopped after its ready timeout")
	}
	if child.failures != 1 || !child.next.After(time.Now()) {
		t.Fatalf("unready helper retry state = failures %d, next %v", child.failures, child.next)
	}

	// After the backoff the prefix gets a fresh launch.
	child.next = time.Time{}
	manager.poll(active)
	if child.cmd == nil || child.cmd.Process.Pid == firstPID {
		t.Fatal("unready helper was not relaunched after its backoff")
	}
	secondPID := child.cmd.Process.Pid

	// A launch that published its ready record is never timed out.
	child.readySeen.Store(true)
	child.started = time.Now().Add(-time.Hour)
	manager.poll(active)
	if child.cmd == nil || child.cmd.Process.Pid != secondPID {
		t.Fatal("ready helper was restarted by the ready timeout")
	}
}

// A ready helper's main process is spawned by the prefix's
// wineserver and exits with that session, while its start.exe
// launcher can hang forever. The manager must not trust the ready
// record for the prefix's lifetime: when discovery stops seeing the
// main process, the launch is stopped, backed off, and relaunched,
// and a launch whose main process discovery sees is left alone.
func TestManagerRestartsHelperWhoseMainProcessExited(t *testing.T) {
	t.Setenv("WINE_ACCESS_NO_DIALOG_READER", "")
	root := t.TempDir()
	procRoot := filepath.Join(root, "proc")
	loader := filepath.Join(root, "wine")
	writeHelperFile(t, loader, "loader")
	base := filepath.Join(procRoot, "101")
	writeHelperFile(t, filepath.Join(base, "cmdline"), "launcher.exe\x00")
	writeHelperFile(t, filepath.Join(base, "environ"), "WINEPREFIX="+root+"\x00")
	if err := os.Symlink(loader, filepath.Join(base, "exe")); err != nil {
		t.Fatal(err)
	}
	helper := filepath.Join(root, "helper")
	writeHelperFile(t, helper, "#!/bin/sh\nexec sleep 30\n")

	manager := New(nil)
	manager.helper, manager.procRoot = helper, procRoot
	active := map[string]*process{}
	defer func() {
		for _, child := range active {
			stop(child)
		}
	}()

	manager.poll(active)
	child := active[root]
	if child == nil || child.cmd == nil {
		t.Fatal("helper did not start")
	}
	firstPID := child.cmd.Process.Pid
	child.readySeen.Store(true)

	// The first poll that misses the main process only starts the
	// grace window; the launch is left alone.
	manager.poll(active)
	if child.cmd == nil || child.cmd.Process.Pid != firstPID {
		t.Fatal("ready helper restarted on the first missed discovery")
	}

	// Missing past the grace window: stopped and backed off.
	child.helperMissingSince = time.Now().Add(-helperGoneGrace - time.Second)
	manager.poll(active)
	if child.cmd != nil {
		t.Fatal("helper whose main process exited was not stopped")
	}
	if child.failures != 1 || !child.next.After(time.Now()) {
		t.Fatalf("exited helper retry state = failures %d, next %v", child.failures, child.next)
	}

	// Discovery now sees a helper main process for the prefix.
	main := filepath.Join(procRoot, "102")
	writeHelperFile(t, filepath.Join(main, "cmdline"), "Z:\\usr\\libexec\\wine-access\\wine-access.exe.so\x00")
	writeHelperFile(t, filepath.Join(main, "environ"), "WINEPREFIX="+root+"\x00"+managedKey+"=1\x00")
	if err := os.Symlink(loader, filepath.Join(main, "exe")); err != nil {
		t.Fatal(err)
	}
	if !discover(procRoot, uint32(os.Getuid()), "")[root].helperRunning {
		t.Fatal("discovery did not report the helper main process")
	}

	// After the backoff the prefix gets a fresh launch, and a ready
	// launch whose main process is present is never restarted.
	child.next = time.Time{}
	manager.poll(active)
	if child.cmd == nil || child.cmd.Process.Pid == firstPID {
		t.Fatal("exited helper was not relaunched after its backoff")
	}
	secondPID := child.cmd.Process.Pid
	child.readySeen.Store(true)
	child.helperMissingSince = time.Now().Add(-time.Hour)
	manager.poll(active)
	if child.cmd == nil || child.cmd.Process.Pid != secondPID {
		t.Fatal("helper with a running main process was restarted")
	}

	// The main process disappears again: the cleared grace re-arms, so
	// the first missed poll does not restart, and a launch that
	// served for a long run before losing its main process does not
	// ratchet the failure count.
	if err := os.RemoveAll(main); err != nil {
		t.Fatal(err)
	}
	manager.poll(active)
	if child.cmd == nil || child.cmd.Process.Pid != secondPID {
		t.Fatal("helper restarted without a fresh grace after its main process disappeared again")
	}
	child.helperMissingSince = time.Now().Add(-helperGoneGrace - time.Second)
	child.started = time.Now().Add(-time.Hour)
	manager.poll(active)
	if child.cmd != nil {
		t.Fatal("helper whose main process disappeared again was not stopped")
	}
	if child.failures != 0 || !child.next.After(time.Now()) {
		t.Fatalf("long-serving helper retry state = failures %d, next %v, want reset failures",
			child.failures, child.next)
	}
}

// The helper must join the pressure-vessel session of a Steam game:
// that session's wineserver spawns the helper main process and
// cannot see the host /usr, which is what selects helper staging. A
// host process for the same prefix (such as a mod launcher) is
// usually discovered first, so the container process's loader and
// environment must replace the host process's, while programs from
// both still merge.
func TestDiscoverPrefersPressureVesselSource(t *testing.T) {
	type discoveredProcess struct {
		pid, program, display, loader string
		container                     bool
	}
	for _, test := range []struct {
		name                        string
		processes                   []discoveredProcess
		wantDisplay, wantLoaderName string
	}{
		{name: "host discovered first", wantDisplay: ":2", wantLoaderName: "container-wine", processes: []discoveredProcess{
			{pid: "101", program: "modlauncher.exe", display: ":1", loader: "host-wine"},
			{pid: "102", program: "game.exe", display: ":2", loader: "container-wine", container: true},
		}},
		{name: "container discovered first", wantDisplay: ":2", wantLoaderName: "container-wine", processes: []discoveredProcess{
			{pid: "101", program: "game.exe", display: ":2", loader: "container-wine", container: true},
			{pid: "102", program: "modlauncher.exe", display: ":1", loader: "host-wine"},
		}},
		{name: "first of two containers stays", wantDisplay: ":2", wantLoaderName: "container-wine", processes: []discoveredProcess{
			{pid: "101", program: "game.exe", display: ":2", loader: "container-wine", container: true},
			{pid: "102", program: "othergame.exe", display: ":3", loader: "other-wine", container: true},
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			procRoot := filepath.Join(root, "proc")
			exe := filepath.Join(root, "wine")
			writeHelperFile(t, exe, "loader")
			for _, process := range test.processes {
				loader := filepath.Join(root, process.loader)
				writeHelperFile(t, loader, "loader")
				environment := "WINEPREFIX=" + root + "\x00WINELOADER=" + loader + "\x00DISPLAY=" + process.display + "\x00"
				if process.container {
					environment += "PRESSURE_VESSEL_RUNTIME=runtime\x00"
				}
				base := filepath.Join(procRoot, process.pid)
				writeHelperFile(t, filepath.Join(base, "cmdline"), process.program+"\x00")
				writeHelperFile(t, filepath.Join(base, "environ"), environment)
				if err := os.Symlink(exe, filepath.Join(base, "exe")); err != nil {
					t.Fatal(err)
				}
			}

			selected := discover(procRoot, uint32(os.Getuid()), "")[root]
			if want := filepath.Join(root, test.wantLoaderName); selected.loader != want ||
				selected.environment["DISPLAY"] != test.wantDisplay {
				t.Fatalf("source = loader %q, DISPLAY %q, want %q and %q",
					selected.loader, selected.environment["DISPLAY"], want, test.wantDisplay)
			}
			for _, process := range test.processes {
				if !selected.programs[process.program] {
					t.Fatalf("programs = %v, want %q merged in", selected.programs, process.program)
				}
			}
		})
	}
}

// The helper main process runs under the standard, legacy, or
// configured-custom program name (and the .so sidecar form); the
// session services around it must never be mistaken for it.
func TestHelperMainProcessNames(t *testing.T) {
	const standard = "/usr/libexec/wine-access/wine-access.exe"
	for _, test := range []struct {
		name, commandLine, helper string
		want                      bool
	}{
		{name: "installed main", commandLine: "Z:\\usr\\libexec\\wine-access\\wine-access.exe.so\x00", helper: standard, want: true},
		{name: "installed name", commandLine: "wine-access.exe\x00", helper: standard, want: true},
		{name: "legacy main", commandLine: "Z:\\home\\user\\.local\\libexec\\cthulhu\\wine\\cthulhu-wine-access.exe.so\x00", helper: "", want: true},
		{name: "legacy name", commandLine: "cthulhu-wine-access.exe\x00", helper: "", want: true},
		{name: "menu host", commandLine: "Z:\\usr\\libexec\\wine-access\\wine-access-menu-host32.exe\x00", helper: standard},
		{name: "start launcher", commandLine: "start.exe\x00/exec\x00Z:\\usr\\libexec\\wine-access\\wine-access.exe.so\x00", helper: standard},
		{name: "explorer", commandLine: "C:\\windows\\system32\\explorer.exe\x00/desktop\x00", helper: standard},
		{name: "custom main", commandLine: "Z:\\opt\\custom\\myreader.exe.so\x00", helper: "/opt/custom/myreader.exe", want: true},
		{name: "custom name", commandLine: "myreader.exe\x00", helper: "/opt/custom/myreader.exe", want: true},
		{name: "custom without configured helper", commandLine: "myreader.exe.so\x00", helper: ""},
		{name: "unrelated", commandLine: "game.exe\x00", helper: standard},
	} {
		if got := helperMainProcess(test.commandLine, test.helper); got != test.want {
			t.Errorf("%s: helperMainProcess = %v, want %v", test.name, got, test.want)
		}
	}
}
