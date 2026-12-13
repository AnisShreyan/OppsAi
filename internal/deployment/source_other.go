//go:build !linux

package deployment

import (
	"context"
	"os"
)

func privateDirectory(os.FileInfo) bool { return false }

func operationLock(string) (func(), error) { return nil, errUnavailable }

func publishRelease(string, string) error { return errUnavailable }

func copyStaticTree(context.Context, string, string, string) error { return errUnavailable }
