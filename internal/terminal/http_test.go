package terminal

import (
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResizeValidation(t *testing.T) {
	data, ok := resize([]byte(`{"type":"resize","rows":35,"cols":92}`))
	if !ok || binary.BigEndian.Uint16(data) != 35 || binary.BigEndian.Uint16(data[2:]) != 92 {
		t.Fatalf("valid resize decoded to %v, %t", data, ok)
	}
	for _, body := range []string{
		`{"type":"resize","rows":0,"cols":92}`,
		`{"type":"resize","rows":5,"cols":2000}`,
		`{"type":"resize","rows":5,"cols":10,"unknown":true}`,
		`{"type":"resize","rows":5,"cols":10}{}`,
		`{"type":"input","rows":5,"cols":10}`,
	} {
		if _, ok := resize([]byte(body)); ok {
			t.Errorf("invalid resize was accepted: %s", body)
		}
	}
}

func TestTerminalRejectsCrossOriginBeforeUpgrade(t *testing.T) {
	h := New(nil, "https://panel.example", nil, nil)
	request := httptest.NewRequest(http.MethodGet, "https://panel.example/api/terminal/ws", nil)
	request.Header.Set("Origin", "https://foreign.example")
	response := httptest.NewRecorder()
	h.connect(response, request)
	if response.Code != http.StatusForbidden {
		t.Errorf("foreign browser origin got HTTP %d", response.Code)
	}
}
