//go:build !embedui

package config

import "os"

func DevOrigin() string {
	if os.Getenv("OPPS_VITE_PROXY") == "1" {
		return "http://127.0.0.1:5173"
	}
	return ""
}
