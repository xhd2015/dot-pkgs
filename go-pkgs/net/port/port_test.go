package port

import (
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func TestFindAvailablePort_returnsStartWhenFree(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen 127.0.0.1:0: %v", err)
	}
	start := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	got, err := FindAvailablePort(start, 1)
	if err != nil {
		t.Fatalf("FindAvailablePort: %v", err)
	}
	if got != start {
		t.Fatalf("got port %d, want %d", got, start)
	}
}

func TestFindAvailablePort_skipsBusy(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen 127.0.0.1:0: %v", err)
	}
	defer ln.Close()
	busy := ln.Addr().(*net.TCPAddr).Port

	got, err := FindAvailablePort(busy, 5)
	if err != nil {
		t.Fatalf("FindAvailablePort: %v", err)
	}
	if got == busy {
		t.Fatalf("returned busy port %d", got)
	}
	if got < busy || got >= busy+5 {
		t.Fatalf("got %d, want in (%d, %d]", got, busy, busy+5)
	}
}

func TestFindAvailablePort_exhausted(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen 127.0.0.1:0: %v", err)
	}
	defer ln.Close()
	busy := ln.Addr().(*net.TCPAddr).Port

	_, err = FindAvailablePort(busy, 1)
	if err == nil {
		t.Fatal("expected error when only candidate is busy")
	}
	wantSub := fmt.Sprintf("starting from %d", busy)
	if got := err.Error(); !strings.Contains(got, wantSub) {
		t.Fatalf("error %q should mention %q", got, wantSub)
	}
}

func TestFindAvailablePort_badMaxAttempts(t *testing.T) {
	_, err := FindAvailablePort(8080, 0)
	if err == nil {
		t.Fatal("expected error for maxAttempts <= 0")
	}
}

// ListeningAddress names an address that really accepts a connection, so an
// error message built from it points at something the reader can check.
func TestListeningAddressNamesTheListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen 127.0.0.1:0: %v", err)
	}
	defer ln.Close()
	busy := ln.Addr().(*net.TCPAddr).Port

	addr, inUse := ListeningAddress(busy)
	if !inUse {
		t.Fatalf("missed the listener on port %d", busy)
	}
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatalf("named address %q does not accept a connection: %v", addr, err)
	}
	conn.Close()
}

func TestListeningAddressFreePort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen 127.0.0.1:0: %v", err)
	}
	free := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	if addr, inUse := ListeningAddress(free); inUse {
		t.Fatalf("free port %d reported in use at %s", free, addr)
	}
}

// A listener bound to one interface is still that port being in use, even
// though a bind to 127.0.0.1 would succeed next to it.
func TestListeningSeesANonLoopbackAddress(t *testing.T) {
	ip := firstNonLoopbackIPv4(t)
	ln, err := net.Listen("tcp", net.JoinHostPort(ip, "0"))
	if err != nil {
		t.Skipf("cannot bind %s: %v", ip, err)
	}
	defer ln.Close()
	busy := ln.Addr().(*net.TCPAddr).Port

	if !Listening(busy) {
		t.Fatalf("missed a listener on %s:%d", ip, busy)
	}
}

func TestFindAvailablePortSkipsANonLoopbackHolder(t *testing.T) {
	ip := firstNonLoopbackIPv4(t)
	ln, err := net.Listen("tcp", net.JoinHostPort(ip, "0"))
	if err != nil {
		t.Skipf("cannot bind %s: %v", ip, err)
	}
	defer ln.Close()
	busy := ln.Addr().(*net.TCPAddr).Port

	if got, err := FindAvailablePort(busy, 1); err == nil {
		t.Fatalf("returned %d while %s:%d was in use", got, ip, busy)
	}
}

// firstNonLoopbackIPv4 is the address a server reaches this machine on, so a
// listener there is exactly the case loopback-only probing used to miss.
func firstNonLoopbackIPv4(t *testing.T) string {
	t.Helper()
	ifaces, err := net.Interfaces()
	if err != nil {
		t.Skipf("list interfaces: %v", err)
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipnet, ok := addr.(*net.IPNet)
			if !ok || ipnet.IP == nil || ipnet.IP.IsLoopback() {
				continue
			}
			if ip4 := ipnet.IP.To4(); ip4 != nil {
				return ip4.String()
			}
		}
	}
	t.Skip("no non-loopback IPv4 address on this machine")
	return ""
}
