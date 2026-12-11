package config

import "testing"

func TestLoopbackAddress(t *testing.T) {
	for _, c := range []struct{ input, address string }{
		{"", "127.0.0.1:8080"},
		{"127.0.0.2:9000", "127.0.0.2:9000"},
		{"[0:0:0:0:0:0:0:1]:8080", "[::1]:8080"},
		{"localhost:8080", ""},
		{"0.0.0.0:8080", ""},
		{"127.0.0.1:0", ""},
		{"127.0.0.1:08080", ""},
		{"127.0.0.1:65536", ""},
	} {
		t.Run(c.input, func(t *testing.T) {
			t.Setenv("OPPS_ADDR", c.input)
			t.Setenv("OPPS_LOG_LEVEL", "info")
			cfg, err := Load()
			if c.address == "" && err == nil || c.address != "" && (err != nil || cfg.Address != c.address) {
				t.Fatalf("Load() got address %q, error %v; expected address %q", cfg.Address, err, c.address)
			}
		})
	}
}
