package qemu

import (
	"bytes"
	"strings"
	"testing"
)

func TestDefaultCloudflaredProtocolIsQUIC(t *testing.T) {
	cfg := WorkDevConfig()
	if cfg.CFProtocol != "quic" {
		t.Fatalf("WorkDevConfig CFProtocol = %q, want quic", cfg.CFProtocol)
	}
	flags := HelperFlags(Config{})
	if got := flagValue(flags, "--cf-protocol"); got != "quic" {
		t.Fatalf("HelperFlags --cf-protocol = %q, want quic (%v)", got, flags)
	}
}

func TestGuestCloudflaredScriptCarriesProtocol(t *testing.T) {
	script := Config{CFProtocol: "http2"}.GuestCloudflaredScript()
	if !strings.Contains(script, "CF_PROTOCOL=http2") {
		t.Fatalf("script did not inject CF_PROTOCOL:\n%s", script)
	}
	if strings.Contains(script, "protocol: http2") {
		t.Fatalf("script still hardcodes protocol: http2:\n%s", script)
	}
}

func TestCFNamedApplyDryRunCarriesProtocol(t *testing.T) {
	var out bytes.Buffer
	m := &Manager{
		Cfg:    WorkDevConfig(),
		Host:   fatalHost{t: t},
		DryRun: true,
		Stdout: &out,
	}
	err := m.CFNamedApply("proto-test", []string{"a.example.com"},
		map[string]string{"a.example.com": "http://127.0.0.1:1"}, "http2")
	if err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if !strings.Contains(s, "named-apply") || !strings.Contains(s, "protocol=http2") {
		t.Fatalf("dry-run did not carry protocol=http2:\n%s", s)
	}
}

func flagValue(args []string, flag string) string {
	for i := 0; i < len(args)-1; i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}
