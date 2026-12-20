package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/auth"
	"github.com/AnisShreyan/OppsAi/internal/config"
	"github.com/AnisShreyan/OppsAi/internal/database"
	"github.com/AnisShreyan/OppsAi/internal/updater"
	"golang.org/x/term"
)

var version = "v0.1.0-alpha"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "oppsai:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Println("Usage: oppsai <serve|setup|status|logs|password-reset|restart|update|doctor|backup|uninstall|version> [options]")
		return nil
	}
	command := args[0]
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	configPath := flags.String("config", config.DefaultPath, "path to OppsAi server configuration")
	var yes *bool
	var output *string
	if command == "backup" {
		output = flags.String("output", "", "new backup file in the database directory")
	}
	if command == "uninstall" {
		yes = flags.Bool("yes", false, "confirm removal of services and binaries while preserving data")
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if command != "update" && flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	switch command {
	case "version", "--version":
		fmt.Println(version)
		return nil
	case "update":
		if flags.NArg() != 1 {
			return errors.New("usage: sudo oppsai update vVERSION")
		}
		return updater.RunInstalled("--update", flags.Arg(0))
	case "uninstall":
		if !*yes {
			return errors.New("confirm with sudo oppsai uninstall --yes")
		}
		return updater.RunInstalled("--uninstall", "--yes")
	case "logs":
		return runCommand("/usr/bin/journalctl", "-u", "oppsai.service", "-u", "oppsai-agent.service", "-n", "100", "--no-pager")
	case "restart":
		return runCommand("/usr/bin/systemctl", "restart", "oppsai-agent.service", "oppsai.service")
	case "serve", "setup", "password-reset", "status", "doctor", "backup":
	default:
		return fmt.Errorf("unknown command %q", command)
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}
	if command == "status" || command == "doctor" {
		return status(cfg, command == "doctor")
	}
	if os.Geteuid() == 0 {
		return errors.New("run this command as the configured unprivileged OppsAi service account")
	}
	db, err := database.Open(cfg.Database)
	if err != nil {
		return err
	}
	defer db.Close()
	if command == "backup" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if err := database.Backup(ctx, db, cfg.Database, *output); err != nil {
			return err
		}
		fmt.Println("SQLite snapshot saved.")
		return nil
	}
	authService := auth.New(db)
	if command == "setup" || command == "password-reset" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		return setup(ctx, authService, command == "password-reset")
	}
	initialized, err := authService.Initialized(context.Background())
	if err != nil {
		return err
	}
	if !initialized {
		return errors.New("run oppsai setup first")
	}
	listeners, cleanup, err := application(cfg, authService, db)
	if err != nil {
		return err
	}
	defer cleanup()
	return serve(listeners...)
}

func setup(ctx context.Context, service *auth.Service, reset bool) error {
	initialized, err := service.Initialized(ctx)
	if err != nil {
		return err
	}
	if initialized && !reset {
		fmt.Println("OppsAi is already initialized.")
		return nil
	}
	if !initialized && reset {
		return errors.New("run setup before resetting the password")
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return errors.New("setup requires a controlling terminal")
	}
	defer tty.Close()
	var username string
	if !reset {
		fmt.Fprint(tty, "Username: ")
		input := bufio.NewReader(io.LimitReader(tty, 1024))
		value, err := input.ReadString('\n')
		if err != nil {
			return err
		}
		username = strings.TrimSpace(value)
		if err := auth.ValidateUsername(username); err != nil {
			return err
		}
	}
	password, err := promptPassword(tty, func(prompt string) ([]byte, error) {
		return readPassword(tty, prompt)
	})
	if err != nil {
		return err
	}
	defer clear(password)
	if reset {
		if err := service.Reset(ctx, string(password)); err != nil {
			return err
		}
		fmt.Println("Password reset and all dashboard sessions revoked.")
		return nil
	}
	created, err := service.Setup(ctx, username, string(password))
	if err != nil {
		return err
	}
	if created {
		fmt.Println("OppsAi administrator initialized.")
	} else {
		fmt.Println("OppsAi is already initialized.")
	}
	return nil
}

func promptPassword(out io.Writer, read func(string) ([]byte, error)) ([]byte, error) {
	for {
		password, err := read("Password (at least 12 bytes): ")
		if err != nil {
			clear(password)
			return nil, err
		}
		if err := auth.ValidatePassword(string(password)); err != nil {
			clear(password)
			fmt.Fprintln(out, err, "— try again.")
			continue
		}
		confirm, err := read("Confirm password: ")
		match := string(password) == string(confirm)
		clear(confirm)
		if err != nil {
			clear(password)
			return nil, err
		}
		if match {
			return password, nil
		}
		clear(password)
		fmt.Fprintln(out, "Passwords do not match. Try again.")
	}
}

func readPassword(tty *os.File, prompt string) ([]byte, error) {
	fmt.Fprint(tty, prompt)
	value, err := term.ReadPassword(int(tty.Fd()))
	fmt.Fprintln(tty)
	return value, err
}

type applicationListener struct {
	Address string
	Handler http.Handler
}

func serve(listeners ...applicationListener) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	type binding struct {
		Server   *http.Server
		Listener net.Listener
	}
	bindings := make([]binding, 0, len(listeners))
	defer func() {
		for _, bound := range bindings {
			_ = bound.Listener.Close()
		}
	}()
	for _, service := range listeners {
		listener, err := net.Listen("tcp", service.Address)
		if err != nil {
			return err
		}
		server := &http.Server{
			Addr: service.Address, Handler: service.Handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second,
			MaxHeaderBytes: 16 << 10, BaseContext: func(net.Listener) context.Context { return ctx },
		}
		bindings = append(bindings, binding{Server: server, Listener: listener})
	}

	results := make(chan error, len(bindings))
	for _, bound := range bindings {
		slog.Info("listener opened", "address", bound.Server.Addr, "version", version)
		go func() { results <- bound.Server.Serve(bound.Listener) }()
	}
	var err error
	select {
	case <-ctx.Done():
	case err = <-results:
	}
	stop()
	deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, bound := range bindings {
		if shutdownErr := bound.Server.Shutdown(deadline); shutdownErr != nil {
			_ = bound.Server.Close()
		}
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func status(cfg config.Config, doctor bool) error {
	client := http.Client{
		Timeout:       3 * time.Second,
		Transport:     &http.Transport{},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer client.CloseIdleConnections()
	resp, err := client.Get("http://" + cfg.Listen + "/healthz")
	if err == nil {
		defer resp.Body.Close()
		var health struct{ Status, Version string }
		if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&health) != nil || health.Status != "ok" {
			err = errors.New("dashboard health check failed")
		} else {
			fmt.Printf("Dashboard healthy (%s) at %s\n", health.Version, cfg.Origin)
		}
	}
	if !doctor {
		return err
	}
	fmt.Printf("Platform: %s/%s\n", runtime.GOOS, runtime.GOARCH)
	fmt.Printf("Authorized project workspace: %s\n", cfg.Workspace)
	if stat, e := os.Stat(cfg.Workspace); e != nil || !stat.IsDir() {
		fmt.Println("Workspace directory unavailable")
		err = errors.Join(err, errors.New("workspace check failed"))
	}
	conn, e := net.DialTimeout("unix", cfg.AgentSocket, time.Second)
	if e != nil {
		fmt.Println("Management agent socket unavailable")
		err = errors.Join(err, errors.New("agent socket check failed"))
	} else {
		_ = conn.Close()
		fmt.Println("Management agent socket reachable")
	}
	return err
}

func runCommand(program string, args ...string) error {
	cmd := exec.Command(program, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}
