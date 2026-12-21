package config

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/AnisShreyan/OppsAi/internal/platform"
)

const DefaultPath = "/etc/oppsai/config.json"

var recoveryUnit = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.@-]{0,118}\.service$`)

type Config struct {
	EmbeddingAddress        string   `json:"embeddingAddress,omitempty"`
	EmbeddingModel          string   `json:"embeddingModel,omitempty"`
	Listen                  string   `json:"listen"`
	Origin                  string   `json:"origin"`
	Database                string   `json:"database"`
	Workspace               string   `json:"workspace"`
	AgentSocket             string   `json:"agentSocket"`
	AutoRestartUnits        []string `json:"autoRestartUnits,omitempty"`
	CodexBinary             string   `json:"codexBinary,omitempty"`
	StaticListen            string   `json:"staticListen,omitempty"`
	SharedProjectOrigin     bool     `json:"sharedProjectOrigin,omitempty"`
	StaticOrigin            string   `json:"staticOrigin,omitempty"`
	ProjectListen           string   `json:"projectListen,omitempty"`
	ProjectDomainSuffix     string   `json:"projectDomainSuffix,omitempty"`
	ProjectIngressAddresses []string `json:"projectIngressAddresses,omitempty"`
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
	if c.SharedProjectOrigin && (c.StaticOrigin != c.Origin || origin.Scheme != "https") {
		return fmt.Errorf("shared project hosting requires the dashboard HTTPS origin")
	}
	if c.StaticOrigin != "" || c.StaticListen != "" {
		staticOrigin, err := url.Parse(c.StaticOrigin)
		loopbackStatic := err == nil && staticOrigin.Scheme == "http" &&
			(strings.EqualFold(staticOrigin.Hostname(), "localhost") ||
				(net.ParseIP(staticOrigin.Hostname()) != nil && net.ParseIP(staticOrigin.Hostname()).IsLoopback())) &&
			staticOrigin.Port() != "" && !strings.EqualFold(staticOrigin.Host, origin.Host)
		httpsStatic := err == nil && staticOrigin.Scheme == "https" && staticOrigin.Hostname() != "" &&
			(!strings.EqualFold(staticOrigin.Hostname(), origin.Hostname()) ||
				(c.SharedProjectOrigin && staticOrigin.Host == origin.Host && origin.Scheme == "https"))
		if !loopbackAddress(c.StaticListen) || c.StaticListen == c.Listen || (!httpsStatic && !loopbackStatic) ||
			staticOrigin.User != nil || staticOrigin.Path != "" || staticOrigin.RawQuery != "" ||
			staticOrigin.ForceQuery || staticOrigin.Fragment != "" {
			return fmt.Errorf("static hosting needs a separate loopback listener and a distinct HTTPS hostname or loopback HTTP origin")
		}
	}
	if c.ProjectListen != "" || c.ProjectDomainSuffix != "" || len(c.ProjectIngressAddresses) != 0 {
		host, port, _ := net.SplitHostPort(c.ProjectListen)
		_, dashboardPort, _ := net.SplitHostPort(c.Listen)
		_, staticPort, _ := net.SplitHostPort(c.StaticListen)
		if host != "127.0.0.1" || !loopbackAddress(c.ProjectListen) || port == dashboardPort || port == staticPort ||
			!platform.ValidDomain(c.ProjectDomainSuffix) || len(c.ProjectIngressAddresses) == 0 || len(c.ProjectIngressAddresses) > 8 {
			return fmt.Errorf("project domains require a distinct IPv4 loopback listener, hostname suffix and ingress IP addresses")
		}
		for _, origin := range []string{c.Origin, c.StaticOrigin} {
			if parsed, err := url.Parse(origin); err == nil {
				hostname := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
				if hostname == c.ProjectDomainSuffix || strings.HasSuffix(hostname, "."+c.ProjectDomainSuffix) {
					return fmt.Errorf("project domains must exclude the dashboard and static listener hostnames")
				}
			}
		}
		for _, address := range c.ProjectIngressAddresses {
			if ip := net.ParseIP(address); ip == nil || !ip.IsGlobalUnicast() {
				return fmt.Errorf("project ingress addresses must be unicast IP literals")
			}
		}
	}
	for _, path := range []string{c.Database, c.Workspace, c.AgentSocket} {
		if !filepath.IsAbs(path) || filepath.Clean(path) != path {
			return fmt.Errorf("database, workspace and agent socket must be clean absolute paths")
		}
	}
	if len(c.AutoRestartUnits) > 8 {
		return fmt.Errorf("autoRestartUnits supports at most eight systemd services")
	}
	units := make(map[string]bool, len(c.AutoRestartUnits))
	for _, unit := range c.AutoRestartUnits {
		if !recoveryUnit.MatchString(unit) || units[unit] || unit == "oppsai.service" || unit == "oppsai-agent.service" {
			return fmt.Errorf("autoRestartUnits requires unique exact service names and excludes OppsAi itself")
		}
		units[unit] = true
	}
	if c.EmbeddingAddress != "" || c.EmbeddingModel != "" {
		if !loopbackAddress(c.EmbeddingAddress) || strings.TrimSpace(c.EmbeddingModel) == "" {
			return fmt.Errorf("embeddingAddress requires a loopback IP and port with embeddingModel")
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
