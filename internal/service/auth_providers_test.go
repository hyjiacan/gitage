package service

import (
	"context"
	"strings"
	"testing"

	"gitage/internal/model"
	"gitage/internal/platform"
)

func TestValidateLDAPUserFilter(t *testing.T) {
	valid := []string{"(uid=%s)", "(&(objectClass=person)(sAMAccountName=%s))"}
	for _, filter := range valid {
		if err := validateLDAPUserFilter(filter); err != nil {
			t.Errorf("validateLDAPUserFilter(%q) = %v, want nil", filter, err)
		}
	}
	invalid := []string{"", "  ", "(uid=admin)", "(|(uid=%s)(mail=%s))", "(uid=%d)", "%s%s", "(uid=%%s)"}
	for _, filter := range invalid {
		err := validateLDAPUserFilter(filter)
		if err == nil {
			t.Errorf("validateLDAPUserFilter(%q) = nil, want error", filter)
			continue
		}
		ae := model.AsAPIError(err)
		if ae.HTTPStatus != 400 || ae.Code != model.CodeValidation {
			t.Errorf("validateLDAPUserFilter(%q) status=%d code=%s", filter, ae.HTTPStatus, ae.Code)
		}
		if field, _ := ae.Details["field"].(string); field != settingLDAPUserFilter {
			t.Errorf("validateLDAPUserFilter(%q) field=%v want %s", filter, ae.Details["field"], settingLDAPUserFilter)
		}
	}
}

func TestLDAPUserFilterSubstitution(t *testing.T) {
	filter, err := ldapUserFilterWithUsername("(&(uid=%s)(objectClass=person))", "a*)(uid=*")
	if err != nil {
		t.Fatalf("substitute: %v", err)
	}
	if !strings.HasPrefix(filter, "(&(uid=") || strings.Contains(filter, "a*") {
		t.Fatalf("username not safely escaped: %q", filter)
	}
	if strings.Contains(filter, "%s") {
		t.Fatalf("placeholder not substituted: %q", filter)
	}
	if _, err := ldapUserFilterWithUsername("(uid=%d)", "alice"); err == nil {
		t.Fatal("invalid filter should fail substitution")
	}
}

func TestLDAPProviderRejectsInvalidFilter(t *testing.T) {
	p := newLDAPProvider(platform.LDAPConfig{
		URL: "ldaps://ldap.example.com", BaseDN: "dc=example,dc=com", UserFilter: "(uid=admin)",
	})
	if p.Enabled() || p.Ready() || p.State() != "error" {
		t.Fatalf("provider with invalid filter should not be ready: enabled=%v ready=%v state=%s", p.Enabled(), p.Ready(), p.State())
	}
	if msg := p.InitError(); !strings.Contains(msg, "占位符") {
		t.Fatalf("InitError = %q, want placeholder hint", msg)
	}
	_, err := p.Authenticate(context.Background(), "alice", "secret")
	if err == nil {
		t.Fatal("Authenticate should fail with validation error")
	}
	if ae := model.AsAPIError(err); ae.HTTPStatus != 400 || ae.Code != model.CodeValidation {
		t.Fatalf("Authenticate error = %v", err)
	}
	valid := newLDAPProvider(platform.LDAPConfig{
		URL: "ldaps://ldap.example.com", BaseDN: "dc=example,dc=com", UserFilter: "(uid=%s)",
	})
	if !valid.Enabled() || valid.InitError() != "" {
		t.Fatalf("valid filter provider should be enabled: enabled=%v err=%q", valid.Enabled(), valid.InitError())
	}
}

func TestLDAPProviderTLSModes(t *testing.T) {
	cases := []struct {
		name       string
		url        string
		startTLS   bool
		wantEnable bool
	}{
		{"plain ldap without starttls", "ldap://ldap.example.com:389", false, true},
		{"ldap with starttls", "ldap://ldap.example.com:389", true, true},
		{"ldaps without starttls", "ldaps://ldap.example.com:636", false, true},
		{"ldaps with starttls ignored", "ldaps://ldap.example.com:636", true, true},
		{"unsupported scheme", "http://ldap.example.com:389", false, false},
		{"missing host", "ldap://", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := newLDAPProvider(platform.LDAPConfig{
				URL:        tc.url,
				StartTLS:   tc.startTLS,
				BaseDN:     "dc=example,dc=com",
				UserFilter: "(uid=%s)",
			})
			if p.Enabled() != tc.wantEnable || p.Ready() != tc.wantEnable {
				t.Fatalf("enabled=%v ready=%v, want %v", p.Enabled(), p.Ready(), tc.wantEnable)
			}
			if tc.wantEnable && p.InitError() != "" {
				t.Fatalf("unexpected InitError: %q", p.InitError())
			}
			if !tc.wantEnable && p.State() != "error" {
				t.Fatalf("state=%s, want error", p.State())
			}
		})
	}
}
