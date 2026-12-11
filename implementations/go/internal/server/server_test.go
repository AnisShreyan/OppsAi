package server

import (
	"context"
	"math"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func TestInspectLoadAveragesAndNetworkInterfaces(t *testing.T) {
	info := Inspect(t.Context(), t.TempDir())
	if info.LoadAverages == nil {
		t.Fatal("expected a load average sample on the local host")
	}
	for _, value := range []float64{info.LoadAverages.OneMinute, info.LoadAverages.FiveMinutes, info.LoadAverages.FifteenMinutes} {
		if !validLoad(value) {
			t.Fatalf("invalid load average %v", value)
		}
	}

	foundLoopbackAddress := false
	lastIndex := 0
	for _, iface := range info.NetworkInterfaces {
		if iface.Index <= lastIndex || iface.Name == "" || iface.MTU < 0 {
			t.Fatalf("invalid or unsorted network interface: %+v", iface)
		}
		lastIndex = iface.Index
		if !slices.IsSorted(iface.Addresses) {
			t.Fatalf("addresses for %s are unsorted", iface.Name)
		}
		if iface.Loopback {
			for _, address := range iface.Addresses {
				ip, _, _ := strings.Cut(address, "/")
				if parsed, err := netip.ParseAddr(ip); err == nil && parsed.IsLoopback() {
					foundLoopbackAddress = true
				}
			}
		}
	}
	if !foundLoopbackAddress {
		t.Fatal("expected an assigned loopback address")
	}
}

func TestInspectOmitsNewReadingsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	info := Inspect(ctx, t.TempDir())
	if info.LoadAverages != nil || info.NetworkInterfaces != nil {
		t.Fatal("canceled snapshot reported load or network information")
	}
}

func TestValidLoad(t *testing.T) {
	if !validLoad(0) || !validLoad(1.25) {
		t.Fatal("finite nonnegative values should be valid")
	}
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -1} {
		if validLoad(value) {
			t.Fatalf("invalid load %v should be unavailable", value)
		}
	}
}
