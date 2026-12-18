package main

import "testing"

func TestCheckTargetRefusesAnythingThatIsNotLocal(t *testing.T) {
	for _, base := range []string{"http://127.0.0.1:8097", "http://localhost:8080", "https://localhost", "http://[::1]:8080", "http://hearth.localhost"} {
		if err := checkTarget(base, ""); err != nil {
			t.Errorf("%s should be allowed: %v", base, err)
		}
	}
	for _, base := range []string{"https://hearth.fireballz.ai", "http://10.0.0.5:8080", "https://hearth.example.com/", "not a url", "http://127.0.0.1.evil.com"} {
		if err := checkTarget(base, ""); err == nil {
			t.Errorf("%s should be refused", base)
		}
	}
	if err := checkTarget("http://lab-vm.internal:8080", "lab-vm.internal"); err != nil {
		t.Errorf("a named scratch rig should be allowed: %v", err)
	}
	if err := checkTarget("https://hearth.fireballz.ai", "lab-vm.internal"); err == nil {
		t.Error("a live host must stay refused when another host is allowed")
	}
}
