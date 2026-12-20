//go:build !linux

package projects

import "context"

func (Handler) publishDraft(context.Context, string, string, string, []draftFile) (Project, error) {
	return Project{}, errCloneUnavailable
}
