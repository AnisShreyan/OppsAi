package platform

import (
	"context"
	"errors"
	"regexp"
	"strings"
)

const DomainProjectHeader = "X-Oppsai-Project"
const DomainProofHeader = "X-Oppsai-Route-Proof"
const DomainProofPath = "/.well-known/oppsai-route"

var ErrDomainConflict = errors.New("the hostname is assigned to another project or the proxy routes changed")
var domainLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func ValidDomain(host string) bool {
	if len(host) > 253 || !strings.Contains(host, ".") {
		return false
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if !domainLabel.MatchString(label) {
			return false
		}
	}
	return labels[len(labels)-1][0] >= 'a' && labels[len(labels)-1][0] <= 'z'
}

type DomainRequest struct {
	Action string `json:"action"`
	ID     string `json:"id,omitempty"`
	Host   string `json:"host,omitempty"`
}

func (r DomainRequest) Valid() bool {
	if r.Action == "capabilities" {
		return r.ID == "" && r.Host == ""
	}
	if !workloadID.MatchString(r.ID) {
		return false
	}
	switch r.Action {
	case "status", "remove":
		return r.Host == ""
	case "configure":
		return ValidDomain(r.Host)
	default:
		return false
	}
}

type DomainRoute struct {
	Host  string `json:"host"`
	Proof string `json:"proof"`
}

type DomainManager interface {
	Domain(context.Context, DomainRequest) (DomainRoute, error)
}
