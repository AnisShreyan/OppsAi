package server

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"
)

func TestParseProcListeners(t *testing.T) {
	for _, tc := range []struct {
		name   string
		family SocketFamily
		table  string
		want   []ListeningSocket
	}{
		{
			name: "IPv4", family: IPv4,
			table: `sl local_address rem_address st
0: 0100007F:1F90 00000000:0000 0A
1: 00000000:01BB 00000000:0000 0A
2: 0100007F:1F90 0100007F:DFFA 01`,
			want: []ListeningSocket{
				{Family: IPv4, Address: netip.MustParseAddr("127.0.0.1"), Port: 8080},
				{Family: IPv4, Address: netip.IPv4Unspecified(), Port: 443},
			},
		},
		{
			name: "IPv6", family: IPv6,
			table: `0: 00000000000000000000000001000000:01BB 00000000000000000000000000000000:0000 0A
1: B80D0120000000000000000034120000:1F90 00000000000000000000000000000000:0000 0A`,
			want: []ListeningSocket{
				{Family: IPv6, Address: netip.IPv6Loopback(), Port: 443},
				{Family: IPv6, Address: netip.MustParseAddr("2001:db8::1234"), Port: 8080},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseProcListeners(t.Context(), tc.table, tc.family)
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

func TestParseNetstatListeners(t *testing.T) {
	const table = `Active Internet connections (including servers)
Proto Recv-Q Send-Q Local Address Foreign Address (state)
tcp4 0 0 127.0.0.1.8080 *.* LISTEN
tcp6 0 0 fe80::1%en0.443 *.* LISTEN
tcp46 0 0 *.8443 *.* LISTEN
tcp6 0 0 ::1.8080 ::1.52141 ESTABLISHED
udp4 0 0 *.5353 *.*`
	want := []ListeningSocket{
		{Family: IPv4, Address: netip.MustParseAddr("127.0.0.1"), Port: 8080},
		{Family: IPv6, Address: netip.MustParseAddr("fe80::1%en0"), Port: 443},
		{Family: DualStack, Address: netip.IPv6Unspecified(), Port: 8443},
	}
	got, err := parseNetstatListeners(t.Context(), table)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %v, %v; want %v", got, err, want)
	}
}

func TestListenerSnapshotErrors(t *testing.T) {
	if _, err := parseProcListeners(t.Context(), "1: not-a-socket 00000000:0000 0A", IPv4); err == nil {
		t.Fatal("invalid kernel listener accepted")
	}
	if _, err := parseNetstatListeners(t.Context(), "tcp4 0 0 *.65536 *.* LISTEN"); err == nil {
		t.Fatal("invalid netstat listener accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := ListeningSockets(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled inventory returned %v", err)
	}
}
