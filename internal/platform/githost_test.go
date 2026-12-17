package platform

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type recordedReq struct {
	Method string
	Path   string
	Query  string
	Header http.Header
	Body   string
}

func TestHostClientGitea(t *testing.T) {
	var mu sync.Mutex
	var reqs []recordedReq
	var hookID = "1"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		reqs = append(reqs, recordedReq{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Clone(), string(body)})
		mu.Unlock()
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/v1/user":
			if r.Header.Get("Authorization") != "token pat123" {
				w.WriteHeader(401)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"login": "alice"})
		case r.Method == "GET" && r.URL.Path == "/api/v1/repos/o/r/hooks":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 1, "config": map[string]any{"url": "http://old/hook/"}}})
		case r.Method == "POST" && r.URL.Path == "/api/v1/repos/o/r/hooks":
			hookID = "2"
			_ = json.NewEncoder(w).Encode(map[string]any{"id": hookID})
		case r.Method == "PATCH" && r.URL.Path == "/api/v1/repos/o/r/hooks/1":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 1})
		case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/api/v1/repos/o/r/hooks/"):
			w.WriteHeader(204)
		case r.Method == "GET" && r.URL.Path == "/api/v1/repos/o/r/contents/gitage.config.json":
			_ = json.NewEncoder(w).Encode(map[string]any{"encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(`{"type":"markdown"}`))})
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	client := NewHostClient("gitea", srv.URL, "token", "", "pat123")
	ctx := context.Background()
	u, err := client.TestConnection(ctx)
	if err != nil || u != "alice" {
		t.Fatalf("test connection: %q %v", u, err)
	}
	hooks, err := client.ListHooks(ctx, "o", "r")
	if err != nil || len(hooks) != 1 || hooks[0].URL != "http://old/hook/" || hooks[0].ID != "1" {
		t.Fatalf("list hooks: %+v %v", hooks, err)
	}
	id, err := client.CreateHook(ctx, "o", "r", "http://new/hook/", "sec", []string{"push", "create"})
	if err != nil || id != "2" {
		t.Fatalf("create hook: %q %v", id, err)
	}
	if err := client.UpdateHook(ctx, "o", "r", "1", "http://new/hook/", "sec2", nil); err != nil {
		t.Fatalf("update hook: %v", err)
	}
	if err := client.DeleteHook(ctx, "o", "r", "2"); err != nil {
		t.Fatalf("delete hook: %v", err)
	}
	// Deleting missing (404) should be treated as success.
	if err := client.DeleteHook(ctx, "o", "r", "999"); err != nil {
		t.Fatalf("delete missing hook should succeed: %v", err)
	}
	data, err := client.GetFile(ctx, "o", "r", "master", "gitage.config.json")
	if err != nil || !strings.Contains(string(data), "markdown") {
		t.Fatalf("get file: %q %v", data, err)
	}
	// Verify hook body.
	foundCreate := false
	for _, r := range reqs {
		if r.Method == "POST" && strings.HasSuffix(r.Path, "/hooks") {
			foundCreate = true
			var body map[string]any
			_ = json.Unmarshal([]byte(r.Body), &body)
			cfg := body["config"].(map[string]any)
			if cfg["secret"] != "sec" || cfg["url"] != "http://new/hook/" || body["type"] != "gitea" {
				t.Fatalf("unexpected gitea hook body: %s", r.Body)
			}
		}
	}
	if !foundCreate {
		t.Fatal("create hook request not recorded")
	}
}

func TestHostClientGitLab(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.EscapedPath() == "/api/v4/user":
			if r.Header.Get("PRIVATE-TOKEN") != "glpat" {
				w.WriteHeader(401)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"username": "bob"})
		case r.Method == "GET" && r.URL.EscapedPath() == "/api/v4/projects/o%2Fr/hooks":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 7, "url": "http://old/hook/"}})
		case r.Method == "POST" && r.URL.EscapedPath() == "/api/v4/projects/o%2Fr/hooks":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["token"] != "sec" || body["push_events"] != true || body["tag_push_events"] != true {
				t.Errorf("unexpected gitlab hook body: %v", body)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 8})
		case r.Method == "PUT" && r.URL.EscapedPath() == "/api/v4/projects/o%2Fr/hooks/8":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 8})
		case r.Method == "GET" && strings.HasPrefix(r.URL.EscapedPath(), "/api/v4/projects/o%2Fr/repository/files/"):
			_, _ = w.Write([]byte(`{"type":"markdown"}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	client := NewHostClient("gitlab", srv.URL, "token", "", "glpat")
	ctx := context.Background()
	u, err := client.TestConnection(ctx)
	if err != nil || u != "bob" {
		t.Fatalf("gitlab connection: %q %v", u, err)
	}
	hooks, err := client.ListHooks(ctx, "o", "r")
	if err != nil || len(hooks) != 1 || hooks[0].ID != "7" {
		t.Fatalf("gitlab list hooks: %+v %v", hooks, err)
	}
	id, err := client.CreateHook(ctx, "o", "r", "http://h/hook/", "sec", nil)
	if err != nil || id != "8" {
		t.Fatalf("gitlab create hook: %q %v", id, err)
	}
	if err := client.UpdateHook(ctx, "o", "r", "8", "http://h/hook/", "sec", nil); err != nil {
		t.Fatalf("gitlab update hook: %v", err)
	}
	data, err := client.GetFile(ctx, "o", "r", "main", "gitage.config.json")
	if err != nil || !strings.Contains(string(data), "markdown") {
		t.Fatalf("gitlab get file: %q %v", data, err)
	}
}

func TestHostClientGitHubAndGogs(t *testing.T) {
	// GitHub
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/user":
			if r.Header.Get("Authorization") != "Bearer ghtok" {
				w.WriteHeader(401)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"login": "carol"})
		case r.Method == "POST" && r.URL.Path == "/repos/o/r/hooks":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["name"] != "web" || body["config"].(map[string]any)["secret"] != "sec" {
				t.Errorf("unexpected github hook body: %v", body)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 11})
		case r.Method == "PATCH" && r.URL.Path == "/repos/o/r/hooks/11":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 11})
		default:
			w.WriteHeader(404)
		}
	}))
	defer gh.Close()
	ghc := NewHostClient("github", gh.URL, "token", "", "ghtok")
	u, err := ghc.TestConnection(context.Background())
	if err != nil || u != "carol" {
		t.Fatalf("github connection: %q %v", u, err)
	}
	id, err := ghc.CreateHook(context.Background(), "o", "r", "http://h/hook/", "sec", nil)
	if err != nil || id != "11" {
		t.Fatalf("github create hook: %q %v", id, err)
	}
	if err := ghc.UpdateHook(context.Background(), "o", "r", "11", "http://h/hook/", "sec", nil); err != nil {
		t.Fatalf("github update hook: %v", err)
	}

	// Gogs with raw file endpoint.
	gogs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/user":
			_ = json.NewEncoder(w).Encode(map[string]any{"username": "dave"})
		case r.URL.Path == "/api/v1/repos/o/r/raw/gitage.config.json":
			_, _ = w.Write([]byte(`{"type":"markdown"}`))
		case r.Method == "GET" && r.URL.Path == "/api/v1/repos/o/r/hooks":
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		case r.Method == "POST" && r.URL.Path == "/api/v1/repos/o/r/hooks":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 3})
		default:
			w.WriteHeader(404)
		}
	}))
	defer gogs.Close()
	gc := NewHostClient("gogs", gogs.URL, "basic", "dave", "pw")
	u, err = gc.TestConnection(context.Background())
	if err != nil || u != "dave" {
		t.Fatalf("gogs connection: %q %v", u, err)
	}
	data, err := gc.GetFile(context.Background(), "o", "r", "master", "gitage.config.json")
	if err != nil || !strings.Contains(string(data), "markdown") {
		t.Fatalf("gogs get file: %q %v", data, err)
	}
	id, err = gc.CreateHook(context.Background(), "o", "r", "http://h/hook/?secret=abc", "sec", nil)
	if err != nil || id != "3" {
		t.Fatalf("gogs create hook: %q %v", id, err)
	}
}

func TestHostClientErrorDoesNotLeakSecret(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		_, _ = w.Write([]byte("bad token supersecret"))
	}))
	defer srv.Close()
	c := NewHostClient("gitea", srv.URL, "token", "", "supersecret")
	_, err := c.TestConnection(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "supersecret") {
		t.Fatalf("secret leaked in error: %v", err)
	}
	if StatusCode(err) != 401 {
		t.Fatalf("expected status 401, got %d", StatusCode(err))
	}
}
