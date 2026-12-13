//go:build !linux

package agent

import (
	"context"
	"net"
)

func Serve(context.Context, Config) error { return ErrUnavailable }

func verifyServer(net.Conn) error { return ErrUnavailable }
