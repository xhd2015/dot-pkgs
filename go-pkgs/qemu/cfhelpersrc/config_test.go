package main

import "testing"

func TestCloudflaredProtocolConfig(t *testing.T) {
	p := loadConfig([]string{"status"})
	if p.err != nil {
		t.Fatal(p.err)
	}
	if p.cfg.CFProtocol != "quic" {
		t.Fatalf("default protocol = %q, want quic", p.cfg.CFProtocol)
	}

	p = loadConfig([]string{"--cf-protocol", "http2", "status"})
	if p.err != nil {
		t.Fatal(p.err)
	}
	if p.cfg.CFProtocol != "http2" {
		t.Fatalf("override protocol = %q, want http2", p.cfg.CFProtocol)
	}

	if p := loadConfig([]string{"--cf-protocol", "tcp", "status"}); p.err == nil {
		t.Fatal("invalid protocol was accepted")
	}
}
