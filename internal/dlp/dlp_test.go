package dlp

import "testing"

func TestDetectors(t *testing.T) {
	yes := map[string]string{
		"card":        "pay with 4242 4242 4242 4242 today",
		"ssn":         "ssn 123-45-6789 on file",
		"aws_key":     "key AKIAIOSFODNN7EXAMPLE here",
		"private_key": "-----BEGIN RSA PRIV" + "ATE KEY-----\nabc",
	}
	for d, text := range yes {
		if ok, err := Test(Params{Detector: d}, text); err != nil || !ok {
			t.Errorf("%s did not match %q: %v", d, text, err)
		}
	}
	no := map[string]string{
		"card":        "order number 1234 5678 9012 3456 shipped",
		"ssn":         "phone 555-1234 and 12-345-6789",
		"aws_key":     "AKIA is a prefix only",
		"private_key": "-----BEGIN PUB" + "LIC KEY-----",
	}
	for d, text := range no {
		if ok, err := Test(Params{Detector: d}, text); err != nil || ok {
			t.Errorf("%s matched %q: %v", d, text, err)
		}
	}
	if ok, err := Test(Params{Detector: "custom", Pattern: `(?i)project\s+falcon`}, "about Project   Falcon"); err != nil || !ok {
		t.Errorf("custom: %v %v", ok, err)
	}
	if _, err := Test(Params{Detector: "custom", Pattern: `(`}, "x"); err == nil {
		t.Error("a pattern that does not compile was accepted")
	}
	if _, err := Test(Params{Detector: "custom"}, "x"); err == nil {
		t.Error("a custom rule with no pattern was accepted")
	}
	if !Blocks([]Hit{{Action: "warn"}, {Action: "block"}}) || Blocks([]Hit{{Action: "warn"}}) || Blocks(nil) {
		t.Error("Blocks")
	}
}
