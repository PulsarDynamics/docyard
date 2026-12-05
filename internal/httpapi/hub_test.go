package httpapi_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/pulsarsoftwares/docyard/internal/config"
	"github.com/pulsarsoftwares/docyard/internal/hubsso"
)

const testHubSecret = "hub-test-secret"

func hubAssertion(t *testing.T, secret, aud, email, name, role string) string {
	t.Helper()
	now := time.Now()
	v, err := hubsso.Sign([]byte(secret), hubsso.Assertion{
		Audience: aud, Subject: email, Email: email, Name: name, Role: role,
		IssuedAt: now.Unix(), Expires: now.Add(time.Minute).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func hubLogin(t *testing.T, client *http.Client, url, assertion string) (*http.Response, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url+"/v1/auth/hub", nil)
	if err != nil {
		t.Fatal(err)
	}
	if assertion != "" {
		req.Header.Set(hubsso.Header, assertion)
	}
	return doRequestJSON(t, client, req)
}

func doRequestJSON(t *testing.T, client *http.Client, req *http.Request) (*http.Response, map[string]any) {
	t.Helper()
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp, out
}

func TestHubLoginDisabledWithoutSecret(t *testing.T) {
	env := setupTestEnv(t)
	resp, _ := hubLogin(t, newClient(t), env.srv.URL, hubAssertion(t, testHubSecret, "docyard", "a@pulsar.dev", "A", "admin"))
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 without DOCYARD_HUB_SSO_SECRET, got %d", resp.StatusCode)
	}
}

func TestHubLogin(t *testing.T) {
	env := setupTestEnvWith(t, func(c *config.Config) { c.HubSSOSecret = testHubSecret })
	url := env.srv.URL

	// Refused: no assertion, wrong secret, another product's assertion.
	for name, v := range map[string]string{
		"missing":       "",
		"wrong secret":  hubAssertion(t, "other", "docyard", "a@pulsar.dev", "A", "member"),
		"other product": hubAssertion(t, testHubSecret, "workdeck", "a@pulsar.dev", "A", "member"),
	} {
		if resp, _ := hubLogin(t, newClient(t), url, v); resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s: expected 401, got %d", name, resp.StatusCode)
		}
	}

	// A fresh install: the first Hub user creates the organization and owns it.
	owner := newClient(t)
	resp, body := hubLogin(t, owner, url, hubAssertion(t, testHubSecret, "docyard", " Ada@Pulsar.dev ", "Ada Lovelace", "member"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("first hub login: %d %v", resp.StatusCode, body)
	}
	user := body["user"].(map[string]any)
	if user["role"] != "owner" || user["email"] != "ada@pulsar.dev" || user["full_name"] != "Ada Lovelace" || user["organization_slug"] != "pulsar" {
		t.Fatalf("first hub user: %v", user)
	}
	csrf, _ := body["csrf_token"].(string)
	if csrf == "" {
		t.Fatal("no csrf_token in hub login body")
	}
	sessionCookie := false
	for _, c := range resp.Cookies() {
		if c.Name == "docyard_session" && c.Value != "" && c.HttpOnly {
			sessionCookie = true
		}
	}
	if !sessionCookie {
		t.Fatal("hub login did not set the docyard_session cookie")
	}

	// The normal session works: /me, and a write with the CSRF token.
	resp, me := doJSON(t, owner, http.MethodGet, url+"/v1/auth/me", "", "", nil)
	if resp.StatusCode != http.StatusOK || me["user"].(map[string]any)["id"] != user["id"] {
		t.Fatalf("me after hub login: %d %v", resp.StatusCode, me)
	}
	resp, key := doJSON(t, owner, http.MethodPost, url+"/v1/api-keys", csrf, "", map[string]any{"name": "hub key"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("write after hub login: %d %v", resp.StatusCode, key)
	}

	// Signing in again keeps the same user and role.
	resp, again := hubLogin(t, newClient(t), url, hubAssertion(t, testHubSecret, "docyard", "ada@pulsar.dev", "Someone Else", "member"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second hub login: %d %v", resp.StatusCode, again)
	}
	if u := again["user"].(map[string]any); u["id"] != user["id"] || u["role"] != "owner" || u["full_name"] != "Ada Lovelace" {
		t.Fatalf("returning hub user changed: %v", u)
	}

	// Later members: a Hub admin becomes admin, anyone else an editor.
	_, adminBody := hubLogin(t, newClient(t), url, hubAssertion(t, testHubSecret, "docyard", "grace@pulsar.dev", "Grace", "admin"))
	if role := adminBody["user"].(map[string]any)["role"]; role != "admin" {
		t.Fatalf("hub admin got role %v", role)
	}
	_, memberBody := hubLogin(t, newClient(t), url, hubAssertion(t, testHubSecret, "docyard", "linus@pulsar.dev", "", "member"))
	if u := memberBody["user"].(map[string]any); u["role"] != "editor" || u["full_name"] != "linus" {
		t.Fatalf("hub member: %v", u)
	}

	// A Hub-created user has no usable password.
	for _, pw := range []string{"", "!hub-sso", "password1234"} {
		resp, _ = doJSON(t, newClient(t), http.MethodPost, url+"/v1/auth/login", "", "", map[string]any{"email": "ada@pulsar.dev", "password": pw})
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("password login of a hub user with %q: %d", pw, resp.StatusCode)
		}
	}

	// A second organization: an existing member keeps theirs, a newcomer cannot be placed.
	resp, reg := doJSON(t, newClient(t), http.MethodPost, url+"/v1/auth/register", "", "", map[string]any{
		"email": "carol@orgc.dev", "password": "password1234", "full_name": "Carol", "org_name": "Org Gamma",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("register: %d %v", resp.StatusCode, reg)
	}
	resp, carol := hubLogin(t, newClient(t), url, hubAssertion(t, testHubSecret, "docyard", "carol@orgc.dev", "Carol", "admin"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("existing user via hub: %d %v", resp.StatusCode, carol)
	}
	if u := carol["user"].(map[string]any); u["role"] != "owner" || u["organization_id"] != reg["user"].(map[string]any)["organization_id"] {
		t.Fatalf("existing user via hub: %v", u)
	}
	resp, _ = hubLogin(t, newClient(t), url, hubAssertion(t, testHubSecret, "docyard", "dave@pulsar.dev", "Dave", "member"))
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("newcomer with several organizations: expected 409, got %d", resp.StatusCode)
	}
}

func TestHubLoginOrgSlug(t *testing.T) {
	env := setupTestEnvWith(t, func(c *config.Config) {
		c.HubSSOSecret = testHubSecret
		c.HubOrgSlug = "docs-team"
	})
	resp, body := hubLogin(t, newClient(t), env.srv.URL, hubAssertion(t, testHubSecret, "docyard", "ada@pulsar.dev", "Ada", "member"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("hub login: %d %v", resp.StatusCode, body)
	}
	if u := body["user"].(map[string]any); u["organization_slug"] != "docs-team" || u["role"] != "owner" {
		t.Fatalf("hub login with DOCYARD_HUB_ORG_SLUG: %v", u)
	}
}
