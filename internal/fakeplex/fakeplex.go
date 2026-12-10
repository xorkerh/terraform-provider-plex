// SPDX-License-Identifier: MPL-2.0

// Package fakeplex is a tiny in-memory Plex Media Server for tests. It knows
// just enough (server identity, libraries and their settings) for the
// provider's library resource and data sources to run plan, apply, import
// and destroy with no real Plex. It answers the way the real server does,
// including the quirks noted in contributing/plex-api.md: locations come
// back sorted, and setting values come back typed.
//
// Start one with New(t); point the provider at Server.URL with any token.
package fakeplex

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Token is the only token the fake accepts.
const Token = "fake-token"

type library struct {
	Key, Title, Type, Agent, Scanner, Language, UUID string
	Locations                                        []string
	Prefs                                            map[string]any
}

// Server is a running fake. Lock Mu to read or change Libraries directly,
// e.g. to simulate a change made in the Plex web app.
type Server struct {
	URL       string
	Mu        sync.Mutex
	Libraries map[string]*library
	nextKey   int
}

// pref is one entry in a library's settings list; values are typed.
type pref struct {
	ID, Type, Enum string
	Default        any
}

var libraryPrefs = []pref{
	{ID: "hidden", Type: "int", Enum: "0:Include in home screen and global search|1:Exclude from home screen|2:Exclude from home screen and global search", Default: 0.0},
	{ID: "enableCinemaTrailers", Type: "bool", Default: true},
	{ID: "collectionMode", Type: "int", Enum: "0:Show|1:Hide items in collections|2:Hide collections", Default: 0.0},
}

// New starts a fake server that stops when the test ends.
func New(t testing.TB) *Server {
	s := &Server{Libraries: map[string]*library{}, nextKey: 1}
	srv := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(srv.Close)
	s.URL = srv.URL
	return s
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Plex-Token") != Token {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	s.Mu.Lock()
	defer s.Mu.Unlock()
	q := r.URL.Query()
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case r.URL.Path == "/" && r.Method == "GET":
		writeJSON(w, map[string]any{"MediaContainer": map[string]any{
			"friendlyName": "Fake Plex", "machineIdentifier": "fake0000machine",
			"version": "1.0.0-fake", "platform": "Linux", "platformVersion": "test",
		}})
	case r.URL.Path == "/library/sections" && r.Method == "GET":
		var dirs []any
		for _, k := range s.sortedKeys() {
			dirs = append(dirs, s.Libraries[k].json())
		}
		writeJSON(w, map[string]any{"MediaContainer": map[string]any{"size": len(dirs), "Directory": dirs}})
	case r.URL.Path == "/library/sections" && r.Method == "POST":
		if q.Get("name") == "" || q.Get("type") == "" || q.Get("agent") == "" || len(q["location"]) == 0 {
			http.Error(w, "missing parameter", http.StatusBadRequest)
			return
		}
		key := strconv.Itoa(s.nextKey)
		s.nextKey++
		l := &library{Key: key, Title: q.Get("name"), Type: q.Get("type"), Agent: q.Get("agent"),
			Scanner: q.Get("scanner"), Language: q.Get("language"),
			UUID: fmt.Sprintf("00000000-0000-0000-0000-%012d", s.nextKey), Prefs: map[string]any{}}
		l.setLocations(q["location"])
		s.Libraries[key] = l
		writeJSON(w, map[string]any{"MediaContainer": map[string]any{"size": 1, "Directory": []any{l.json()}}})
	case len(parts) >= 3 && parts[0] == "library" && parts[1] == "sections":
		l, ok := s.Libraries[parts[2]]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch {
		case len(parts) == 3 && r.Method == "PUT":
			if q.Get("agent") == "" { // the real server refuses an update without it
				http.Error(w, "agent required", http.StatusBadRequest)
				return
			}
			if v := q.Get("name"); v != "" {
				l.Title = v
			}
			l.Agent = q.Get("agent")
			if v := q.Get("language"); v != "" {
				l.Language = v
			}
			if len(q["location"]) > 0 {
				l.setLocations(q["location"])
			}
		case len(parts) == 3 && r.Method == "DELETE":
			delete(s.Libraries, l.Key)
		case len(parts) == 4 && parts[3] == "prefs" && r.Method == "GET":
			var settings []any
			for _, p := range libraryPrefs {
				v, set := l.Prefs[p.ID]
				if !set {
					v = p.Default
				}
				settings = append(settings, map[string]any{"id": p.ID, "type": p.Type, "value": v,
					"default": p.Default, "enumValues": p.Enum, "label": p.ID})
			}
			writeJSON(w, map[string]any{"MediaContainer": map[string]any{"Setting": settings}})
		case len(parts) == 4 && parts[3] == "prefs" && r.Method == "PUT":
			for _, p := range libraryPrefs {
				raw := q.Get(p.ID)
				if raw == "" {
					continue
				}
				switch p.Type {
				case "bool":
					l.Prefs[p.ID] = raw == "1" || raw == "true"
				case "int":
					n, err := strconv.Atoi(raw)
					if err != nil {
						http.Error(w, "bad value", http.StatusBadRequest)
						return
					}
					l.Prefs[p.ID] = float64(n)
				}
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (l *library) setLocations(locs []string) {
	l.Locations = slices.Clone(locs)
	slices.Sort(l.Locations) // Plex lists folders sorted, not as sent
}

func (l *library) json() map[string]any {
	var locs []any
	for i, p := range l.Locations {
		locs = append(locs, map[string]any{"id": i + 1, "path": p})
	}
	return map[string]any{"key": l.Key, "title": l.Title, "type": l.Type, "agent": l.Agent,
		"scanner": l.Scanner, "language": l.Language, "uuid": l.UUID, "Location": locs}
}

func (s *Server) sortedKeys() []string {
	var keys []string
	for k := range s.Libraries {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int { x, _ := strconv.Atoi(a); y, _ := strconv.Atoi(b); return x - y })
	return keys
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
