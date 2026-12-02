// Package config reads and writes the agent's config, key and state files.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	ConfigPath  = "/etc/nexus-agent/config.yaml"
	StateDir    = "/var/lib/nexus-agent"
	KeyFile     = StateDir + "/agent.key"
	StateFile   = StateDir + "/state.json"
	ServiceUser = "nexus-agent"
)

type Config struct {
	URL             string `yaml:"url"`
	IntervalSeconds int    `yaml:"intervalSeconds"`
	InsecureHTTP    bool   `yaml:"insecureHttp"`
}

// Path prefixes p with NEXUS_AGENT_ROOT when set (dev runs without root).
func Path(p string) string {
	if root := os.Getenv("NEXUS_AGENT_ROOT"); root != "" {
		return filepath.Join(root, p)
	}
	return p
}

func Load() (Config, error) {
	var c Config
	b, err := os.ReadFile(Path(ConfigPath))
	if err != nil {
		return c, err
	}
	err = yaml.Unmarshal(b, &c)
	return c, err
}

func Save(c Config) error {
	b, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	p := Path(ConfigPath)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}

func ReadKey() (string, error) {
	b, err := os.ReadFile(Path(KeyFile))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

func WriteKey(key string) error {
	p := Path(KeyFile)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	if err := os.WriteFile(p, []byte(key+"\n"), 0o600); err != nil {
		return err
	}
	return os.Chmod(p, 0o600)
}

func WriteState(agentID, resourceID string) error {
	b, err := json.MarshalIndent(map[string]string{"agentId": agentID, "resourceId": resourceID}, "", "  ")
	if err != nil {
		return err
	}
	p := Path(StateFile)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o640)
}
