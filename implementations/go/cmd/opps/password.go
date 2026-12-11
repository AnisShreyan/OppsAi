package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/AnisShreyan/OppsAi/implementations/go/internal/auth"
	"golang.org/x/sys/unix"
)

func resetPassword(ctx context.Context, service *auth.Service) error {
	required, err := service.SetupRequired(ctx)
	if err != nil {
		return err
	}
	if required {
		return auth.ErrSetupRequired
	}
	password, err := promptReplacementPassword(ctx, int(os.Stdin.Fd()), os.Stderr)
	if err != nil {
		return err
	}
	if err := service.ResetPassword(ctx, password); err != nil {
		return err
	}
	fmt.Println("Administrator password updated. All sessions revoked.")
	return nil
}

func promptReplacementPassword(ctx context.Context, fd int, output io.Writer) (password string, err error) {
	original, err := unix.IoctlGetTermios(fd, getTerminalMode)
	if errors.Is(err, unix.ENOTTY) {
		return "", errors.New("reset-password requires an interactive terminal on stdin")
	}
	if err != nil {
		return "", fmt.Errorf("read terminal settings: %w", err)
	}
	hidden := *original
	hidden.Lflag &^= unix.ECHO | unix.ECHONL
	hidden.Lflag |= unix.ICANON | unix.ISIG
	hidden.Iflag &^= unix.IGNCR | unix.INLCR
	hidden.Iflag |= unix.ICRNL
	if err := unix.IoctlSetTermios(fd, setTerminalMode, &hidden); err != nil {
		return "", fmt.Errorf("disable terminal echo: %w", err)
	}
	defer func() {
		// Discard unread input and restore echo without waiting for terminal output to drain.
		if flushErr := flushTerminalInput(fd); flushErr != nil {
			err = errors.Join(err, fmt.Errorf("discard unread terminal input: %w", flushErr))
		}
		if restoreErr := unix.IoctlSetTermios(fd, setTerminalMode, original); restoreErr != nil {
			err = errors.Join(err, fmt.Errorf("restore terminal settings: %w", restoreErr))
		}
	}()

	password, err = readPasswordLine(ctx, fd, output, "New administrator password: ")
	if err != nil {
		return "", err
	}
	confirmation, err := readPasswordLine(ctx, fd, output, "Confirm new password: ")
	if err != nil {
		return "", err
	}
	if password != confirmation {
		return "", errors.New("passwords do not match")
	}
	return password, nil
}

func readPasswordLine(ctx context.Context, fd int, output io.Writer, prompt string) (string, error) {
	if _, err := fmt.Fprint(output, prompt); err != nil {
		return "", err
	}
	defer fmt.Fprintln(output)
	poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	// Wait for a cooked line in short intervals so signals can restore terminal echo.
	for ctx.Err() == nil {
		ready, err := unix.Poll(poll, 100)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("wait for password input: %w", err)
		}
		if ready == 0 {
			continue
		}
		if poll[0].Revents&unix.POLLIN == 0 {
			return "", io.EOF
		}
		var input [auth.MaxPasswordBytes + 2]byte
		defer clear(input[:])
		size, err := unix.Read(fd, input[:])
		if err != nil {
			return "", fmt.Errorf("read password input: %w", err)
		}
		if size > auth.MaxPasswordBytes+1 {
			return "", auth.ErrInvalidPassword
		}
		if size == 0 || input[size-1] != '\n' {
			return "", io.ErrUnexpectedEOF
		}
		return string(input[:size-1]), nil
	}
	return "", ctx.Err()
}
