package terminal

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/AnisShreyan/OppsAi/internal/agent"
	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"
)

type Handler struct {
	client *agent.Client
	origin string
	valid  func(*http.Request) bool
	audit  func(*http.Request, string, string, string)
}

func New(client *agent.Client, origin string, valid func(*http.Request) bool, audit func(*http.Request, string, string, string)) *Handler {
	return &Handler{client: client, origin: origin, valid: valid, audit: audit}
}

func (h *Handler) Routes(router chi.Router) {
	router.Get("/terminal/ws", h.connect)
}

func (h *Handler) connect(w http.ResponseWriter, r *http.Request) {
	if h.origin == "" || r.Header.Get("Origin") != h.origin {
		writeError(w, http.StatusForbidden, "terminal requires a same-origin connection")
		return
	}
	path := r.URL.Query().Get("path")
	if path == "" {
		path = "."
	}
	if !agent.ValidTerminalPath(path) {
		writeError(w, http.StatusBadRequest, "invalid project path")
		return
	}
	origin, err := url.Parse(h.origin)
	if err != nil || origin.Host == "" {
		writeError(w, http.StatusForbidden, "terminal origin is invalid")
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: []string{origin.Host}})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(agent.MaxFrame)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	pty, err := h.client.Terminal(ctx, path)
	if err != nil {
		if errors.Is(err, agent.ErrForbidden) {
			h.record(r, path, "forbidden")
			_ = conn.Close(websocket.StatusPolicyViolation, "project path is invalid or protected")
			return
		}
		h.record(r, path, "unavailable")
		_ = conn.Close(websocket.StatusTryAgainLater, "Linux terminal is unavailable")
		return
	}
	defer pty.Close()
	stop := context.AfterFunc(ctx, func() { _ = pty.Close() })
	defer stop()
	h.record(r, path, "opened")
	defer h.record(r, path, "closed")

	go func() {
		defer cancel()
		for {
			kind, body, err := conn.Read(ctx)
			if err != nil {
				return
			}
			switch kind {
			case websocket.MessageBinary:
				err = pty.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if err == nil {
					err = agent.WriteFrame(pty, agent.FrameInput, body)
				}
			case websocket.MessageText:
				dimensions, ok := resize(body)
				if !ok {
					return
				}
				err = pty.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if err == nil {
					err = agent.WriteFrame(pty, agent.FrameResize, dimensions)
				}
			}
			if err != nil {
				return
			}
		}
	}()

	if h.valid != nil {
		go func() {
			ticker := time.NewTicker(10 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if !h.valid(r) {
						cancel()
						return
					}
				}
			}
		}()
	}

	for {
		kind, body, err := agent.ReadFrame(pty)
		if err != nil || kind != agent.FrameOutput {
			break
		}
		writeCtx, stopWrite := context.WithTimeout(ctx, 10*time.Second)
		err = conn.Write(writeCtx, websocket.MessageBinary, body)
		stopWrite()
		if err != nil {
			break
		}
	}
	_ = conn.Close(websocket.StatusNormalClosure, "terminal closed")
}

func (h *Handler) record(r *http.Request, path, outcome string) {
	if h.audit != nil {
		h.audit(r, "terminal.session", path, outcome)
	}
}

func resize(body []byte) ([]byte, bool) {
	if len(body) > 256 {
		return nil, false
	}
	var control struct {
		Type string `json:"type"`
		Rows uint16 `json:"rows"`
		Cols uint16 `json:"cols"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&control) != nil || decoder.Decode(new(any)) != io.EOF || control.Type != "resize" ||
		control.Rows < 1 || control.Rows > 1000 || control.Cols < 1 || control.Cols > 1000 {
		return nil, false
	}
	data := binary.BigEndian.AppendUint16(nil, control.Rows)
	return binary.BigEndian.AppendUint16(data, control.Cols), true
}

func writeError(w http.ResponseWriter, status int, description string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": description})
}
