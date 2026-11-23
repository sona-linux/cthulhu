package tentacle

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestApplicationCommandRegistration(t *testing.T) {
	var registration Registration
	raw := `{"protocol":{"major":1,"minor":1},"session":"test","commands":[{"id":"click","title":"Click","application":"ck3","presentation":true,"interaction":true,"bindings":[{"layout":"desktop","scope":"global","key":"Ctrl+D"}]}]}`
	if err := decodeStrict([]byte(raw), &registration); err != nil {
		t.Fatal(err)
	}
	if err := validateRegistrationVersion(registration, "test", Version{Major: 1, Minor: 1}); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(registration)
	if string(data) == "" {
		t.Fatal("empty registration")
	}
	for _, app := range []string{"ck3\n", string([]byte{0xff})} {
		registration.Commands[0].Application = app
		if validateRegistrationVersion(registration, "test", Version{Major: 1, Minor: 1}) == nil {
			t.Errorf("accepted application %q", app)
		}
	}
}

func TestApplicationBindingStatusesUseApplicationScope(t *testing.T) {
	manager, err := NewManager(DefaultLimits(), nil)
	if err != nil {
		t.Fatal(err)
	}
	commands := []Command{{ID: "center", Application: "ck3", Bindings: []Binding{{Layout: "desktop", Scope: "global", Key: "Shift+1"}}}}
	statuses := resolveBindings("ck3", commands, manager.occupiedBindings(), manager.occupiedBindings(true))
	if len(statuses) != 1 || !statuses[0].Bound {
		t.Fatalf("browser default blocked application: %+v", statuses)
	}
}

func TestApplicationAndAutomationGrantsAreIndependent(t *testing.T) {
	scoped := Command{ID: "scoped", Title: "Scoped", Application: "example"}
	spec := Spec{ID: "test", Program: []string{"/bin/true"}, SessionEvents: true, ApplicationBindings: true}
	if err := validateCommandAccess(scoped, spec); err != nil {
		t.Fatal(err)
	}
	command := scoped
	command.Automation = true
	command.Presentation = true
	command.Interaction = true
	spec.Presentation = true
	spec.Interaction = true
	if validateCommandAccess(command, spec) == nil {
		t.Fatal("interaction grant authorized automation")
	}
	spec.Automation = true
	if err := validateCommandAccess(command, spec); err != nil {
		t.Fatal(err)
	}
	spec.SessionEvents = false
	if validateSpec(spec) == nil {
		t.Fatal("extensions allowed without negotiation")
	}
}

func TestApplicationAutomationRegistryRoundTrip(t *testing.T) {
	registry := &Registry{Path: filepath.Join(t.TempDir(), "tentacles.toml")}
	if _, err := registry.Load(); err != nil {
		t.Fatal(err)
	}
	entry := Entry{ID: "extension", Program: []string{"/bin/true"}, SessionEvents: true, ApplicationBindings: true, Automation: true, Presentation: true, Interaction: true}
	if err := registry.Save([]Entry{entry}); err != nil {
		t.Fatal(err)
	}
	loaded, err := (&Registry{Path: registry.Path}).Load()
	if err != nil || len(loaded) != 1 {
		t.Fatal(loaded, err)
	}
	if !loaded[0].Spec().Automation || !loaded[0].Spec().ApplicationBindings {
		t.Fatal("extension opt-ins lost on restart")
	}
}

func TestApplicationDeclarationRequiresNegotiation(t *testing.T) {
	command := Command{ID: "probe", Title: "Scoped", Application: "Example App"}
	spec := Spec{ID: "probe", Program: []string{"/bin/true"}, SessionEvents: true}
	if validateCommandAccess(command, spec) == nil {
		t.Fatal("undeclared application API accepted")
	}
	spec.ApplicationBindings = true
	if err := validateCommandAccess(command, spec); err != nil {
		t.Fatal(err)
	}
	spec.SessionEvents = false
	if validateSpec(spec) == nil {
		t.Fatal("application API accepted in legacy protocol")
	}
}
