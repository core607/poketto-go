package main

import (
	"strings"
	"testing"
)

func TestRejectsNonLoopbackBeforeOpeningStorage(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	for _, addr := range []string{"0.0.0.0:8787", "[::]:8787", ":8787", "example.org:80", "missing-port"} {
		t.Setenv("POKETTO_ADDR", addr)
		if err := run(); err == nil || !strings.Contains(err.Error(), "POKETTO_ADDR") {
			t.Errorf("run(%q) = %v, want a loopback configuration error", addr, err)
		}
	}
	for _, addr := range []string{"", "127.0.0.1:8787", "[::1]:8787"} {
		t.Setenv("POKETTO_ADDR", addr)
		if err := run(); err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
			t.Errorf("run(%q) = %v, want a missing database error", addr, err)
		}
	}
}
