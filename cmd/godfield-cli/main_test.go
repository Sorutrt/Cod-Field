package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestParseKV(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   []string
		want    map[string]string
		wantErr bool
	}{
		{
			name:  "valid pairs",
			input: []string{"a=1", "b=2"},
			want:  map[string]string{"a": "1", "b": "2"},
		},
		{
			name:    "invalid pair",
			input:   []string{"a=1", "broken"},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := parseKV(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("parseKV() error = %v", err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("parseKV() map len = %d, want %d", len(got), len(tc.want))
			}
			for k, v := range tc.want {
				if got[k] != v {
					t.Fatalf("parseKV()[%q] = %q, want %q", k, got[k], v)
				}
			}
		})
	}
}

func TestClientFlowAndPaths(t *testing.T) {
	t.Parallel()

	handler := http.NewServeMux()
	handler.HandleFunc("/rooms", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s, want POST", r.Method)
		}
		respondJSON(t, w, map[string]any{"session_id": "s1"})
	})
	handler.HandleFunc("/rooms/s1/players", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s, want POST", r.Method)
		}
		respondJSON(t, w, map[string]any{"player_id": "p1"})
	})
	handler.HandleFunc("/rooms/s1", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Fatalf("method = %s, want GET", r.Method)
		}
		if got := r.URL.Query().Get("player_id"); got != "p1" {
			t.Fatalf("player_id query = %q, want p1", got)
		}
		respondJSON(t, w, map[string]any{"turn": float64(3)})
	})
	handler.HandleFunc("/rooms/s1/commands", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s, want POST", r.Method)
		}
		respondJSON(t, w, map[string]any{"ok": true})
	})

	srv := httptest.NewServer(handler)
	defer srv.Close()

	c := newClient(srv.URL, 2*time.Second, endpointConfig{
		createPath: "/rooms",
		joinPath:   "/rooms/{session_id}/players",
		statePath:  "/rooms/{session_id}",
		actionPath: "/rooms/{session_id}/commands",
	})

	created, err := c.createSession("Alice")
	if err != nil {
		t.Fatalf("createSession() error = %v", err)
	}
	if created["session_id"] != "s1" {
		t.Fatalf("session_id = %v, want s1", created["session_id"])
	}

	joined, err := c.joinSession("s1", "Bob")
	if err != nil {
		t.Fatalf("joinSession() error = %v", err)
	}
	if joined["player_id"] != "p1" {
		t.Fatalf("player_id = %v, want p1", joined["player_id"])
	}

	state, err := c.getState("s1", "p1")
	if err != nil {
		t.Fatalf("getState() error = %v", err)
	}
	if state["turn"] != float64(3) {
		t.Fatalf("turn = %v, want 3", state["turn"])
	}

	acted, err := c.submitAction("s1", "p1", "attack", map[string]string{"target": "p2"})
	if err != nil {
		t.Fatalf("submitAction() error = %v", err)
	}
	if acted["ok"] != true {
		t.Fatalf("ok = %v, want true", acted["ok"])
	}
}

func TestRequestJSONHTTPError(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusBadRequest)
	}))
	defer srv.Close()

	c := newClient(srv.URL, 2*time.Second, endpointConfig{createPath: "/sessions"})
	_, err := c.requestJSON(http.MethodGet, "/sessions", nil)
	if err == nil {
		t.Fatalf("expected error, got nil")
	}
}

func respondJSON(t *testing.T, w http.ResponseWriter, data map[string]any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(data); err != nil {
		t.Fatalf("encode response: %v", err)
	}
}

func Example_parseKV() {
	vals, _ := parseKV([]string{"target=p2", "card_id=c7"})
	fmt.Println(vals["target"], vals["card_id"])
	// Output: p2 c7
}
