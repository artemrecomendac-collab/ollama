package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ollama/ollama/app/store"
)

func TestFailedStartDoesNotSearchForOtherServers(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("PATH", dir)
	oldPID, oldLog := pidFile, serverLogPath
	pidFile, serverLogPath = filepath.Join(dir, "ollama.pid"), filepath.Join(dir, "server.log")
	defer func() { pidFile, serverLogPath = oldPID, oldLog }()

	// Never enumerate or signal real processes, even if the sweep comes back.
	if err := os.WriteFile(filepath.Join(dir, "pgrep"), []byte("#!/bin/sh\necho called > \"$HOME/searched\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	// Move the failing executable so the next launch ends the restart loop.
	bin := filepath.Join(dir, "ollama")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n/bin/mv \"$0\" \"$HOME/ran\"\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	st := &store.Store{DBPath: filepath.Join(dir, "db.sqlite")}
	defer st.Close()
	s := &Server{store: st, bin: bin}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := s.Run(ctx); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected a retry of the managed server, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ran")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "searched")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("looked for unrelated servers after exit 1: %v", err)
	}
}
