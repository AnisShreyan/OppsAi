package server

import (
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

type SocketFamily string

const (
	IPv4      SocketFamily = "ipv4"
	IPv6      SocketFamily = "ipv6"
	DualStack SocketFamily = "dualStack"
)

type ListeningSocket struct {
	Family  SocketFamily `json:"family"`
	Address netip.Addr   `json:"address"`
	Port    uint16       `json:"port"`
}

func ListeningSockets(ctx context.Context) ([]ListeningSocket, error) {
	ctx, cancel := context.WithTimeout(ctx, localInventoryTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var sockets []ListeningSocket
	var err error
	switch runtime.GOOS {
	case "linux":
		sockets, err = readProcListeners(ctx, "/proc/net/tcp", IPv4)
		if err == nil {
			var ipv6 []ListeningSocket
			ipv6, err = readProcListeners(ctx, "/proc/net/tcp6", IPv6)
			if errors.Is(err, fs.ErrNotExist) {
				err = nil // The kernel can run without IPv6 support.
			}
			sockets = append(sockets, ipv6...)
		}
	case "darwin":
		var output []byte
		output, err = runInventoryCommand(ctx, "/usr/sbin/netstat", "-anW", "-p", "tcp")
		if err == nil {
			sockets, err = parseNetstatListeners(ctx, string(output))
		}
	default:
		return nil, errors.New("listening socket inventory is unsupported on this platform")
	}
	if err != nil {
		return nil, err
	}
	slices.SortFunc(sockets, func(a, b ListeningSocket) int {
		if order := cmp.Compare(a.Port, b.Port); order != 0 {
			return order
		}
		if order := cmp.Compare(a.Family, b.Family); order != 0 {
			return order
		}
		return a.Address.Compare(b.Address)
	})
	return sockets, nil
}

func readProcListeners(ctx context.Context, path string, family SocketFamily) ([]ListeningSocket, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	table, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer table.Close()
	data, err := readInventoryOutput(table)
	if err != nil {
		return nil, err
	}
	return parseProcListeners(ctx, string(data), family)
}

func parseProcListeners(ctx context.Context, data string, family SocketFamily) ([]ListeningSocket, error) {
	listeners := make([]ListeningSocket, 0)
	for line := range strings.SplitSeq(data, "\n") {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fields := strings.Fields(line)
		if len(fields) < 4 || fields[3] != "0A" {
			continue
		}
		addr, port, err := decodeProcEndpoint(fields[1], family)
		if err != nil {
			return nil, fmt.Errorf("parse TCP listener: %w", err)
		}
		listeners = append(listeners, ListeningSocket{Family: family, Address: addr, Port: port})
	}
	return listeners, nil
}

func decodeProcEndpoint(endpoint string, family SocketFamily) (netip.Addr, uint16, error) {
	address, portText, _ := strings.Cut(endpoint, ":")
	port, err := strconv.ParseUint(portText, 16, 16)
	size := 4
	if family == IPv6 {
		size = 16
	}
	if err != nil || port == 0 || len(address) != size*2 {
		return netip.Addr{}, 0, errors.New("invalid address or port in kernel socket table")
	}

	var bytes [16]byte
	for i := 0; i < size; i += 4 {
		// procfs prints each 32-bit address word in native byte order.
		word, err := strconv.ParseUint(address[2*i:2*i+8], 16, 32)
		if err != nil {
			return netip.Addr{}, 0, errors.New("invalid address word in kernel socket table")
		}
		binary.NativeEndian.PutUint32(bytes[i:i+4], uint32(word))
	}
	addr, _ := netip.AddrFromSlice(bytes[:size])
	return addr, uint16(port), nil
}

func parseNetstatListeners(ctx context.Context, data string) ([]ListeningSocket, error) {
	listeners := make([]ListeningSocket, 0)
	for line := range strings.SplitSeq(data, "\n") {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fields := strings.Fields(line)
		if len(fields) < 6 || fields[5] != "LISTEN" {
			continue
		}
		var family SocketFamily
		switch fields[0] {
		case "tcp4":
			family = IPv4
		case "tcp6":
			family = IPv6
		case "tcp46":
			family = DualStack
		default:
			continue
		}
		endpoint := fields[3]
		dot := strings.LastIndexByte(endpoint, '.')
		if dot < 0 {
			return nil, errors.New("invalid local endpoint in netstat output")
		}
		host := endpoint[:dot]
		if host == "*" {
			host = "::"
			if family == IPv4 {
				host = "0.0.0.0"
			}
		}
		addr, err := netip.ParseAddr(host)
		port, portErr := strconv.ParseUint(endpoint[dot+1:], 10, 16)
		if err != nil || portErr != nil || port == 0 {
			return nil, errors.New("invalid address or port in netstat output")
		}
		listeners = append(listeners, ListeningSocket{Family: family, Address: addr, Port: uint16(port)})
	}
	return listeners, nil
}
