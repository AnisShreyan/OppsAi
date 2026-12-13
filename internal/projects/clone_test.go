package projects

import (
	"errors"
	"net/netip"
	"testing"
)

func TestPublicRepositoryURL(t *testing.T) {
	valid, err := repositoryURL("https://GitHub.com/Octocat/Hello-World.git")
	if err != nil || valid.String() != "https://github.com/Octocat/Hello-World.git" {
		t.Fatalf("canonical HTTPS repository URL = %v, %v", valid, err)
	}
	for _, url := range []string{
		"http://github.com/owner/repo", "https://account:token@github.com/owner/repo",
		"https://github.com:443/owner/repo", "https://github.com/owner/../repo",
		"https://github.com/owner/repo?token=value", "https://github.com/name%2Frepo.git",
		"https://127.0.0.1/owner/repo", "https://github.com/owner/repo#ref", "ext::git",
	} {
		if _, err := repositoryURL(url); !errors.Is(err, errRepository) {
			t.Errorf("expected restricted URL %q to be rejected", url)
		}
	}
}

func TestGitNetworkAddressPolicy(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "100.100.100.200", "198.18.0.1", "::1", "::ffff:127.0.0.1"} {
		if publicIPv4(netip.MustParseAddr(host)) {
			t.Errorf("unexpected approval for %q", host)
		}
	}
	if !publicIPv4(netip.MustParseAddr("8.8.8.8")) {
		t.Fatal("ordinary public IPv4 address rejected")
	}
}
