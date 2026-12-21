package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gitage/internal/model"
	"gitage/internal/platform"
)

func TestPlatformServiceCredentialReposAndBranches(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	actor := createTestAdmin(t, st, cfg)
	ps := NewPlatformService(st, cfg, box, testLogger())
	secret := "pat-super-secret"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token "+secret {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/v1/user/repos":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"full_name": "o/r", "name": "r", "owner": map[string]any{"login": "o"},
					"default_branch": "master", "description": "demo", "private": false,
					"html_url": "https://git.local/o/r",
				},
				{
					"full_name": "bad owner/r", "name": "r",
				},
			})
		case "/api/v1/repos/o/r/branches":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"name": "dev"}, {"name": "master"}})
		case "/api/v1/repos/o/r":
			_ = json.NewEncoder(w).Encode(map[string]any{"default_branch": "master"})
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	cred, err := ps.CreateCredential(actor, "127.0.0.1", CredentialInput{
		Platform: model.PlatformGitea, BaseURL: srv.URL, AuthType: model.AuthToken, Name: "fake", Secret: secret,
	})
	if err != nil {
		t.Fatalf("create credential: %v", err)
	}
	repos, truncated, err := ps.ListCredentialRepos(actor, cred.ID)
	if err != nil || truncated {
		t.Fatalf("ListCredentialRepos: %+v truncated=%v err=%v", repos, truncated, err)
	}
	if len(repos) != 1 {
		t.Fatalf("repo count = %d, want 1 (invalid filtered): %+v", len(repos), repos)
	}
	r := repos[0]
	if r.Owner != "o" || r.Repo != "r" || r.FullName != "o/r" || r.DefaultBranch != "master" || r.Description != "demo" || r.Private || r.WebURL != "https://git.local/o/r" {
		t.Fatalf("repo fields wrong: %+v", r)
	}
	branches, truncated, err := ps.ListCredentialBranches(actor, cred.ID, "o", "r")
	if err != nil || truncated {
		t.Fatalf("ListCredentialBranches: %+v truncated=%v err=%v", branches, truncated, err)
	}
	if len(branches) != 2 {
		t.Fatalf("branch count = %d, want 2: %+v", len(branches), branches)
	}
	for _, b := range branches {
		wantDefault := b.Name == "master"
		if b.Default != wantDefault {
			t.Errorf("branch %q default=%v, want %v", b.Name, b.Default, wantDefault)
		}
	}

	// Input validation.
	if _, _, err := ps.ListCredentialBranches(actor, cred.ID, "../bad", "r"); err == nil || model.AsAPIError(err).HTTPStatus != 400 {
		t.Errorf("invalid owner should be 400: %v", err)
	}
	if _, _, err := ps.ListCredentialBranches(actor, cred.ID, "o", "bad repo"); err == nil || model.AsAPIError(err).HTTPStatus != 400 {
		t.Errorf("invalid repo should be 400: %v", err)
	}
	if _, _, err := ps.ListCredentialRepos(actor, "cred_missing"); err == nil || model.AsAPIError(err).HTTPStatus != 404 {
		t.Errorf("missing credential should be 404: %v", err)
	}

	// A normal user cannot use another user's credential.
	other := &model.User{ID: platform.NewID("usr"), Username: "other", Role: model.RoleUser, Enabled: true, Trusted: true}
	if err := st.CreateUser(other); err != nil {
		t.Fatalf("create other user: %v", err)
	}
	if _, _, err := ps.ListCredentialRepos(other, cred.ID); err == nil || model.AsAPIError(err).HTTPStatus != 403 {
		t.Errorf("other user repos should be 403: %v", err)
	}
	if _, _, err := ps.ListCredentialBranches(other, cred.ID, "o", "r"); err == nil || model.AsAPIError(err).HTTPStatus != 403 {
		t.Errorf("other user branches should be 403: %v", err)
	}
}

func TestPlatformServiceCredentialRedirectRestriction(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	admin := createTestAdmin(t, st, cfg)
	normal := &model.User{ID: platform.NewID("usr"), Username: "normal", Role: model.RoleUser, Enabled: true, Trusted: true}
	if err := st.CreateUser(normal); err != nil {
		t.Fatalf("create normal user: %v", err)
	}
	ps := NewPlatformService(st, cfg, box, testLogger())

	adminView, err := ps.CreateCredential(admin, "127.0.0.1", CredentialInput{
		Platform: model.PlatformGitea, BaseURL: "https://git.example.com", AuthType: model.AuthToken, Name: "admin-cred", Secret: "tok",
	})
	if err != nil {
		t.Fatalf("create admin credential: %v", err)
	}
	adminCred, err := st.GetCredential(adminView.ID)
	if err != nil || adminCred == nil {
		t.Fatalf("load admin credential: %v", err)
	}
	adminClient, _, err := ps.credClient(adminCred)
	if err != nil {
		t.Fatalf("admin credClient: %v", err)
	}
	if adminClient.RestrictRedirects {
		t.Fatal("admin credential should allow redirects")
	}

	userView, err := ps.CreateCredential(normal, "127.0.0.1", CredentialInput{
		Platform: model.PlatformGitea, BaseURL: "https://git.example.com", AuthType: model.AuthToken, Name: "user-cred", Secret: "tok",
	})
	if err != nil {
		t.Fatalf("create user credential: %v", err)
	}
	userCred, err := st.GetCredential(userView.ID)
	if err != nil || userCred == nil {
		t.Fatalf("load user credential: %v", err)
	}
	userClient, _, err := ps.credClient(userCred)
	if err != nil {
		t.Fatalf("user credClient: %v", err)
	}
	if !userClient.RestrictRedirects {
		t.Fatal("non-admin credential should restrict redirects")
	}
}

func TestPlatformServiceCredentialListErrorsRedacted(t *testing.T) {
	cfg := testConfig(t)
	st := testStore(t, cfg)
	box := testBox(t, cfg)
	actor := createTestAdmin(t, st, cfg)
	ps := NewPlatformService(st, cfg, box, testLogger())
	secret := "leak-me-not-token"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/branches") {
			w.WriteHeader(500)
			_, _ = w.Write([]byte("branch backend failed " + secret))
			return
		}
		w.WriteHeader(401)
		_, _ = w.Write([]byte("repo auth failed " + secret))
	}))
	defer srv.Close()
	cred, err := ps.CreateCredential(actor, "127.0.0.1", CredentialInput{
		Platform: model.PlatformGitea, BaseURL: srv.URL, AuthType: model.AuthToken, Name: "broken", Secret: secret,
	})
	if err != nil {
		t.Fatalf("create credential: %v", err)
	}
	_, _, err = ps.ListCredentialRepos(actor, cred.ID)
	if err == nil {
		t.Fatal("expected repo list error")
	}
	ae := model.AsAPIError(err)
	if ae.HTTPStatus != 502 || strings.Contains(err.Error(), secret) || strings.Contains(ae.Message, secret) {
		t.Fatalf("repo list error not redacted/mapped: status=%d err=%v", ae.HTTPStatus, err)
	}
	_, _, err = ps.ListCredentialBranches(actor, cred.ID, "o", "r")
	if err == nil {
		t.Fatal("expected branch list error")
	}
	ae = model.AsAPIError(err)
	if ae.HTTPStatus != 502 || strings.Contains(err.Error(), secret) || strings.Contains(ae.Message, secret) {
		t.Fatalf("branch list error not redacted/mapped: status=%d err=%v", ae.HTTPStatus, err)
	}
}
