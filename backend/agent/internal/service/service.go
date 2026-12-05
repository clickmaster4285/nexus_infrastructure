// Package service installs the agent as a systemd service.
package service

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"

	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/config"
)

const (
	installedBinary = "/usr/local/bin/nexus-agent"
	unitPath        = "/etc/systemd/system/nexus-agent.service"
)

func unitFile() string {
	return `[Unit]
Description=Nexus monitoring agent
After=network-online.target
Wants=network-online.target

[Service]
User=` + config.ServiceUser + `
ExecStart=` + installedBinary + ` run
Restart=always
RestartSec=5
NoNewPrivileges=true
ProtectSystem=strict
ReadWritePaths=` + config.StateDir + `

[Install]
WantedBy=multi-user.target
`
}

func sh(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %v: %w: %s", name, args, err, out)
	}
	return nil
}

// Install creates the service user, copies the binary and enables the unit.
// Must run as root.
func Install(binaryPath string) error {
	if os.Geteuid() != 0 {
		return fmt.Errorf("install-service must run as root")
	}
	// Check before changing anything, so a wrong order leaves the host untouched.
	for _, p := range []string{config.ConfigPath, config.KeyFile} {
		if _, err := os.Stat(p); err != nil {
			return fmt.Errorf("%s not found: run 'sudo nexus-agent enroll --url … --token …' first, then install-service", p)
		}
	}
	if _, err := user.Lookup(config.ServiceUser); err != nil {
		if err := sh("useradd", "--system", "--no-create-home", "--shell", "/usr/sbin/nologin", config.ServiceUser); err != nil {
			return err
		}
	}
	if err := copyBinary(binaryPath, installedBinary); err != nil {
		return err
	}
	if err := os.MkdirAll(config.StateDir, 0o750); err != nil {
		return err
	}
	if err := sh("chown", "-R", config.ServiceUser+":", config.StateDir); err != nil {
		return err
	}
	if err := sh("chgrp", config.ServiceUser, config.ConfigPath); err != nil {
		return err
	}
	if err := os.Chmod(config.ConfigPath, 0o640); err != nil {
		return err
	}
	if err := os.WriteFile(unitPath, []byte(unitFile()), 0o644); err != nil {
		return err
	}
	if err := sh("systemctl", "daemon-reload"); err != nil {
		return err
	}
	return sh("systemctl", "enable", "--now", "nexus-agent")
}

func copyBinary(src, dst string) error {
	if a, _ := filepath.Abs(src); a == dst {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}
