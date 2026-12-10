// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// fakeHome answers like plex.tv's Home endpoints (as probed 2026-12-09).
func fakeHome(t *testing.T) (*Client, map[int]*HomeUser, map[int]string) {
	var mu sync.Mutex
	users := map[int]*HomeUser{1: {ID: 1, UUID: "admin", Title: "owner", Admin: true}}
	pins := map[int]string{}
	next := 100
	c := fakeClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		q := r.URL.Query()
		p := r.URL.Path
		switch {
		case r.Method == "GET" && p == "/api/v2/home/users":
			list := []*HomeUser{}
			for id := 1; id <= next; id++ {
				if u, ok := users[id]; ok {
					list = append(list, u)
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"users": list})
		case r.Method == "POST" && p == "/api/v2/home/users/restricted":
			if q.Get("friendlyName") == "" {
				w.WriteHeader(400)
				return
			}
			next++
			u := &HomeUser{ID: next, UUID: "u" + strconv.Itoa(next), Title: q.Get("friendlyName"), Restricted: true}
			users[next] = u
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(u)
		case r.Method == "POST" && p == "/api/v2/home/users/restricted/profile":
			var in struct {
				UserID             int    `json:"userId"`
				RestrictionProfile string `json:"restrictionProfile"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			u, ok := users[in.UserID]
			if !ok {
				w.WriteHeader(404)
				return
			}
			if in.RestrictionProfile != "" && !strings.Contains("little_kid older_kid teen", in.RestrictionProfile) {
				w.WriteHeader(400)
				return
			}
			u.RestrictionProfile = in.RestrictionProfile
			w.WriteHeader(204)
		case r.Method == "POST" && strings.HasPrefix(p, "/api/v2/home/users/restricted/"):
			id, _ := strconv.Atoi(strings.TrimPrefix(p, "/api/v2/home/users/restricted/"))
			u, ok := users[id]
			if !ok {
				w.WriteHeader(404)
				return
			}
			if n := q.Get("friendlyName"); n != "" {
				u.Title = n
			}
			if pin := q.Get("pin"); pin != "" {
				if len(pin) != 4 {
					w.WriteHeader(400)
					return
				}
				pins[id], u.Protected = pin, true
			}
			if q.Get("removePin") == "1" {
				delete(pins, id)
				u.Protected = false
			}
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(u)
		case r.Method == "DELETE" && strings.HasPrefix(p, "/api/home/users/"):
			id, _ := strconv.Atoi(strings.TrimPrefix(p, "/api/home/users/"))
			if _, ok := users[id]; !ok {
				w.WriteHeader(404)
				return
			}
			delete(users, id)
		default:
			w.WriteHeader(404)
		}
	}))
	return c, users, pins
}

func TestManagedUserFake(t *testing.T) {
	c, users, pins := fakeHome(t)
	ctx := context.Background()
	u, err := c.CreateManagedUser(ctx, "Kid")
	if err != nil || u.Title != "Kid" || !u.Restricted {
		t.Fatalf("create: %+v %v", u, err)
	}
	if err := c.SetRestrictionProfile(ctx, u.ID, "teen"); err != nil {
		t.Fatal(err)
	}
	if err := c.SetManagedUserPin(ctx, u.ID, "1234"); err != nil {
		t.Fatal(err)
	}
	if err := c.RenameManagedUser(ctx, u.ID, "Kiddo"); err != nil {
		t.Fatal(err)
	}
	got, err := c.ManagedUser(ctx, u.ID)
	if err != nil || got.Title != "Kiddo" || got.RestrictionProfile != "teen" || !got.Protected || pins[u.ID] != "1234" {
		t.Fatalf("after edits: %+v %v pin=%q", got, err, pins[u.ID])
	}
	// Clearing: no profile and no PIN.
	if err := c.SetRestrictionProfile(ctx, u.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := c.SetManagedUserPin(ctx, u.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got := users[u.ID]; got.RestrictionProfile != "" || got.Protected {
		t.Fatalf("after clearing: %+v", got)
	}
	// The admin is a Home member but not a managed user.
	if _, err := c.ManagedUser(ctx, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("admin as managed user: %v", err)
	}
	if err := c.DeleteManagedUser(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteManagedUser(ctx, u.ID); err != nil {
		t.Fatalf("second delete should be a no-op: %v", err)
	}
	if _, err := c.ManagedUser(ctx, u.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}

// Live: runs only with PLEX_HOME_TEST=1 and PLEX_HOME_TOKEN set to a
// THROWAWAY plex.tv account's token. It creates a Plex Home there.
func TestManagedUserLive(t *testing.T) {
	tok := os.Getenv("PLEX_HOME_TOKEN")
	if os.Getenv("PLEX_HOME_TEST") != "1" || tok == "" {
		t.Skip("set PLEX_HOME_TEST=1 and PLEX_HOME_TOKEN (a throwaway account) to run")
	}
	c := New("http://unused.invalid", tok, "test")
	ctx := context.Background()
	u, err := c.CreateManagedUser(ctx, "tf-test kid")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.DeleteManagedUser(ctx, u.ID) }()
	for _, step := range []func() error{
		func() error { return c.SetRestrictionProfile(ctx, u.ID, "older_kid") },
		func() error { return c.SetManagedUserPin(ctx, u.ID, "4321") },
		func() error { return c.RenameManagedUser(ctx, u.ID, "tf-test renamed") },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	got, err := c.ManagedUser(ctx, u.ID)
	if err != nil || got.Title != "tf-test renamed" || got.RestrictionProfile != "older_kid" || !got.Protected {
		t.Fatalf("got %+v, %v", got, err)
	}
	if err := c.SetRestrictionProfile(ctx, u.ID, "bogus"); err == nil {
		t.Fatal("bogus profile accepted")
	}
}

// fakeSwitch answers the calls AsManagedUser makes. Kid 7 has a share on
// server "m1"; kid 8 has none.
func fakeSwitch(t *testing.T) (*Client, *int) {
	switches := 0
	c := fakeClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := r.Header.Get("X-Plex-Token")
		switch p := r.URL.Path; {
		case p == "/api/v2/home/users":
			_ = json.NewEncoder(w).Encode(map[string]any{"users": []HomeUser{
				{ID: 1, UUID: "admin", Admin: true}, {ID: 7, UUID: "k7", Restricted: true}, {ID: 8, UUID: "k8", Restricted: true},
			}})
		case r.Method == "POST" && strings.HasPrefix(p, "/api/v2/home/users/") && strings.HasSuffix(p, "/switch"):
			if tok != "test-token" {
				w.WriteHeader(401)
				return
			}
			switches++
			uuid := strings.Split(p, "/")[5] // /api/v2/home/users/{uuid}/switch
			_ = json.NewEncoder(w).Encode(map[string]string{"authToken": "tv-" + uuid})
		case p == "/api/v2/resources":
			res := []map[string]string{{"clientIdentifier": "other", "accessToken": "nope"}}
			if tok == "tv-k7" {
				res = append(res, map[string]string{"clientIdentifier": "m1", "accessToken": "srv-k7"})
			}
			_ = json.NewEncoder(w).Encode(res)
		case p == "/":
			_ = json.NewEncoder(w).Encode(map[string]any{"MediaContainer": Server{MachineIdentifier: "m1"}})
		case p == "/whoami":
			_, _ = w.Write([]byte(`"` + tok + `"`))
		default:
			w.WriteHeader(404)
		}
	}))
	return c, &switches
}

func TestAsManagedUser(t *testing.T) {
	c, switches := fakeSwitch(t)
	ctx := context.Background()
	kc, err := c.AsManagedUser(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	var who string
	if err := kc.get(ctx, "/whoami", &who); err != nil || who != "srv-k7" {
		t.Fatalf("kid's client sent token %q (%v), want the server token srv-k7", who, err)
	}
	if again, _ := c.AsManagedUser(ctx, 7); again != kc || *switches != 1 {
		t.Fatalf("second call should reuse the client: same=%v switches=%d", again == kc, *switches)
	}
	if c.Token != "test-token" {
		t.Fatalf("owner's client changed token: %q", c.Token)
	}
	if _, err := c.AsManagedUser(ctx, 8); !errors.Is(err, ErrNoAccess) {
		t.Fatalf("kid with no share: %v, want ErrNoAccess", err)
	}
	if _, err := c.AsManagedUser(ctx, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the admin isn't a managed user: %v, want ErrNotFound", err)
	}
	if _, err := c.AsManagedUser(ctx, 99); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no such user: %v, want ErrNotFound", err)
	}
}
