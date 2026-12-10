package app

import (
	"net"
	"testing"
)

func TestLoopbackOrigins(t *testing.T) {
	origins := loopbackOrigins(7420)
	want := []string{"http://127.0.0.1:7420", "http://localhost:7420"}
	if len(origins) != len(want) {
		t.Fatalf("origins = %v, want %v", origins, want)
	}
	for index := range want {
		if origins[index] != want[index] {
			t.Errorf("origin[%d] = %q, want %q", index, origins[index], want[index])
		}
	}
}

func TestIsWildcard(t *testing.T) {
	loopback, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen loopback: %v", err)
	}
	defer func() {
		if err := loopback.Close(); err != nil {
			t.Errorf("close loopback: %v", err)
		}
	}()
	if isWildcard(loopback) {
		t.Error("loopback listener reported as wildcard")
	}

	for _, address := range []string{"0.0.0.0:0", ":0"} {
		listener, err := net.Listen("tcp", address)
		if err != nil {
			t.Logf("listen %q: %v (skipped)", address, err)
			continue
		}
		if !isWildcard(listener) {
			t.Errorf("listener on %q not reported as wildcard", address)
		}
		if err := listener.Close(); err != nil {
			t.Errorf("close %q: %v", address, err)
		}
	}
}
