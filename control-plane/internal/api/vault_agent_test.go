package api

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tastyeffectco/sandboxd/control-plane/internal/secrets"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/store"
)

// vaultAgentServer: two of alice's agents (h1 with secret1, h2 with secret2)
// and one vault item, TOKEN, that only h2 may read.
func vaultAgentServer(t *testing.T) (*Server, http.Handler, string, string) {
	t.Helper()
	s, st, secret1 := agentTestServer(t)
	cipher, err := secrets.Load("", filepath.Join(t.TempDir(), "secrets.key"))
	if err != nil {
		t.Fatal(err)
	}
	s.Secrets = cipher
	ctx := context.Background()
	const secret2 = "second-agent-secret"
	if err := st.CreateAgentInstance(ctx, &store.AgentInstance{ID: "h2", OwnerToken: "alice", Package: "openclaw",
		Name: "OpenClaw", SecretHash: hashSecret(secret2), CreatedAt: "now"}); err != nil {
		t.Fatal(err)
	}
	item := &store.VaultItem{ID: "item1", OwnerToken: "alice", Name: "TOKEN", Description: "The token"}
	if err := s.sealVaultValue(item, "tok-secret-value"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateVaultItem(ctx, item); err != nil {
		t.Fatal(err)
	}
	if err := st.SetVaultGrants(ctx, "item1", []store.VaultGrant{{PrincipalKind: "agent", PrincipalID: "h2"}}); err != nil {
		t.Fatal(err)
	}
	return s, s.AgentProxy(), secret1, secret2
}

func TestVaultGetOnlyForAllowedAgents(t *testing.T) {
	_, p, secret1, secret2 := vaultAgentServer(t)
	call := func(secret, agent, tool string, args map[string]string) (string, bool) {
		_, out := mcpCall(t, p, "/agents/"+agent+"/mcp", secret, "tools/call", map[string]any{"name": tool, "arguments": args})
		r, _ := out["result"].(map[string]any)
		return toolText(out), r["isError"] == true
	}

	// h1 is refused, with the words that tell it what the user must do; the
	// value is not in the refusal.
	text, isErr := call(secret1, "h1", "vault_get", map[string]string{"name": "TOKEN"})
	if !isErr || text != vaultRefusal("TOKEN") || strings.Contains(text, "tok-secret-value") {
		t.Fatalf("h1 vault_get: err=%v %q", isErr, text)
	}
	if !strings.Contains(text, "You're not allowed to read TOKEN") || !strings.Contains(text, "Passwords & keys → Manage") ||
		!strings.Contains(text, "Settings → Vault") {
		t.Fatalf("refusal wording: %q", text)
	}
	// h2 gets the value.
	if text, isErr := call(secret2, "h2", "vault_get", map[string]string{"name": "TOKEN"}); isErr || text != "tok-secret-value" {
		t.Fatalf("h2 vault_get: err=%v %q", isErr, text)
	}
	// Unknown item.
	if text, isErr := call(secret2, "h2", "vault_get", map[string]string{"name": "NOPE"}); !isErr || !strings.Contains(text, "no vault item") {
		t.Fatalf("unknown item: err=%v %q", isErr, text)
	}
	// vault_list says who may read what, without values.
	text, _ = call(secret1, "h1", "vault_list", nil)
	if !strings.Contains(text, "TOKEN (allowed: false): The token") || strings.Contains(text, "tok-secret") {
		t.Fatalf("h1 vault_list: %q", text)
	}
	if text, _ := call(secret2, "h2", "vault_list", nil); !strings.Contains(text, "TOKEN (allowed: true)") {
		t.Fatalf("h2 vault_list: %q", text)
	}
}

func TestVaultStoreSavesWithoutGrantingAccess(t *testing.T) {
	s, p, secret1, _ := vaultAgentServer(t)
	call := func(tool string, args map[string]string) (string, bool) {
		_, out := mcpCall(t, p, "/agents/h1/mcp", secret1, "tools/call", map[string]any{"name": tool, "arguments": args})
		r, _ := out["result"].(map[string]any)
		return toolText(out), r["isError"] == true
	}
	text, isErr := call("vault_store", map[string]string{"name": "STRIPE_KEY", "value": "sk_test_abc", "description": "Stripe"})
	if isErr || !strings.Contains(text, "Saved STRIPE_KEY") || strings.Contains(text, "sk_test_abc") {
		t.Fatalf("vault_store: err=%v %q", isErr, text)
	}
	item, err := s.Store.GetVaultItem(context.Background(), "alice", "STRIPE_KEY")
	if err != nil || item.Description != "Stripe" {
		t.Fatalf("stored item: %+v %v", item, err)
	}
	if got, _ := s.openVaultValue(item); got != "sk_test_abc" {
		t.Fatal("stored value does not round-trip")
	}
	if ok, _ := s.Store.HasVaultGrant(context.Background(), item.ID, "agent", "h1"); ok {
		t.Fatal("saving must not grant the agent read access")
	}
	if text, isErr := call("vault_get", map[string]string{"name": "STRIPE_KEY"}); !isErr || text != vaultRefusal("STRIPE_KEY") {
		t.Fatalf("vault_get after store: err=%v %q", isErr, text)
	}
	// An existing item it may not read cannot be overwritten; a bad name is refused.
	if text, isErr := call("vault_store", map[string]string{"name": "TOKEN", "value": "x"}); !isErr || !strings.Contains(text, "already exists") {
		t.Fatalf("overwrite without grant: err=%v %q", isErr, text)
	}
	if _, isErr := call("vault_store", map[string]string{"name": "bad name", "value": "x"}); !isErr {
		t.Fatal("bad name accepted")
	}
	if _, isErr := call("vault_store", map[string]string{"name": "EMPTY", "value": ""}); !isErr {
		t.Fatal("empty value accepted")
	}
}

// The sandboxd agent has the same three tools and is "sandboxd-assistant" on
// an allow list.
func TestAssistantHasVaultTools(t *testing.T) {
	names := map[string]bool{}
	for _, tool := range assistantTools {
		names[tool.Name] = true
	}
	for _, n := range vaultToolNames {
		if !names[n] {
			t.Errorf("assistant lacks %s", n)
		}
	}
	s, _, _, _ := vaultAgentServer(t)
	ctx := context.Background()
	h := assistantActor("alice")
	if _, err := s.assistantTool(ctx, h, "vault_get", map[string]string{"name": "TOKEN"}); err == nil || err.Error() != vaultRefusal("TOKEN") {
		t.Fatalf("assistant before grant: %v", err)
	}
	_ = s.Store.SetVaultGrants(ctx, "item1", []store.VaultGrant{{PrincipalKind: "agent", PrincipalID: assistantID}})
	if got, err := s.assistantTool(ctx, h, "vault_get", map[string]string{"name": "TOKEN"}); err != nil || got != "tok-secret-value" {
		t.Fatalf("assistant after grant: %q %v", got, err)
	}
}
