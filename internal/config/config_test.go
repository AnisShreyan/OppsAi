package config

import "testing"

func TestValidateStaticOriginLoopbackAndHTTPS(t *testing.T) {
	base := Config{
		Listen:      "127.0.0.1:8088",
		Origin:      "http://127.0.0.1:8088",
		Database:    "/tmp/oppsai.db",
		Workspace:   "/tmp/workspace",
		AgentSocket: "/tmp/agent.sock",
	}

	loopback := base
	loopback.StaticListen = "127.0.0.1:8089"
	loopback.StaticOrigin = "http://localhost:18089"
	if err := loopback.Validate(); err != nil {
		t.Fatalf("expected loopback static origin to validate: %v", err)
	}

	for _, bad := range []Config{
		func() Config {
			c := base
			c.StaticListen = "127.0.0.1:8089"
			c.StaticOrigin = "http://localhost"
			return c
		}(),
		func() Config {
			c := base
			c.StaticListen = "127.0.0.1:8089"
			c.StaticOrigin = "http://127.0.0.1:8088"
			return c
		}(),
		func() Config {
			c := base
			c.StaticListen = "127.0.0.1:8089"
			c.StaticOrigin = "https://127.0.0.1:18089"
			return c
		}(),
		func() Config {
			c := base
			c.StaticListen = "127.0.0.1:8089"
			c.StaticOrigin = "http://sites.example.org:18089"
			return c
		}(),
	} {
		if err := bad.Validate(); err == nil {
			t.Fatalf("expected invalid static origin %q to fail validation", bad.StaticOrigin)
		}
	}
}

func TestSharedProjectOriginRequiresExplicitHTTPS(t *testing.T) {
	cfg := Config{Listen: "127.0.0.1:8088", Origin: "https://panel.example.com", Database: "/tmp/db", Workspace: "/tmp/workspace", AgentSocket: "/tmp/agent.sock", StaticListen: "127.0.0.1:18089", StaticOrigin: "https://panel.example.com"}
	if cfg.Validate() == nil {
		t.Fatal("shared origin enabled implicitly")
	}
	cfg.SharedProjectOrigin = true
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	cfg.StaticOrigin = "https://other.example.com"
	if cfg.Validate() == nil {
		t.Fatal("mismatched shared origin allowed")
	}
}
