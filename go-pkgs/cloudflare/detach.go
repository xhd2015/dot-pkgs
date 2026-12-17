package cloudflare

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// DetachOptions configures Detach for releasing one hostname from a managed tunnel.
type DetachOptions struct {
	Domain     string
	TunnelName string
	ConfigDir  string
	Log        io.Writer
	Runner     CommandRunner
	DNSDeleter DNSDeleter // optional; best-effort
	// DNS optionally reads records so an address re-pointed at another tunnel is
	// not deleted by the process that used to own it. Nil keeps the old
	// unconditional cleanup.
	DNS DNSLister
	// Teardown, when the detached host was the last one, also deletes the CF
	// tunnel, credential JSON, and managed-tunnels directory. DNS delete still
	// runs whenever DNSDeleter is set (including sibling partial detach).
	Teardown bool
}

// Detach removes one hostname from the managed tunnel registry.
// Missing hosts are a no-op success. DNS delete failures are logged and do not
// fail Detach. When hosts remain, the connector is restarted with the rewritten
// config; when Hosts is empty, the connector is stopped and ConnectorPID is 0.
// With Teardown and an empty host map, Detach also best-effort deletes the
// Cloudflare tunnel, credentials file, and managed directory.
func Detach(opts DetachOptions) error {
	domain := strings.TrimSpace(opts.Domain)
	if domain == "" {
		return fmt.Errorf("domain is required")
	}

	name := opts.TunnelName
	if name == "" {
		name = DefaultTunnelName
	}
	configDir := opts.ConfigDir
	if configDir == "" {
		dir, err := DefaultConfigDir()
		if err != nil {
			return err
		}
		configDir = dir
	}
	logw := opts.Log
	if logw == nil {
		logw = io.Discard
	}
	runner := opts.Runner

	managedDir, err := ManagedTunnelDir(configDir, name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(managedDir, 0o755); err != nil {
		return fmt.Errorf("create managed tunnel dir: %w", err)
	}

	unlock, err := flockManagedDir(managedDir)
	if err != nil {
		return err
	}
	defer unlock()

	st, err := LoadTunnelState(managedDir)
	if err != nil {
		return err
	}
	if st.Hosts == nil {
		st.Hosts = map[string]*HostEntry{}
	}

	if _, hadHost := st.Hosts[domain]; !hadHost {
		// Prefer no-op success when domain is not in the registry.
		return nil
	}

	delete(st.Hosts, domain)

	// Preserve tunnel identity fields for config rewrite.
	if st.TunnelName == "" {
		st.TunnelName = name
	}
	credFile := st.CredentialsFile
	tunnelRef := st.TunnelName
	if tunnelRef == "" {
		tunnelRef = name
	}
	if st.TunnelID != "" {
		tunnelRef = st.TunnelID
	}

	cfg, err := BuildConfigFromState(st)
	if err != nil {
		return err
	}
	configPath := filepath.Join(managedDir, "config.yml")
	if err := WriteConfig(configPath, cfg); err != nil {
		return err
	}

	lastHost := len(st.Hosts) == 0
	if lastHost {
		// Last host: stop connector and clear logical PID.
		if runner == nil {
			stopRegisteredProcess(configPath)
			stopAndWaitPID(st.ConnectorPID)
			sweepConfigConnectors(configPath, 0)
		}
		// runnerMode has no OS process; clearing PID marks connector down.
		st.ConnectorPID = 0
	} else {
		// Siblings remain: restart connector with remaining hosts.
		if err := restartManagedConnector(st, runner, configPath, name, managedDir); err != nil {
			return err
		}
	}

	if err := SaveTunnelState(managedDir, st); err != nil {
		return err
	}

	// Best-effort DNS cleanup; never fail Detach for DNS-only errors.
	//
	// The record is only this tunnel's to delete. An address can be re-pointed at
	// another install's tunnel while this one is still running — that is how a
	// hostname survives the process that first published it — and deleting on
	// shutdown would then take down a route this process no longer owns.
	if opts.DNSDeleter != nil {
		if owned, known := dnsStillOurs(opts.DNS, domain, st.TunnelID); !known || owned {
			if err := DeleteDNS(opts.DNSDeleter, domain); err != nil {
				fmt.Fprintf(logw, "warning: DeleteDNS(%s): %v\n", domain, err)
			}
		} else {
			fmt.Fprintf(logw, "cloudflare detach: %s now points at another tunnel; leaving its DNS record\n", domain)
		}
	}

	hostsLeft := len(st.Hosts)
	fmt.Fprintf(logw, "cloudflare detach: tunnel=%s domain=%s hosts_left=%d\n", name, domain, hostsLeft)

	if !opts.Teardown || !lastHost {
		return nil
	}

	// Full teardown (last host): unlock before deleting the managed dir so the
	// flock file is not held open across RemoveAll.
	unlock()
	unlock = func() {}

	if err := DeleteTunnel(runner, tunnelRef); err != nil {
		fmt.Fprintf(logw, "warning: DeleteTunnel(%s): %v\n", tunnelRef, err)
	}
	if credFile != "" {
		if err := os.Remove(credFile); err != nil && !os.IsNotExist(err) {
			fmt.Fprintf(logw, "warning: remove credentials %s: %v\n", credFile, err)
		}
	}
	if err := os.RemoveAll(managedDir); err != nil {
		fmt.Fprintf(logw, "warning: remove managed dir %s: %v\n", managedDir, err)
	} else {
		fmt.Fprintf(logw, "cloudflare teardown: removed tunnel=%s managed_dir=%s\n", name, managedDir)
	}
	return nil
}

// DeleteTunnel runs `cloudflared tunnel delete -f <tunnelRef>` (best-effort caller).
func DeleteTunnel(runner CommandRunner, tunnelRef string) error {
	ref := strings.TrimSpace(tunnelRef)
	if ref == "" {
		return fmt.Errorf("tunnel ref is required")
	}
	out, err := execCloudflared(runner, "tunnel", "delete", "-f", ref)
	if err != nil {
		return fmtCmdErr("tunnel delete", out, err)
	}
	return nil
}

// restartManagedConnector restarts the cloudflared connector after ingress change.
func restartManagedConnector(st *TunnelState, runner CommandRunner, configPath, name, managedDir string) error {
	if runner != nil {
		if _, err := runner.Exec("cloudflared", tunnelRunArgs(configPath, name, st.Protocol)...); err != nil {
			if _, err2 := runner.Exec("cloudflared", tunnelRunArgsAlt(configPath, name, st.Protocol)...); err2 != nil {
				return fmt.Errorf("restart cloudflared via runner: %v / %v", err, err2)
			}
		}
		if st.ConnectorPID <= 0 {
			st.ConnectorPID = 1
		}
		return nil
	}

	_, err := startRegisteredConnector(st, configPath, name, managedDir)
	return err
}

// dnsStillOurs reports whether the hostname still points at this tunnel, and
// whether that could be determined at all. A reader that cannot answer (no
// lister, an API error, no tunnel id) leaves the decision as it was: detach is a
// best-effort cleanup path and must not start failing on a DNS read.
func dnsStillOurs(lister DNSLister, hostname, tunnelID string) (bool, bool) {
	if lister == nil || tunnelID == "" {
		return false, false
	}
	records, err := lister.Records(context.Background(), hostname)
	if err != nil || len(records) == 0 {
		return false, false
	}
	for _, r := range records {
		if !strings.EqualFold(r.Name, hostname) {
			continue
		}
		return CNAMEPointsAt(r, tunnelID), true
	}
	return false, false
}
