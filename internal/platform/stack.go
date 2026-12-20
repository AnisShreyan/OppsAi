package platform

import (
	"encoding/json"
	"io"
	"regexp"
)

const StackManifestName = "oppsai-stack.json"
const MaxStackServices = 3

var serviceName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

type StackManifest struct {
	Services []string `json:"services"`
}

func ReadStackManifest(source io.Reader) (StackManifest, error) {
	var manifest StackManifest
	decoder := json.NewDecoder(io.LimitReader(source, 4097))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil || decoder.Decode(new(any)) != io.EOF ||
		decoder.InputOffset() > 4096 || !ValidStackServices(manifest.Services) {
		return StackManifest{}, ErrWorkloadInvalid
	}
	return manifest, nil
}

func ValidStackServices(services []string) bool {
	if len(services) == 0 || len(services) > MaxStackServices {
		return false
	}
	names := make(map[string]bool, len(services))
	for _, name := range services {
		if !serviceName.MatchString(name) || names[name] || name == "app" {
			return false
		}
		names[name] = true
	}
	return true
}
