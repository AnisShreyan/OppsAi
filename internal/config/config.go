package config

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const DefaultPath = "/etc/oppsai/config.json"

type Config struct {
	Listen       string `json:"listen"`
	Origin       string `json:"origin"`
	Database     string `json:"database"`
	Workspace    string `json:"workspace"`
	AgentSocket  string `json:"agentSocket"`
	CodexBinary  string `json:"codexBinary,omitempty"`
	StaticListen string `json:"staticListen,omitempty"`
	StaticOrigin string `json:"staticOrigin,omitempty"`
}

func Load(path string) (Config, error) {
	cfg := Config{
		Listen: "127.0.0.1:8088", Origin: "http://127.0.0.1:8088",
		Database: "/var/lib/oppsai/oppsai.db", Workspace: "/srv/oppsai/projects",
		AgentSocket: "/run/oppsai-agent/agent.sock",
	}
	file, err := os.Open(path)
	if err != nil {
		return cfg, err
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil {
		return cfg, err
	}
	if err := cfg.Validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func (c Config) Validate() error {
	if !loopbackAddress(c.Listen) {
		return fmt.Errorf("listen must use an explicit loopback IP and port")
	}
	origin, err := url.Parse(c.Origin)
	if err != nil || origin.Hostname() == "" || origin.User != nil || origin.Path != "" ||
		origin.RawQuery != "" || origin.ForceQuery || origin.Fragment != "" ||
		(origin.Scheme != "https" && (origin.Scheme != "http" || !net.ParseIP(origin.Hostname()).IsLoopback())) {
		return fmt.Errorf("origin must be an HTTPS origin or HTTP on an explicit loopback IP")
	}
	if c.StaticOrigin != "" || c.StaticListen != "" {
		staticOrigin, err := url.Parse(c.StaticOrigin)
		if !loopbackAddress(c.StaticListen) || c.StaticListen == c.Listen || err != nil ||
			staticOrigin.Scheme != "https" || staticOrigin.Hostname() == "" ||
			strings.EqualFold(staticOrigin.Hostname(), origin.Hostname()) ||
			staticOrigin.User != nil || staticOrigin.Path != "" || staticOrigin.RawQuery != "" ||
			staticOrigin.ForceQuery || staticOrigin.Fragment != "" {
			return fmt.Errorf("static hosting needs a separate loopback listener and a distinct HTTPS hostname")
		}
	}
	for _, path := range []string{c.Database, c.Workspace, c.AgentSocket} {
		if !filepath.IsAbs(path) || filepath.Clean(path) != path {
			return fmt.Errorf("database, workspace and agent socket must be clean absolute paths")
		}
	}
	if c.CodexBinary != "" && !filepath.IsAbs(c.CodexBinary) {
		return fmt.Errorf("codexBinary must be an absolute executable path")
	}
	return nil
}

func loopbackAddress(address string) bool {
	host, port, err := net.SplitHostPort(address)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return false
	}
	number, err := strconv.ParseUint(port, 10, 16)
	return err == nil && number > 0
}
