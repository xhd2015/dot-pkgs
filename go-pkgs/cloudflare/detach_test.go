package cloudflare

import (
	"context"
	"io"
	"os"
	"sync/atomic"
	"testing"
)

// An address can be re-pointed at another install's tunnel while this process is
// still running. Deleting DNS on shutdown would then take down a route this
// process no longer owns, so the delete is skipped when the record moved.
func TestDetachLeavesDNSRepointedElsewhere(t *testing.T) {
	for _, tc := range []struct {
		name      string
		content   string
		wantDelet int
	}{
		{"still this tunnel", "tun-1.cfargotunnel.com", 1},
		{"taken over by another", "tun-2.cfargotunnel.com", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			configDir := t.TempDir()
			managed, err := ManagedTunnelDir(configDir, "tun")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(managed, 0o755); err != nil {
				t.Fatal(err)
			}
			state := &TunnelState{TunnelName: "tun", TunnelID: "tun-1", Hosts: map[string]*HostEntry{"p.example.com": {}}}
			if err := SaveTunnelState(managed, state); err != nil {
				t.Fatal(err)
			}
			var deletes atomic.Int32
			lister := fakeLister{records: []DNSRecord{{Type: "CNAME", Name: "p.example.com", Content: tc.content}}}
			err = Detach(DetachOptions{
				Domain:     "p.example.com",
				TunnelName: "tun",
				ConfigDir:  configDir,
				Log:        io.Discard,
				DNS:        lister,
				DNSDeleter: fakeDeleter{count: &deletes},
			})
			if err != nil {
				t.Fatalf("detach: %v", err)
			}
			if int(deletes.Load()) != tc.wantDelet {
				t.Fatalf("deletes = %d, want %d", deletes.Load(), tc.wantDelet)
			}
		})
	}
}

type fakeLister struct{ records []DNSRecord }

func (f fakeLister) Records(context.Context, string) ([]DNSRecord, error) { return f.records, nil }

type fakeDeleter struct{ count *atomic.Int32 }

func (d fakeDeleter) DeleteHostname(string) error {
	d.count.Add(1)
	return nil
}
