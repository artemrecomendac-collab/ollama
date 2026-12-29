//go:build windows || darwin

package ui

import (
	"errors"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

type testLoginItem struct {
	status LoginStatus
	err    error
}

func (item *testLoginItem) Status() (LoginStatus, error) { return item.status, nil }
func (item *testLoginItem) SetEnabled(enabled bool) error {
	if item.err != nil {
		return item.err
	}
	item.status.Enabled = enabled
	return nil
}

func TestStartAtLogin(t *testing.T) {
	s := newServer(t, filepath.Join(t.TempDir(), "db.sqlite"))
	defer s.Close()
	s.Host.RestartServer = func() { t.Fatal("changing startup restarted the server") }
	if got := handle[any](t, s, "startup.get", nil); got != nil {
		t.Fatalf("without a login item: %v", got)
	}
	item := &testLoginItem{status: LoginStatus{Enabled: true}}
	s.Host.LoginItem = item
	for _, enabled := range []bool{false, true, false} {
		got := handle[LoginStatus](t, s, "startup.set", map[string]bool{"enabled": enabled})
		if got.Enabled != enabled || item.status.Enabled != enabled {
			t.Fatalf("setting startup to %v: got %+v, OS has %+v", enabled, got, item.status)
		}
	}
	o := handle[Ollama](t, s, "ollama.get", nil)
	o.AutoUpdate = !o.AutoUpdate
	handle[Ollama](t, s, "ollama.set", map[string]any{"ollama": o})
	if item.status.Enabled {
		t.Fatal("changing updates re-enabled startup")
	}
	handle[Ollama](t, s, "ollama.reset", nil)
	if !item.status.Enabled {
		t.Fatal("reset didn't restore startup")
	}
	if _, err := s.Handle(t.Context(), "startup.set", []byte(`{}`)); err == nil || !item.status.Enabled {
		t.Fatalf("missing choice: got %+v, err = %v", item.status, err)
	}
	item.err = errors.New("permission denied")
	if _, err := s.Handle(t.Context(), "startup.set", []byte(`{"enabled":false}`)); !errors.Is(err, item.err) {
		t.Fatalf("changing startup: %v", err)
	}
	item.status = LoginStatus{Locked: true}
	if got := handle[LoginStatus](t, s, "startup.get", nil); got != item.status {
		t.Fatalf("disabled outside Ollama: got %+v", got)
	}
}

// TestRestarts checks Ollama starts again only for what it reads as it starts.
func TestRestarts(t *testing.T) {
	ts := httptest.NewServer(&model{})
	defer ts.Close()
	t.Setenv("OLLAMA_HOST", ts.URL)
	s := newServer(t, filepath.Join(t.TempDir(), "db.sqlite"))
	defer s.Close()
	restarts := 0
	s.Host.RestartServer = func() { restarts++ }
	folder := t.TempDir()
	for _, tt := range []struct {
		what   string
		change func(*Ollama)
		want   bool
	}{
		{"nothing", func(*Ollama) {}, false},
		{"updates", func(o *Ollama) { o.AutoUpdate = !o.AutoUpdate }, false},
		{"the context window", func(o *Ollama) { o.ContextLength = 8192 }, true},
		{"where models are", func(o *Ollama) { o.Models = folder }, true},
		{"nothing since", func(*Ollama) {}, false},
		{"back to the usual place", func(o *Ollama) { o.Models = "" }, true},
	} {
		o, err := s.ollama(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		tt.change(&o)
		was := restarts
		handle[any](t, s, "ollama.set", map[string]any{"ollama": o})
		if (restarts > was) != tt.want {
			t.Errorf("changing %s: %d restarts", tt.what, restarts-was)
		}
	}

	// The usual place follows OLLAMA_MODELS, whatever else is saved.
	handle[any](t, s, "prefs.set", map[string]any{"prefs": map[string]bool{"developer": true}})
	t.Setenv("OLLAMA_MODELS", folder)
	if o, err := s.ollama(t.Context()); err != nil || o.Models != folder || !o.ModelsDefault {
		t.Errorf("with OLLAMA_MODELS, models are in %q, %v", o.Models, err)
	}
}
