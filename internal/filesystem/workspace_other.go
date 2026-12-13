//go:build !linux

package filesystem

import "net/http"

func openWorkspace(string) (workspaceView, error) { return nil, errUnsupported }

func platformStatus(error) (int, string) {
	return http.StatusInternalServerError, "workspace operation failed"
}
