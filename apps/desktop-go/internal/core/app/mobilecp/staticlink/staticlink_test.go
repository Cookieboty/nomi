package staticlink

import (
	"strings"
	"testing"
)

func TestGenerateParseAndDeterministicDerive(t *testing.T) {
	uri, p, d1, err := Generate("wss://relay.example.com/", "sec_123", "gpu-server", []string{"control", "terminal"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if !strings.HasPrefix(uri, SchemePrefix) {
		t.Fatalf("unexpected scheme: %s", uri)
	}
	if p.R != "wss://relay.example.com" {
		t.Fatalf("expected trimmed relay url, got %q", p.R)
	}
	parsed, d2, err := Parse(uri)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if parsed.N != "gpu-server" || parsed.A != "sec_123" || len(parsed.S) != 2 {
		t.Fatalf("unexpected payload: %+v", parsed)
	}
	if d1.DeviceID != d2.DeviceID || d1.DeviceToken != d2.DeviceToken || d1.MailboxID != d2.MailboxID || d1.RelayAuth != d2.RelayAuth {
		t.Fatalf("derived credentials must be deterministic across parse")
	}
	if !strings.HasPrefix(d1.DeviceToken, "nomi-dev-") || len(d1.DeviceToken) != 9+64 {
		t.Fatalf("unexpected device token format: %q", d1.DeviceToken)
	}
}

func TestParseRejectsInsecureOrMalformed(t *testing.T) {
	cases := []string{
		"",
		"nomi-phone://pair#abc",
		SchemePrefix + "not-base64!!!",
	}
	for _, c := range cases {
		if _, _, err := Parse(c); err == nil {
			t.Errorf("expected error for %q", c)
		}
	}
	if _, _, _, err := Generate("ws://public.example.com", "", "x", nil); err == nil {
		t.Errorf("expected error for non-loopback ws:// relay")
	}
	if _, _, _, err := Generate("ws://127.0.0.1:47910", "", "local", nil); err != nil {
		t.Errorf("expected loopback ws:// allowed, got %v", err)
	}
}
