package agent

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/platform"
)

const (
	DefaultSocket  = "/run/oppsai-agent/agent.sock"
	DefaultProject = "/srv/oppsai/projects"
	MaxFrame       = 64 * 1024
	FrameInput     = 1
	FrameResize    = 2
	FrameOutput    = 3
)

var (
	ErrUnavailable = errors.New("Linux management agent is unavailable")
	ErrForbidden   = errors.New("operation is outside the agent's allowlist")
	ErrOperation   = errors.New("Linux management operation failed")
	unitName       = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.@-]{0,247}\.service$`)
)

type Config struct {
	Socket            string
	DashboardUser     string
	TerminalUser      string
	TerminalGroup     string
	ProjectRoot       string
	Units             string
	DeployUser        string
	DeploySocket      string
	DeployBuildBus    string
	ProxySocket       string
	ProxyUser         string
	ProxyGateway      string
	ProxyDomainSuffix string
}

type request struct {
	Op       string                    `json:"op"`
	Unit     string                    `json:"unit,omitempty"`
	Action   string                    `json:"action,omitempty"`
	Path     string                    `json:"path,omitempty"`
	Workload *platform.WorkloadRequest `json:"workload,omitempty"`
	Domain   *platform.DomainRequest   `json:"domain,omitempty"`
}

type response struct {
	Error     string                      `json:"error,omitempty"`
	Inventory []platform.InventoryItem    `json:"inventory,omitempty"`
	Services  []platform.Service          `json:"services,omitempty"`
	Logs      string                      `json:"logs,omitempty"`
	Service   *platform.ServiceDiagnostic `json:"service,omitempty"`
	Workload  *WorkloadReply              `json:"workload,omitempty"`
	Domain    *platform.DomainRoute       `json:"domain,omitempty"`
}

func decodeMessage(message []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(message))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("expected one request")
	}
	return nil
}

func writeMessage(w io.Writer, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(body) > 2*1024*1024 {
		return ErrOperation
	}
	header := binary.BigEndian.AppendUint32(nil, uint32(len(body)))
	if _, err := w.Write(header); err != nil {
		return err
	}
	_, err = w.Write(body)
	return err
}

func readMessage(r io.Reader, target any, limit uint32) error {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return err
	}
	size := binary.BigEndian.Uint32(header[:])
	if size == 0 || size > limit {
		return errors.New("invalid agent message size")
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(r, body); err != nil {
		return err
	}
	return decodeMessage(body, target)
}

// ReadFrame reads one bounded PTY frame.
func ReadFrame(r io.Reader) (byte, []byte, error) {
	var header [5]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return 0, nil, err
	}
	size := binary.BigEndian.Uint32(header[1:])
	if size > MaxFrame {
		return 0, nil, errors.New("invalid terminal frame size")
	}
	body := make([]byte, size)
	_, err := io.ReadFull(r, body)
	return header[0], body, err
}

// WriteFrame writes one bounded PTY frame. Calls must be serialized per connection.
func WriteFrame(w io.Writer, kind byte, body []byte) error {
	if len(body) > MaxFrame {
		return errors.New("terminal frame too large")
	}
	frame := binary.BigEndian.AppendUint32([]byte{kind}, uint32(len(body)))
	frame = append(frame, body...)
	_, err := w.Write(frame)
	return err
}

func ValidTerminalPath(path string) bool {
	return len(path) <= 1024 && filepath.IsLocal(path) && filepath.Clean(path) == path &&
		!strings.ContainsAny(path, "\x00\r\n")
}

type Client struct{ socket string }

func NewClient(socket string) *Client { return &Client{socket: socket} }

func (client *Client) exchange(ctx context.Context, req request, keepOpen bool) (response, net.Conn, error) {
	var result response
	dialer := net.Dialer{Timeout: 2 * time.Second}
	conn, err := dialer.DialContext(ctx, "unix", client.socket)
	if err != nil {
		return result, nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if err = verifyServer(conn); err != nil {
		_ = conn.Close()
		return result, nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	timeout := 40 * time.Second
	if req.Op == "workload" && req.Workload != nil && req.Workload.Action == "deploy" {
		timeout = 5*time.Minute + 30*time.Second
	}
	handshakeTimeout := time.Now().Add(timeout)
	if deadline, ok := ctx.Deadline(); ok && deadline.Before(handshakeTimeout) {
		handshakeTimeout = deadline
	}
	_ = conn.SetDeadline(handshakeTimeout)
	cancel := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer func() {
		if !cancel() || !keepOpen {
			_ = conn.Close()
		}
	}()
	if err = writeMessage(conn, req); err == nil {
		err = readMessage(conn, &result, 2*1024*1024)
	}
	if err != nil {
		keepOpen = false
		return result, nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if result.Error != "" {
		keepOpen = false
		switch result.Error {
		case "forbidden":
			return result, nil, ErrForbidden
		case "unavailable":
			return result, nil, ErrUnavailable
		case "conflict":
			return result, nil, platform.ErrDomainConflict
		default:
			return result, nil, ErrOperation
		}
	}
	_ = conn.SetDeadline(time.Time{})
	return result, conn, nil
}

func (client *Client) List(ctx context.Context) ([]platform.Service, error) {
	reply, _, err := client.exchange(ctx, request{Op: "services"}, false)
	return reply.Services, err
}

func (client *Client) Inventory(ctx context.Context) ([]platform.InventoryItem, error) {
	reply, _, err := client.exchange(ctx, request{Op: "inventory"}, false)
	return reply.Inventory, err
}

func (client *Client) Logs(ctx context.Context, unit string) (string, error) {
	reply, _, err := client.exchange(ctx, request{Op: "logs", Unit: unit}, false)
	return reply.Logs, err
}

func (client *Client) Change(ctx context.Context, unit, action string) error {
	_, _, err := client.exchange(ctx, request{Op: "change", Unit: unit, Action: action}, false)
	return err
}

func (client *Client) InspectService(ctx context.Context, unit string) (platform.ServiceDiagnostic, error) {
	reply, _, err := client.exchange(ctx, request{Op: "inspect-service", Unit: unit}, false)
	if errors.Is(err, ErrForbidden) {
		return platform.ServiceDiagnostic{}, platform.ErrServiceNotManageable
	}
	if err != nil {
		return platform.ServiceDiagnostic{}, err
	}
	if reply.Service == nil || reply.Service.Name != unit {
		return platform.ServiceDiagnostic{}, ErrOperation
	}
	return *reply.Service, nil
}

func (client *Client) RestartFailedService(ctx context.Context, unit string) error {
	_, _, err := client.exchange(ctx, request{Op: "restart-failed-service", Unit: unit}, false)
	return err
}

func (client *Client) Terminal(ctx context.Context, path string) (net.Conn, error) {
	_, conn, err := client.exchange(ctx, request{Op: "terminal", Path: path}, true)
	return conn, err
}
