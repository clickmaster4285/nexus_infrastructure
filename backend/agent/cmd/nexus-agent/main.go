// Command nexus-agent is the Nexus host agent.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"strings"
	"syscall"

	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/client"
	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/collect"
	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/config"
	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/runner"
	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/service"
	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/wire"
)

var version = "dev"

func usage() {
	fmt.Fprintln(os.Stderr, "usage: nexus-agent enroll --url URL --token T [--insecure-http] | run | install-service | version")
	os.Exit(2)
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "enroll":
		err = cmdEnroll(os.Args[2:])
	case "run":
		err = cmdRun()
	case "install-service":
		exe, e := os.Executable()
		if e != nil {
			err = e
		} else {
			err = service.Install(exe)
		}
	case "version":
		fmt.Println(version)
	default:
		usage()
	}
	if err != nil {
		log.Fatalf("nexus-agent: %v", err)
	}
}

// checkURL requires https unless the operator opted into plain http.
func checkURL(raw string, insecure bool) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fmt.Errorf("invalid --url %q", raw)
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if insecure {
			return nil
		}
		return errors.New("refusing plain http: the agent key would travel unencrypted; use https or pass --insecure-http")
	}
	return fmt.Errorf("unsupported URL scheme %q", u.Scheme)
}

func cmdEnroll(args []string) error {
	fs := flag.NewFlagSet("enroll", flag.ExitOnError)
	rawURL := fs.String("url", "", "Nexus core base URL")
	token := fs.String("token", "", "enrollment token")
	insecure := fs.Bool("insecure-http", false, "allow plain http")
	_ = fs.Parse(args)
	if *rawURL == "" || *token == "" {
		return errors.New("--url and --token are required")
	}
	if err := checkURL(*rawURL, *insecure); err != nil {
		return err
	}
	b, err := os.ReadFile("/etc/machine-id")
	if err != nil {
		return fmt.Errorf("read /etc/machine-id: %w", err)
	}
	machineID := strings.TrimSpace(string(b))
	oldKey, _ := config.ReadKey() // existing key proves identity on re-enroll
	ctx := context.Background()
	c := client.New(*rawURL, "")
	resp, err := c.Enroll(ctx, wire.EnrollRequest{
		Token:     *token,
		MachineID: machineID,
		AgentKey:  oldKey,
		Version:   version,
		Inventory: collect.Inventory(ctx, version),
	})
	if err != nil {
		return err
	}
	if err := config.Save(config.Config{URL: *rawURL, IntervalSeconds: resp.IntervalSeconds, InsecureHTTP: *insecure}); err != nil {
		return err
	}
	if err := config.WriteKey(resp.AgentKey); err != nil {
		return err
	}
	if err := config.WriteState(resp.AgentID, resp.ResourceID); err != nil {
		return err
	}
	if _, err := user.Lookup(config.ServiceUser); err == nil {
		_ = exec.Command("chown", "-R", config.ServiceUser+":", config.Path(config.StateDir)).Run()
	}
	fmt.Printf("enrolled: agent %s, resource %s, interval %ds\n", resp.AgentID, resp.ResourceID, resp.IntervalSeconds)
	return nil
}

func cmdRun() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config (run enroll first): %w", err)
	}
	if err := checkURL(cfg.URL, cfg.InsecureHTTP); err != nil {
		return err
	}
	key, err := config.ReadKey()
	if err != nil {
		return fmt.Errorf("read key (run enroll first): %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Printf("nexus-agent %s running against %s", version, cfg.URL)
	return runner.Run(ctx, cfg, client.New(cfg.URL, key), collect.NewCollector(), version)
}
