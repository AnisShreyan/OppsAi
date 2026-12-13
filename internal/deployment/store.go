package deployment

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/incidents"
)

func createPrivateDirectory(path string) error {
	if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || !privateDirectory(info) {
		return errUnavailable
	}
	return nil
}

func loadState(project string) (state, error) {
	file, err := os.Open(filepath.Join(project, "state.json"))
	if errors.Is(err, os.ErrNotExist) {
		return state{}, nil
	}
	if err != nil {
		return state{}, err
	}
	defer file.Close()
	var current state
	decoder := json.NewDecoder(io.LimitReader(file, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&current); err != nil {
		return state{}, err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return state{}, errors.New("invalid release state")
	}
	if !releasePattern.MatchString(current.Active) ||
		current.Previous != "" && (!releasePattern.MatchString(current.Previous) || current.Previous == current.Active) {
		return state{}, errors.New("invalid release state")
	}
	return current, nil
}

func saveState(project string, next state) error {
	file, err := os.CreateTemp(project, ".state-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := json.NewEncoder(file).Encode(next); err != nil {
		_ = file.Close()
		return err
	}
	if err := errors.Join(file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(project, "state.json"))
}

var deploymentSlots = make(chan struct{}, 2)

func (h Handler) operate(ctx context.Context, id, folder, action string) (result state, operationErr error) {
	select {
	case deploymentSlots <- struct{}{}:
		defer func() { <-deploymentSlots }()
	default:
		return state{}, errBusy
	}
	project := h.projectDirectory(id)
	if err := createPrivateDirectory(filepath.Dir(project)); err != nil {
		return state{}, err
	}
	if err := createPrivateDirectory(project); err != nil {
		return state{}, err
	}
	unlock, err := operationLock(project)
	if err != nil {
		return state{}, err
	}
	defer unlock()
	if action == "deploy" && h.DB != nil {
		defer func() {
			if errors.Is(operationErr, context.Canceled) {
				return
			}
			record, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			defer cancel()
			observation := incidents.Observation{
				Key: "deploy/" + id, Title: "Static deployment failed for " + folder, Severity: "warning",
				Summary: "OppsAi could not publish the new static snapshot.", Active: operationErr != nil,
			}
			if err := (incidents.Store{DB: h.DB}).Record(record, []incidents.Observation{observation}, time.Now()); err != nil {
				slog.Error("could not record deployment outcome", "error", err)
			}
		}()
	}
	current, err := loadState(project)
	if err != nil {
		return state{}, err
	}
	releases := filepath.Join(project, "releases")
	if action == "rollback" {
		if current.Previous == "" {
			return state{}, errNoRollback
		}
		if err := validateRelease(filepath.Join(releases, current.Previous)); err != nil {
			return state{}, err
		}
		if err := ctx.Err(); err != nil {
			return state{}, err
		}
		next := state{Active: current.Previous, Previous: current.Active}
		return next, saveState(project, next)
	}

	if err := createPrivateDirectory(releases); err != nil {
		return state{}, err
	}
	staging, err := os.MkdirTemp(releases, ".stage-")
	if err != nil {
		return state{}, err
	}
	defer os.RemoveAll(staging)
	if err := copyStaticTree(ctx, h.Workspace, folder, staging); err != nil {
		return state{}, err
	}
	if err := validateRelease(staging); err != nil {
		return state{}, err
	}
	if err := ctx.Err(); err != nil {
		return state{}, err
	}
	next := state{Active: rand.Text(), Previous: current.Active}
	published := filepath.Join(releases, next.Active)
	if err := publishRelease(staging, published); err != nil {
		return state{}, err
	}
	if err := saveState(project, next); err != nil {
		_ = os.RemoveAll(published)
		return state{}, err
	}
	if current.Previous != "" {
		_ = os.RemoveAll(filepath.Join(releases, current.Previous))
	}
	return next, nil
}

func validateRelease(root string) error {
	info, err := os.Lstat(filepath.Join(root, "index.html"))
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return errInvalidSource
	}
	return nil
}
