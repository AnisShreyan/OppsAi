package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// CatalogRepair is supplied by the host administrator. Commands run as the
// dashboard service account with fixed arguments and no shell interpolation.
type CatalogRepair struct {
	Unit    string   `json:"unit"`
	Match   string   `json:"match"`
	Command []string `json:"command"`
	Check   []string `json:"check"`
}

func (h *Handler) LoadCatalog(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != 0 || !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || info.Size() > 65536 {
		return errors.New("repair catalog must be a root-owned regular file without group or other write access")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var entries []CatalogRepair
	if err := json.Unmarshal(raw, &entries); err != nil {
		return err
	}
	for _, entry := range entries {
		if !unitName.MatchString(entry.Unit) || strings.TrimSpace(entry.Match) == "" ||
			len(entry.Command) == 0 || !filepath.IsAbs(entry.Command[0]) ||
			len(entry.Check) == 0 || !filepath.IsAbs(entry.Check[0]) {
			return fmt.Errorf("invalid repair catalog entry for %q", entry.Unit)
		}
	}
	h.catalog = entries
	return nil
}

func (h *Handler) matchRepair(unit, logs string) int {
	for i, entry := range h.catalog {
		if entry.Unit == unit && strings.Contains(logs, entry.Match) {
			return i + 1
		}
	}
	return 0
}

func runCatalogCommand(ctx context.Context, argv []string) error {
	bounded, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(bounded, argv[0], argv[1:]...)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C"}
	cmd.Dir = "/"
	cmd.WaitDelay = time.Second
	return cmd.Run()
}

func (h *Handler) executeCatalog(ctx context.Context, unit string, entry CatalogRepair) (int, result) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 35*time.Second)
	defer cancel()
	outcome := result{Service: unit, Status: "unverified"}
	var baseline *exec.ExitError
	if err := runCatalogCommand(ctx, entry.Check); !errors.As(err, &baseline) || baseline.ExitCode() != 1 {
		outcome.Error = "The check did not confirm the original fault. The repair was not run."
		return 409, outcome
	}
	if runCatalogCommand(ctx, entry.Command) != nil {
		outcome.Error = "The repair command failed or timed out."
		return 502, outcome
	}
	verify, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	observed, stable := h.verify(verify, unit, time.Second)
	outcome.ObservedStatus = observed.Status
	if !stable {
		outcome.Error = "The repair ran, but the service did not stabilize."
		return 409, outcome
	}
	if runCatalogCommand(ctx, entry.Check) != nil {
		outcome.Error = "The repair ran, but the original fault check did not pass."
		return 409, outcome
	}
	now := time.Now().UTC()
	outcome.Status, outcome.VerifiedAt = "verified", &now
	return 200, outcome
}
