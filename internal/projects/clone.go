package projects

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
)

var (
	errCloneUnavailable = errors.New("Git import requires Linux with git and prlimit enabled")
	errRepository       = errors.New("enter a public HTTPS Git repository URL without credentials, ports, a query or a fragment")
	errCloneBusy        = errors.New("another Git import is already running")
	errCloneFailed      = errors.New("clone failed or exceeded its resource limits")
	errUnregistered     = errors.New("repository copied but could not be registered; import the existing folder")
	repoHost            = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$`)
	repoComponent       = regexp.MustCompile(`^[A-Za-z0-9._-]{1,255}$`)
	reservedIPv4        = [...]netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("192.88.99.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"),
	}
)

func repositoryURL(input string) (*url.URL, error) {
	if len(input) > 2048 || strings.ContainsAny(input, "%?#") {
		return nil, errRepository
	}
	parsed, err := url.Parse(input)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Opaque != "" ||
		len(parsed.Host) > 253 || !repoHost.MatchString(parsed.Host) || !strings.Contains(parsed.Host, ".") ||
		net.ParseIP(parsed.Host) != nil || strings.Contains(parsed.Host, "..") {
		return nil, errRepository
	}
	parts := strings.Split(strings.TrimPrefix(parsed.Path, "/"), "/")
	for _, part := range parts {
		if !repoComponent.MatchString(part) || part == "." || part == ".." {
			return nil, errRepository
		}
	}
	parsed.Host = strings.ToLower(parsed.Host)
	return parsed, nil
}

func publicIPv4(ip netip.Addr) bool {
	if !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, network := range reservedIPv4 {
		if network.Contains(ip) {
			return false
		}
	}
	return true
}
