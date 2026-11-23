package tentaclewire

import "testing"

func TestAutomationInteraction(t *testing.T) {
	good := `{"automation":{"actions":[{"kind":"move","x":5000,"y":5000},{"kind":"click","button":3,"modifier":"shift"},{"kind":"ocr-dismiss"},{"kind":"ocr-scan"}]},"done":true}`
	if _, err := DecodeInteraction([]byte(good)); err != nil {
		t.Fatalf("valid automation rejected: %v", err)
	}
	for _, raw := range []string{
		`{"automation":{"actions":[]},"done":true}`,
		`{"automation":{"actions":[{"kind":"ocr-scan"},{"kind":"move"}]},"done":true}`,
		`{"automation":{"actions":[{"kind":"move"},{"kind":"ocr-route"}]},"done":true}`,
		`{"automation":{"actions":[{"kind":"key","button":1}]},"done":true}`,
		`{"automation":{"actions":[{"kind":"move","x":10001}]},"done":true}`,
		`{"automation":{"actions":[{"kind":"click","button":2}]},"done":true}`,
		`{"automation":{"actions":[{"kind":"delay","milliseconds":5001}]},"done":true}`,
		`{"automation":{"actions":[{"kind":"ocr-scan","modifier":"shift"}]},"done":true}`,
		`{"automation":{"actions":[{"kind":"ocr-scan"}]},"next":"other"}`,
		`{"automation":{"actions":[{"kind":"ocr-scan"}]},"done":true,"source":"focus","next":"other"}`,
	} {
		if _, err := DecodeInteraction([]byte(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestAutomationNegotiatesSeparatePermission(t *testing.T) {
	base := []string{"commands", "session-events", "presentation", "interaction", "application-bindings"}
	grants := []string{"presentation", "interaction"}
	if !ValidNegotiation(1, base, grants) {
		t.Fatal("application bindings should not imply automation permission")
	}
	apis := append(append([]string{}, base...), "automation")
	if ValidNegotiation(1, apis, grants) {
		t.Fatal("automation API accepted without automation grant")
	}
	if !ValidNegotiation(1, apis, append(grants, "automation")) {
		t.Fatal("explicit automation permission rejected")
	}
	if ValidNegotiation(0, apis, append(grants, "automation")) {
		t.Fatal("legacy protocol accepted extensions")
	}
	if ValidNegotiation(1, []string{"commands", "session-events", "automation"}, []string{"automation"}) {
		t.Fatal("automation accepted without scope and interaction")
	}
}

func TestAutomationTimingsAreExplicitAndBounded(t *testing.T) {
	for _, a := range []AutomationAction{{Kind: "click", Button: 1, Milliseconds: 20}, {Kind: "drag", X: 5000, Y: 5000, Milliseconds: 150}} {
		if !ValidAutomation(Automation{Actions: []AutomationAction{a}}) {
			t.Fatalf("explicit timing rejected: %+v", a)
		}
	}
	if ValidAutomation(Automation{Actions: []AutomationAction{{Kind: "drag", Milliseconds: 1001}}}) {
		t.Fatal("unbounded drag timing")
	}
}
