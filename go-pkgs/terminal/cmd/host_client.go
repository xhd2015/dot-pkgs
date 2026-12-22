package cmd

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"time"

	cmdtypes "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/types"
)

// hostClient talks to one run's host over its unix socket. Every operation is
// its own connection: the protocol has no session state to keep in order.
type hostClient struct {
	addr string
}

func dialHostAddr(addr string) (*hostClient, error) {
	if addr == "" {
		return nil, fmt.Errorf("host has no address")
	}
	return &hostClient{addr: addr}, nil
}

// hostNetwork splits the "scheme:address" form host.json carries.
func hostNetwork(addr string) (string, string, error) {
	for _, prefix := range []string{"unix:", "tcp:"} {
		if strings.HasPrefix(addr, prefix) {
			return prefix[:len(prefix)-1], addr[len(prefix):], nil
		}
	}
	return "", "", fmt.Errorf("unknown host address %q", addr)
}

func dialHostConn(addr string) (net.Conn, error) {
	network, address, err := hostNetwork(addr)
	if err != nil {
		return nil, err
	}
	return net.DialTimeout(network, address, 2*time.Second)
}

// dialHost answers a client for the host that announced itself in this run
// directory. It does not connect: a dead host is discovered when an operation
// asks for one.
func dialHost(dir string) (*hostClient, error) {
	info, err := readHostInfo(dir)
	if err != nil {
		return nil, err
	}
	return dialHostAddr(info.Addr)
}

func (c *hostClient) roundTrip(req hostRequest) (hostFrame, error) {
	conn, err := dialHostConn(c.addr)
	if err != nil {
		return hostFrame{}, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	line, err := json.Marshal(req)
	if err != nil {
		return hostFrame{}, err
	}
	if _, err := conn.Write(append(line, '\n')); err != nil {
		return hostFrame{}, err
	}
	data, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return hostFrame{}, err
	}
	var frame hostFrame
	if err := json.Unmarshal(data, &frame); err != nil {
		return hostFrame{}, err
	}
	if frame.Op == hostOpFailure {
		return frame, errors.New(frame.Error)
	}
	return frame, nil
}

// HostStatus is what a host answers about itself and its child.
type HostStatus struct {
	Info HostInfo
	Exit *HostExit
}

func (c *hostClient) Status() (HostStatus, error) {
	frame, err := c.roundTrip(hostRequest{Op: hostOpStatus})
	if err != nil {
		return HostStatus{}, err
	}
	status := HostStatus{Exit: frame.Exit}
	if frame.Info != nil {
		status.Info = *frame.Info
	}
	return status, nil
}

func (c *hostClient) Stop() error {
	_, err := c.roundTrip(hostRequest{Op: hostOpStop})
	return err
}

func (c *hostClient) Input(data []byte) error {
	_, err := c.roundTrip(hostRequest{Op: hostOpInput, Data: base64.StdEncoding.EncodeToString(data)})
	return err
}

func (c *hostClient) Resize(cols, rows int) error {
	_, err := c.roundTrip(hostRequest{Op: hostOpResize, Cols: cols, Rows: rows})
	return err
}

// watch streams one run's raw pty output and its final exit record. The two
// channels are closed together when the host is gone.
func (c *hostClient) watch(ctx context.Context) (<-chan []byte, <-chan HostExit, error) {
	conn, err := dialHostConn(c.addr)
	if err != nil {
		return nil, nil, err
	}
	line, err := json.Marshal(hostRequest{Op: hostOpWatch})
	if err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	if _, err := conn.Write(append(line, '\n')); err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	chunks := make(chan []byte, cmdtypes.TerminalQueue)
	exits := make(chan HostExit, 1)
	go func() {
		defer close(chunks)
		defer close(exits)
		defer conn.Close()
		go func() {
			<-ctx.Done()
			_ = conn.Close()
		}()
		reader := bufio.NewReader(conn)
		for {
			data, err := reader.ReadBytes('\n')
			if err != nil {
				return
			}
			var frame hostFrame
			if err := json.Unmarshal(data, &frame); err != nil {
				return
			}
			switch frame.Op {
			case hostOpOut:
				chunk, err := base64.StdEncoding.DecodeString(frame.Data)
				if err != nil {
					continue
				}
				select {
				case chunks <- chunk:
				case <-ctx.Done():
					return
				}
			case hostOpExit:
				if frame.Exit != nil {
					exits <- *frame.Exit
				}
				return
			case hostOpFailure:
				return
			}
		}
	}()
	return chunks, exits, nil
}

func readHostInfo(dir string) (HostInfo, error) {
	var info HostInfo
	if err := readJSONFile(filepath.Join(dir, hostInfoFile), &info); err != nil {
		return HostInfo{}, err
	}
	if info.HostPID <= 0 {
		return HostInfo{}, fmt.Errorf("host.json has no host pid")
	}
	return info, nil
}

// readHostExit reads the host's record of how the run ended. A missing file is
// not an error: it means the host vanished before it could write one.
func readHostExit(dir string) (HostExit, error) {
	var exit HostExit
	if err := readJSONFile(filepath.Join(dir, hostExitFile), &exit); err != nil {
		return HostExit{}, err
	}
	if exit.Status == "" {
		return HostExit{}, fmt.Errorf("exit.json has no status")
	}
	return exit, nil
}

// hostSeed is the outcome of adopting a run: the host still holding it, or its
// recorded ending when the host is gone.
type hostSeed struct {
	client *hostClient
	info   HostInfo
	exit   *HostExit
}
