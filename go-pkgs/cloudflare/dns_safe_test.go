package cloudflare

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func safeDNSClient(t *testing.T, h http.HandlerFunc) *OriginCertDNSClient {
	t.Helper()
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	cert := filepath.Join(t.TempDir(), "cert.pem")
	data := base64.StdEncoding.EncodeToString([]byte(`{"zoneID":"zone-1","apiToken":"fake-secret","accountID":"account-1"}`))
	if err := os.WriteFile(cert, []byte("-----BEGIN ARGO TUNNEL TOKEN-----\n"+data+"\n-----END ARGO TUNNEL TOKEN-----"), 0600); err != nil {
		t.Fatal(err)
	}
	return &OriginCertDNSClient{CertPath: cert, APIBase: server.URL, HTTPClient: server.Client()}
}
func TestSafeDNSNeverOverwritesExisting(t *testing.T) {
	var writes atomic.Int32
	client := safeDNSClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fake-secret" {
			t.Error("missing credentials")
		}
		if r.Method != "GET" {
			writes.Add(1)
		}
		fmt.Fprint(w, `{"success":true,"result":[{"id":"owned-by-other","type":"A","name":"p.example.com","content":"192.0.2.2"}]}`)
	})
	if err := client.EnsureTunnelCNAME(context.Background(), "p.example.com", "tunnel-1"); err == nil {
		t.Fatal("expected hostname conflict")
	}
	if writes.Load() != 0 {
		t.Fatal("overwrote another service")
	}
}
func TestSafeDNSCreatesAndReusesOnlyOwnedTunnel(t *testing.T) {
	var creates atomic.Int32
	var exists atomic.Bool
	client := safeDNSClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			creates.Add(1)
			exists.Store(true)
			fmt.Fprint(w, `{"success":true,"result":{}}`)
			return
		}
		if exists.Load() {
			fmt.Fprint(w, `{"success":true,"result":[{"type":"CNAME","name":"p.example.com","content":"tunnel-1.cfargotunnel.com","proxied":true}]}`)
		} else {
			fmt.Fprint(w, `{"success":true,"result":[]}`)
		}
	})
	for i := 0; i < 2; i++ {
		if err := client.EnsureTunnelCNAME(context.Background(), "p.example.com", "tunnel-1"); err != nil {
			t.Fatal(err)
		}
	}
	if creates.Load() != 1 {
		t.Fatal(creates.Load())
	}
	if err := client.EnsureTunnelCNAME(context.Background(), "p.example.com", "different-tunnel"); err == nil {
		t.Fatal("accepted wrong tunnel")
	}
}
func TestSafeDNSVerifiesZoneAccess(t *testing.T) {
	client := safeDNSClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"success":true,"result":{"name":"example.com"}}`)
	})
	if err := client.VerifyDomain(context.Background(), "example.com"); err != nil {
		t.Fatal(err)
	}
	if err := client.VerifyDomain(context.Background(), "unowned.example.org"); err == nil {
		t.Fatal("accepted unowned domain")
	}
}

// A record another install wrote is re-pointed only when the caller says it owns
// the hostname; the decision is the caller's, and a refusal still writes nothing.
func TestSafeDNSTakesOverOnlyWhatTheCallerClaims(t *testing.T) {
	var puts atomic.Int32
	client := safeDNSClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "GET":
			fmt.Fprint(w, `{"success":true,"result":[{"id":"rec-1","type":"CNAME","name":"p.example.com","content":"eluc-ports-aaaaaaaaaaaa.cfargotunnel.com","proxied":true}]}`)
		case "PUT":
			puts.Add(1)
			fmt.Fprint(w, `{"success":true,"result":{}}`)
		default:
			t.Errorf("unexpected %s", r.Method)
		}
	})
	if err := client.EnsureTunnelCNAMEOwned(context.Background(), "p.example.com", "mine", func(DNSRecord) bool { return false }); err == nil {
		t.Fatal("a refused takeover must not succeed")
	}
	if puts.Load() != 0 {
		t.Fatal("wrote despite refusing the takeover")
	}
	if err := client.EnsureTunnelCNAMEOwned(context.Background(), "p.example.com", "mine", func(current DNSRecord) bool {
		return current.Content == "eluc-ports-aaaaaaaaaaaa.cfargotunnel.com"
	}); err != nil {
		t.Fatalf("an allowed takeover must re-point the record: %v", err)
	}
	if puts.Load() != 1 {
		t.Fatalf("PUTs = %d, want 1", puts.Load())
	}
}

// EnsureTunnelCNAME keeps the strict rule: it never replaces anything, so a
// caller that did not opt into takeover cannot repoint a record by accident.
func TestSafeDNSStrictWriteNeverRepoints(t *testing.T) {
	var writes atomic.Int32
	client := safeDNSClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			writes.Add(1)
		}
		fmt.Fprint(w, `{"success":true,"result":[{"id":"rec-1","type":"CNAME","name":"p.example.com","content":"eluc-ports-aaaaaaaaaaaa.cfargotunnel.com","proxied":true}]}`)
	})
	if err := client.EnsureTunnelCNAME(context.Background(), "p.example.com", "mine"); err == nil {
		t.Fatal("the strict write must refuse an eluc record too")
	}
	if writes.Load() != 0 {
		t.Fatal("the strict write touched DNS")
	}
}

func TestCNAMEPointsAtComparesTargets(t *testing.T) {
	rec := DNSRecord{Content: "abc123.cfargotunnel.com."}
	if !CNAMEPointsAt(rec, "abc123") {
		t.Fatal("a trailing dot is not a different tunnel")
	}
	if CNAMEPointsAt(rec, "other") {
		t.Fatal("a different tunnel id must not match")
	}
}
