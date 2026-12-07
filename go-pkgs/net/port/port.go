// Package port finds a free local TCP port for short-lived servers.
package port

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync"
	"time"
)

// dialTimeout bounds one probe. A local address either accepts immediately or
// refuses outright, so this only bounds the pathological case (a socket whose
// backlog is full, or a firewall that drops instead of refusing).
const dialTimeout = 150 * time.Millisecond

// FindAvailablePort finds an available TCP port on 127.0.0.1 starting from
// startPort. It tries startPort, startPort+1, … up to maxAttempts candidates.
// Returns the port, or an error if none are free in that range.
//
// Every local address is checked before a candidate is accepted: a bind alone
// can succeed alongside an existing listener on another address (on macOS an
// IPv4-specific bind sits next to a wildcard listener that already accepts
// IPv4). This does not reserve the selected port; callers must still handle a
// later bind failure.
func FindAvailablePort(startPort int, maxAttempts int) (int, error) {
	if startPort < 1 || startPort > 65535 {
		return -1, fmt.Errorf("startPort must be between 1 and 65535")
	}
	if maxAttempts <= 0 {
		return -1, fmt.Errorf("maxAttempts must be positive")
	}
	for i := 0; i < maxAttempts; i++ {
		currentPort := startPort + i
		if currentPort > 65535 {
			break
		}
		if Listening(currentPort) {
			continue
		}
		listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", currentPort))
		if err == nil {
			listener.Close()
			return currentPort, nil
		}
	}
	return -1, fmt.Errorf("could not find available port after %d attempts starting from %d", maxAttempts, startPort)
}

// Listening reports whether any local address already accepts TCP connections on
// port. See ListeningAddress for what "in use" means here.
func Listening(port int) bool {
	_, inUse := ListeningAddress(port)
	return inUse
}

// ListeningAddress reports whether any local address accepts a TCP connection on
// port, and names the first address that does.
//
// A successful bind is not evidence that the port is free: on macOS a specific
// address (127.0.0.1:8422) can bind while a wildcard listener ([::]:8422) already
// accepts connections there, and the specific socket then takes the IPv4
// traffic. A caller that reads "my bind succeeded" as "the port is mine" starts
// a second server that silently owns one half of the address space. Dialling
// every local address answers the question the bind cannot.
//
// A refused connection means that address is free. A timeout on loopback counts
// as occupied — a loopback port that answers nothing is either a full backlog or
// a broken socket, and starting a second server there is the one outcome worth
// refusing. A timeout on any other local address is not evidence of a listener:
// tunnel and virtual interfaces routinely accept a dial into silence, and
// treating that as "in use" would make every port look busy on this machine.
func ListeningAddress(port int) (string, bool) {
	if port < 1 || port > 65535 {
		return "", false
	}
	hosts := localHosts()
	if len(hosts) == 0 {
		return "", false
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	type result struct {
		addr  string
		inUse bool
	}
	// Buffered for every probe, so a probe that finishes after the first hit
	// never blocks: the answer is already known, and the rest are cancelled.
	results := make(chan result, len(hosts))
	var wg sync.WaitGroup
	for _, host := range hosts {
		wg.Add(1)
		go func(host string) {
			defer wg.Done()
			addr := net.JoinHostPort(host, strconv.Itoa(port))
			dialer := &net.Dialer{Timeout: dialTimeout}
			conn, err := dialer.DialContext(ctx, "tcp", addr)
			if err == nil {
				_ = conn.Close()
			}
			results <- result{addr: addr, inUse: addressInUse(err, isLoopback(host))}
		}(host)
	}
	go func() {
		wg.Wait()
		close(results)
	}()

	for r := range results {
		if r.inUse {
			cancel()
			return r.addr, true
		}
	}
	return "", false
}

// addressInUse classifies one probe's outcome. A completed connection is in
// use. A loopback timeout is in use too (fail closed, see ListeningAddress);
// everything else — refused, unreachable, unsupported family, cancelled by
// another probe's hit, silence on an interface that may have no peer — means
// this address is not holding the port.
func addressInUse(err error, loopback bool) bool {
	if err == nil {
		return true
	}
	if !loopback {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	return false
}

// isLoopback reports whether host is one of the two loopback literals this
// package probes. The enumeration only ever produces literals, never names.
func isLoopback(host string) bool {
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// localHosts lists the addresses this machine can be reached at: both loopbacks
// first, then every unicast address of an up interface. A wildcard listener
// answers on all of them, which is why the enumeration is the check.
func localHosts() []string {
	hosts := []string{"127.0.0.1", "::1"}
	seen := map[string]bool{"127.0.0.1": true, "::1": true}
	ifaces, err := net.Interfaces()
	if err != nil {
		return hosts
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipnet, ok := addr.(*net.IPNet)
			if !ok || ipnet.IP == nil {
				continue
			}
			// Link-local addresses answer only through a peer that may not
			// exist (utun, awdl), and no server here binds one: probing them
			// costs a timeout on every call and can only produce noise.
			if ipnet.IP.IsLinkLocalUnicast() {
				continue
			}
			host := ipnet.IP.String()
			if seen[host] {
				continue
			}
			seen[host] = true
			hosts = append(hosts, host)
		}
	}
	return hosts
}
