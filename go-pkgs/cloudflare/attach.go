package cloudflare

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// AttachOptions configures Attach for a hostname on a managed named tunnel.
type AttachOptions struct {
	Domain     string // required public hostname
	LocalURL   string // e.g. http://127.0.0.1:6321; default http://127.0.0.1:6321
	TunnelName string // empty → DefaultTunnelName
	ConfigDir  string // empty → DefaultConfigDir(); tests use t.TempDir()
	Log        io.Writer
	Runner     CommandRunner // nil = real cloudflared; non-nil = fake (tests)
	DNSDeleter DNSDeleter    // optional; carried on Session for best-effort Stop DNS cleanup
	OwnerPID   int           // optional; default os.Getpid()
	// Teardown: carried on Session; Stop → Detach with full last-host cleanup.
	Teardown bool
	// SkipDNS lets a caller use separately verified, non-overwriting DNS
	// management (for example a wildcard ingress with individual DNS records).
	SkipDNS bool
	// ForceRestart is reserved for an externally verified connector failure.
	ForceRestart bool
	// Protocol selects the cloudflared edge transport ("http2" or "quic").
	// Empty keeps whatever the tunnel already recorded, falling back to
	// DefaultTunnelProtocol (quic). Use QUIC for unix socket origins that must
	// carry WebSocket traffic: cloudflared's HTTP/2 WebSocket path fails with
	// "no Host in request URL" for a unix origin.
	Protocol string
}

// Attach merges hostname into the managed tunnel registry and ensures a connector.
// Under exclusive flock on the managed dir lock file it ensures the tunnel,
// routes DNS, updates state.json Hosts, writes config.yml, and starts/restarts
// the connector when this is the first attach or ingress changed.
func Attach(opts AttachOptions) (*Session, error) {
	if strings.TrimSpace(opts.Domain) == "" {
		return nil, fmt.Errorf("domain is required")
	}

	localURL := opts.LocalURL
	if localURL == "" {
		localURL = "http://127.0.0.1:6321"
	}
	name := opts.TunnelName
	if name == "" {
		name = DefaultTunnelName
	}
	configDir := opts.ConfigDir
	if configDir == "" {
		dir, err := DefaultConfigDir()
		if err != nil {
			return nil, err
		}
		configDir = dir
	}
	logw := opts.Log
	if logw == nil {
		logw = io.Discard
	}
	ownerPID := opts.OwnerPID
	if ownerPID == 0 {
		ownerPID = os.Getpid()
	}
	runner := opts.Runner

	managedDir, err := ManagedTunnelDir(configDir, name)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(managedDir, 0o755); err != nil {
		return nil, fmt.Errorf("create managed tunnel dir: %w", err)
	}

	unlock, err := flockManagedDir(managedDir)
	if err != nil {
		return nil, err
	}
	defer unlock()

	resolvedName, tunnelID, credFile, err := ensureTunnelForSession(runner, name)
	if err != nil {
		return nil, err
	}
	name = resolvedName

	if !opts.SkipDNS {
		if err := RouteDNS(runner, name, opts.Domain); err != nil {
			return nil, err
		}
	}

	st, err := LoadTunnelState(managedDir)
	if err != nil {
		return nil, err
	}
	if st.Hosts == nil {
		st.Hosts = map[string]*HostEntry{}
	}

	prev, hadHost := st.Hosts[opts.Domain]
	ingressChanged := !hadHost || prev == nil || prev.Service != localURL

	// A protocol change is a restart reason just like an ingress change: the
	// connector must be relaunched for the new --protocol flag to take effect.
	protocolChanged := false
	previousProtocol := strings.TrimSpace(st.Protocol)
	if strings.TrimSpace(opts.Protocol) != "" {
		normalized, perr := NormalizeProtocol(opts.Protocol)
		if perr != nil {
			return nil, perr
		}
		if previousProtocol == "" {
			// Legacy state had no recorded protocol and its connector may be
			// running under the old http2 default. Only restart when the caller
			// asks for a non-legacy protocol.
			if normalized != ProtocolHTTP2 && st.ConnectorPID > 0 {
				protocolChanged = true
			}
		} else if effectiveProtocol(previousProtocol) != normalized {
			protocolChanged = true
		}
		st.Protocol = normalized
	} else if previousProtocol == "" {
		// No caller choice: adopt the new default. A live connector from a
		// pre-quic state was started with http2, so restart it once.
		st.Protocol = DefaultTunnelProtocol
		if st.ConnectorPID > 0 {
			protocolChanged = true
		}
	} else if normalized, perr := NormalizeProtocol(previousProtocol); perr != nil {
		// A corrupted/unknown recorded value falls back to the default and
		// restarts once rather than starting a connector with invalid state.
		st.Protocol = DefaultTunnelProtocol
		if st.ConnectorPID > 0 {
			protocolChanged = true
		}
	} else {
		st.Protocol = normalized
	}

	st.TunnelName = name
	st.TunnelID = tunnelID
	st.CredentialsFile = credFile
	st.Hosts[opts.Domain] = &HostEntry{
		Service:    localURL,
		OwnerPID:   ownerPID,
		AttachedAt: time.Now().UTC().Format(time.RFC3339),
	}

	cfg, err := BuildConfigFromState(st)
	if err != nil {
		return nil, err
	}
	configPath := filepath.Join(managedDir, "config.yml")
	// The saved registry can remain correct while the actual ingress file is
	// replaced. A running connector must reload if the file drifted.
	expectedConfig, err := yaml.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	existingConfig, readErr := os.ReadFile(configPath)
	if readErr != nil && !os.IsNotExist(readErr) {
		return nil, readErr
	}
	if !bytes.Equal(existingConfig, expectedConfig) {
		ingressChanged = true
	}
	if err := WriteConfig(configPath, cfg); err != nil {
		return nil, err
	}

	sess := &Session{
		TunnelName: name,
		Domain:     opts.Domain,
		ConfigPath: configPath,
		TunnelID:   tunnelID,
		CredFile:   credFile,
		runner:     runner,
		dnsDeleter: opts.DNSDeleter,
		log:        logw,
		publicURL:  "https://" + opts.Domain,
		managed:    true,
		configDir:  configDir,
		teardown:   opts.Teardown,
	}

	needStart := false
	if runner != nil {
		// Fake mode: PID>0 means a prior successful run for this registry.
		// Start on first attach (no prior run) or when ingress changed.
		if st.ConnectorPID <= 0 || ingressChanged || protocolChanged {
			needStart = true
		}
	} else {
		alive := processAlive(st.ConnectorPID)
		if alive && !ingressChanged && !protocolChanged {
			sweepConfigConnectors(configPath, st.ConnectorPID)
		} else {
			needStart = true
		}
	}

	if opts.ForceRestart {
		needStart = true
	}
	if needStart {
		if runner != nil {
			if _, err := runner.Exec("cloudflared", tunnelRunArgs(configPath, name, st.Protocol)...); err != nil {
				if _, err2 := runner.Exec("cloudflared", tunnelRunArgsAlt(configPath, name, st.Protocol)...); err2 != nil {
					return nil, fmt.Errorf("start cloudflared via runner: %v / %v", err, err2)
				}
			}
			sess.runnerMode = true
			// Sentinel PID so subsequent same-host same-URL attaches skip re-run.
			if st.ConnectorPID <= 0 {
				st.ConnectorPID = 1
			}
		} else {
			proc, perr := startRegisteredConnector(st, configPath, name, managedDir)
			if perr != nil {
				return nil, perr
			}
			sess.proc = proc
		}
	} else if runner != nil {
		sess.runnerMode = true
	}

	if err := SaveTunnelState(managedDir, st); err != nil {
		return nil, err
	}

	fmt.Fprintf(logw, "cloudflare attach: tunnel=%s domain=%s url=%s\n", name, opts.Domain, sess.publicURL)
	return sess, nil
}

// flockManagedDir takes an exclusive flock on {dir}/lock. The returned function
// unlocks and closes the lock file.
func flockManagedDir(dir string) (unlock func(), err error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create managed dir for lock: %w", err)
	}
	lockPath := filepath.Join(dir, "lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open managed lock: %w", err)
	}
	if err := lockFile(f); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("flock managed lock: %w", err)
	}
	return func() {
		unlockFile(f)
		_ = f.Close()
	}, nil
}

// waitConnectorAlive fails if cloudflared exits immediately (missing creds, bad config).
func waitConnectorAlive(pid int, logPath string) error {
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if processAlive(pid) {
			time.Sleep(150 * time.Millisecond)
			if processAlive(pid) {
				return nil
			}
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if processAlive(pid) {
		return nil
	}
	tail := ""
	if b, err := os.ReadFile(logPath); err == nil {
		s := string(b)
		if len(s) > 2048 {
			s = s[len(s)-2048:]
		}
		tail = strings.TrimSpace(s)
	}
	if tail != "" {
		return fmt.Errorf("cloudflared exited: %s", tail)
	}
	return fmt.Errorf("cloudflared exited immediately after start")
}
