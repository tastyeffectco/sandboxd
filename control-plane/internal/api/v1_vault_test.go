package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tastyeffectco/sandboxd/control-plane/internal/auth"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/store"
)

// vaultDo calls one vault handler as the tenant.
func vaultDo(s *Server, method, body, tenant, name string) *httptest.ResponseRecorder {
	var r *http.Request
	if body != "" {
		r = httptest.NewRequest(method, "/v1/vault", strings.NewReader(body))
	} else {
		r = httptest.NewRequest(method, "/v1/vault", nil)
	}
	r = r.WithContext(auth.WithActor(r.Context(), auth.Actor{Name: tenant, Kind: "service"}))
	r.SetPathValue("name", name)
	w := httptest.NewRecorder()
	switch {
	case method == "GET":
		s.v1ListVault(w, r)
	case method == "POST":
		s.v1CreateVaultItem(w, r)
	case method == "PATCH":
		s.v1PatchVaultItem(w, r)
	case method == "DELETE":
		s.v1DeleteVaultItem(w, r)
	case method == "PUT":
		s.v1SetVaultAccess(w, r)
	}
	return w
}

func TestVaultValuesAreWriteOnly(t *testing.T) {
	s, _ := newConfigTestServer(t)
	const secret = "sk-live-very-secret-123"

	w := vaultDo(s, "POST", `{"name":"OPENAI_API_KEY","value":"`+secret+`","description":"OpenAI","username":"me","url":"https://openai.com"}`, cfgTenant, "")
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), secret) {
		t.Fatal("create response leaked the value")
	}
	var item v1VaultItem
	_ = json.Unmarshal(w.Body.Bytes(), &item)
	if item.Name != "OPENAI_API_KEY" || !item.ValueSet || item.Description != "OpenAI" || item.Username != "me" ||
		item.Access.Apps == nil || item.Access.Agents == nil || len(item.Access.Apps) != 0 {
		t.Fatalf("item: %+v", item)
	}
	// Stored encrypted: the row never holds the plaintext.
	row, err := s.Store.GetVaultItem(context.Background(), cfgTenant, "OPENAI_API_KEY")
	if err != nil || strings.Contains(string(row.ValueCiphertext), secret) {
		t.Fatalf("row: %v %q", err, row.ValueCiphertext)
	}
	if got, _ := s.openVaultValue(row); got != secret {
		t.Fatal("value does not round-trip through the cipher")
	}

	// Duplicate name: 409.
	if w := vaultDo(s, "POST", `{"name":"OPENAI_API_KEY","value":"x"}`, cfgTenant, ""); w.Code != http.StatusConflict {
		t.Fatalf("duplicate: %d %s", w.Code, w.Body)
	}
	// List and PATCH never return a value either.
	w = vaultDo(s, "GET", "", cfgTenant, "")
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), secret) || strings.Contains(w.Body.String(), `"value"`) {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	w = vaultDo(s, "PATCH", `{"value":"new-secret-456","description":"OpenAI key"}`, cfgTenant, "OPENAI_API_KEY")
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "new-secret") || !strings.Contains(w.Body.String(), "OpenAI key") {
		t.Fatalf("patch: %d %s", w.Code, w.Body)
	}
	row, _ = s.Store.GetVaultItem(context.Background(), cfgTenant, "OPENAI_API_KEY")
	if got, _ := s.openVaultValue(row); got != "new-secret-456" {
		t.Fatal("patch did not replace the value")
	}
	// A description-only PATCH keeps the value.
	vaultDo(s, "PATCH", `{"url":"https://platform.openai.com"}`, cfgTenant, "OPENAI_API_KEY")
	row, _ = s.Store.GetVaultItem(context.Background(), cfgTenant, "OPENAI_API_KEY")
	if got, _ := s.openVaultValue(row); got != "new-secret-456" || row.URL != "https://platform.openai.com" {
		t.Fatalf("patch without value: %q %q", got, row.URL)
	}
	if w := vaultDo(s, "PATCH", `{"value":""}`, cfgTenant, "OPENAI_API_KEY"); w.Code != http.StatusBadRequest {
		t.Fatalf("empty value patch: %d", w.Code)
	}
}

func TestVaultNameRule(t *testing.T) {
	s, _ := newConfigTestServer(t)
	for _, bad := range []string{"", "openai", "OPENAI-KEY", "1KEY", "KEY WITH SPACE", "KEY=1", strings.Repeat("A", 129)} {
		w := vaultDo(s, "POST", `{"name":`+strconvQuote(bad)+`,"value":"x"}`, cfgTenant, "")
		if w.Code != http.StatusBadRequest {
			t.Errorf("name %q: %d, want 400", bad, w.Code)
		}
	}
	for _, good := range []string{"A", "_PRIVATE", "DB_URL2", "OPENAI_API_KEY"} {
		w := vaultDo(s, "POST", `{"name":"`+good+`","value":"x"}`, cfgTenant, "")
		if w.Code != http.StatusCreated {
			t.Errorf("name %q: %d %s, want 201", good, w.Code, w.Body)
		}
	}
	if w := vaultDo(s, "POST", `{"name":"NO_VALUE"}`, cfgTenant, ""); w.Code != http.StatusBadRequest {
		t.Errorf("missing value: %d", w.Code)
	}
}

func TestVaultAccessReplacesTheAllowList(t *testing.T) {
	s, appID := newConfigTestServer(t)
	ctx := context.Background()
	if err := s.Store.CreateAgentInstance(ctx, &store.AgentInstance{ID: "h1", OwnerToken: cfgTenant, Package: "hermes",
		Name: "Hermes", SecretHash: "x", CreatedAt: "now"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.CreateApp(ctx, &store.App{ID: "otherapp", OwnerToken: "tenant-2", Name: "Not mine"}); err != nil {
		t.Fatal(err)
	}
	vaultDo(s, "POST", `{"name":"TOKEN","value":"t"}`, cfgTenant, "")

	// Unknown or foreign app and agent ids are refused.
	if w := vaultDo(s, "PUT", `{"apps":["nope"],"agents":[]}`, cfgTenant, "TOKEN"); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown app: %d %s", w.Code, w.Body)
	}
	if w := vaultDo(s, "PUT", `{"apps":["otherapp"],"agents":[]}`, cfgTenant, "TOKEN"); w.Code != http.StatusBadRequest {
		t.Fatalf("another tenant's app: %d %s", w.Code, w.Body)
	}
	if w := vaultDo(s, "PUT", `{"apps":[],"agents":["ghost"]}`, cfgTenant, "TOKEN"); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown agent: %d %s", w.Code, w.Body)
	}

	w := vaultDo(s, "PUT", `{"apps":["`+appID+`"],"agents":["h1","sandboxd-assistant","h1"]}`, cfgTenant, "TOKEN")
	if w.Code != http.StatusOK {
		t.Fatalf("access: %d %s", w.Code, w.Body)
	}
	var item v1VaultItem
	_ = json.Unmarshal(w.Body.Bytes(), &item)
	if len(item.Access.Apps) != 1 || item.Access.Apps[0] != appID || len(item.Access.Agents) != 2 {
		t.Fatalf("access after PUT: %+v", item.Access)
	}
	// The list carries the same allow list.
	w = vaultDo(s, "GET", "", cfgTenant, "")
	if !strings.Contains(w.Body.String(), `"agents":["h1","sandboxd-assistant"]`) {
		t.Fatalf("list access: %s", w.Body)
	}
	// A new PUT replaces, not adds.
	w = vaultDo(s, "PUT", `{"apps":[],"agents":["sandboxd-assistant"]}`, cfgTenant, "TOKEN")
	if w.Code != http.StatusOK {
		t.Fatalf("replace: %d %s", w.Code, w.Body)
	}
	item = v1VaultItem{}
	_ = json.Unmarshal(w.Body.Bytes(), &item)
	if len(item.Access.Apps) != 0 || len(item.Access.Agents) != 1 || item.Access.Agents[0] != "sandboxd-assistant" {
		t.Fatalf("access after replace: %+v", item.Access)
	}
	if ok, _ := s.Store.HasVaultGrant(ctx, "", store.VaultPrincipalAgent, "h1"); ok {
		t.Fatal("h1 should be gone")
	}
	// Deleting the item removes its grants.
	if w := vaultDo(s, "DELETE", "", cfgTenant, "TOKEN"); w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", w.Code)
	}
	grants, _ := s.Store.VaultGrantsForOwner(ctx, cfgTenant)
	if len(grants) != 0 {
		t.Fatalf("grants after delete: %+v", grants)
	}
	if w := vaultDo(s, "DELETE", "", cfgTenant, "TOKEN"); w.Code != http.StatusNotFound {
		t.Fatalf("second delete: %d", w.Code)
	}
}

func TestVaultIsTenantScoped(t *testing.T) {
	s, _ := newConfigTestServer(t)
	vaultDo(s, "POST", `{"name":"TOKEN","value":"t"}`, cfgTenant, "")
	// Another tenant sees nothing and cannot touch it.
	if w := vaultDo(s, "GET", "", "tenant-2", ""); !strings.Contains(w.Body.String(), `"items":[]`) {
		t.Fatalf("tenant-2 list: %s", w.Body)
	}
	if w := vaultDo(s, "PATCH", `{"description":"x"}`, "tenant-2", "TOKEN"); w.Code != http.StatusNotFound {
		t.Fatalf("tenant-2 patch: %d", w.Code)
	}
	if w := vaultDo(s, "PUT", `{"apps":[],"agents":["sandboxd-assistant"]}`, "tenant-2", "TOKEN"); w.Code != http.StatusNotFound {
		t.Fatalf("tenant-2 access: %d", w.Code)
	}
	if w := vaultDo(s, "DELETE", "", "tenant-2", "TOKEN"); w.Code != http.StatusNotFound {
		t.Fatalf("tenant-2 delete: %d", w.Code)
	}
	// Same name in another tenant is its own item.
	if w := vaultDo(s, "POST", `{"name":"TOKEN","value":"other"}`, "tenant-2", ""); w.Code != http.StatusCreated {
		t.Fatalf("tenant-2 create: %d %s", w.Code, w.Body)
	}
	if w := vaultDo(s, "GET", "", cfgTenant, ""); strings.Count(w.Body.String(), `"name":"TOKEN"`) != 1 {
		t.Fatalf("tenant-1 list: %s", w.Body)
	}
}

func TestVaultNeedsTheSecretsKey(t *testing.T) {
	s, _ := newConfigTestServer(t)
	s.Secrets = nil
	if w := vaultDo(s, "POST", `{"name":"TOKEN","value":"t"}`, cfgTenant, ""); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("create without a key: %d", w.Code)
	}
}

func strconvQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestVaultNameRefusesSystemVariables(t *testing.T) {
	for _, name := range []string{"PATH", "HOME", "LD_PRELOAD", "NODE_OPTIONS", "RUNTIMED_PREVIEW_URL", "SANDBOXD_AGENT_SECRET"} {
		if validVaultName(name) {
			t.Errorf("%s should be refused: an item with that name would be injected over the app's own environment", name)
		}
	}
	for _, name := range []string{"OPENAI_API_KEY", "DB_PASSWORD", "PATH_TO_LOGO"} {
		if !validVaultName(name) {
			t.Errorf("%s should be allowed", name)
		}
	}
}
