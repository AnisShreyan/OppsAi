package config

import (
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"strconv"
)

type Config struct {
	Address  string
	DataDir  string
	LogLevel slog.Level
}

func Load() (Config, error) {
	cfg := Config{
		Address: env("OPPS_ADDR", "127.0.0.1:8080"),
		DataDir: env("OPPS_DATA_DIR", ".data"),
	}
	host, port, err := net.SplitHostPort(cfg.Address)
	if err != nil {
		return Config{}, fmt.Errorf("OPPS_ADDR must be a numeric loopback address and port: %w", err)
	}
	ip, ipErr := netip.ParseAddr(host)
	number, portErr := strconv.Atoi(port)
	if ipErr != nil || !ip.IsLoopback() || portErr != nil || number < 1 || number > 65535 || strconv.Itoa(number) != port {
		return Config{}, fmt.Errorf("OPPS_ADDR must be a numeric loopback address and port from 1 to 65535")
	}
	cfg.Address = net.JoinHostPort(ip.String(), port)
	if err := cfg.LogLevel.UnmarshalText([]byte(env("OPPS_LOG_LEVEL", "info"))); err != nil {
		return Config{}, fmt.Errorf("OPPS_LOG_LEVEL: %w", err)
	}
	return cfg, nil
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
