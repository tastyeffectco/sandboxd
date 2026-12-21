package store

import (
	"context"
	"errors"
	"testing"
)

func TestVaultItemsCRUDAndOwnerScope(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	enc, nonce := []byte{1, 2, 3}, []byte{4, 5, 6}

	a := &VaultItem{ID: "01A", OwnerToken: "alice", Name: "OPENAI_API_KEY", Description: "OpenAI",
		ValueCiphertext: enc, ValueNonce: nonce}
	if err := s.CreateVaultItem(ctx, a); err != nil {
		t.Fatal(err)
	}
	if a.CreatedAt.IsZero() {
		t.Fatal("CreatedAt not set")
	}
	// Same name twice for one owner => ErrConflict; another owner is fine.
	if err := s.CreateVaultItem(ctx, &VaultItem{ID: "01B", OwnerToken: "alice", Name: "OPENAI_API_KEY",
		ValueCiphertext: enc, ValueNonce: nonce}); !errors.Is(err, ErrConflict) {
		t.Fatalf("dup: %v, want ErrConflict", err)
	}
	if err := s.CreateVaultItem(ctx, &VaultItem{ID: "01C", OwnerToken: "bob", Name: "OPENAI_API_KEY",
		ValueCiphertext: enc, ValueNonce: nonce}); err != nil {
		t.Fatalf("bob same name: %v", err)
	}

	got, err := s.GetVaultItem(ctx, "alice", "OPENAI_API_KEY")
	if err != nil || got.ID != "01A" || string(got.ValueCiphertext) != string(enc) || got.Description != "OpenAI" {
		t.Fatalf("get: %+v %v", got, err)
	}
	if _, err := s.GetVaultItem(ctx, "carol", "OPENAI_API_KEY"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other owner get: %v, want ErrNotFound", err)
	}
	items, _ := s.ListVaultItems(ctx, "alice")
	if len(items) != 1 || items[0].ID != "01A" {
		t.Fatalf("list alice: %+v", items)
	}

	// Update replaces the fields and the sealed value.
	upd := *got
	upd.Description, upd.Username, upd.URL = "OpenAI key", "me", "https://openai.com"
	upd.ValueCiphertext, upd.ValueNonce = []byte{9}, []byte{8}
	if err := s.UpdateVaultItem(ctx, "alice", "OPENAI_API_KEY", &upd); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetVaultItem(ctx, "alice", "OPENAI_API_KEY")
	if got.Username != "me" || got.URL != "https://openai.com" || string(got.ValueCiphertext) != "\x09" {
		t.Fatalf("after update: %+v", got)
	}
	if err := s.UpdateVaultItem(ctx, "bob", "NOPE", &upd); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing: %v", err)
	}

	// Grants: replaced as a whole, scoped to the item, gone with it.
	if err := s.SetVaultGrants(ctx, "01A", []VaultGrant{{"app", "app1"}, {"agent", "h1"}, {"agent", "h1"}}); err != nil {
		t.Fatal(err)
	}
	grants, _ := s.VaultGrantsForOwner(ctx, "alice")
	if len(grants["01A"]) != 2 {
		t.Fatalf("grants: %+v", grants)
	}
	if ok, _ := s.HasVaultGrant(ctx, "01A", "agent", "h1"); !ok {
		t.Fatal("h1 should be allowed")
	}
	if ok, _ := s.HasVaultGrant(ctx, "01A", "agent", "h2"); ok {
		t.Fatal("h2 must not be allowed")
	}
	if ok, _ := s.HasVaultGrant(ctx, "01C", "agent", "h1"); ok {
		t.Fatal("a grant is per item: bob's item is not covered")
	}
	forApp, _ := s.VaultItemsForPrincipal(ctx, "alice", "app", "app1")
	if len(forApp) != 1 || forApp[0].Name != "OPENAI_API_KEY" {
		t.Fatalf("items for app1: %+v", forApp)
	}
	if forBob, _ := s.VaultItemsForPrincipal(ctx, "bob", "app", "app1"); len(forBob) != 0 {
		t.Fatalf("bob's items for alice's app: %+v", forBob)
	}
	if err := s.SetVaultGrants(ctx, "01A", []VaultGrant{{"agent", "h2"}}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.HasVaultGrant(ctx, "01A", "agent", "h1"); ok {
		t.Fatal("replacing the grants should have removed h1")
	}
	if err := s.DeleteVaultGrantsForPrincipal(ctx, "agent", "h2"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.HasVaultGrant(ctx, "01A", "agent", "h2"); ok {
		t.Fatal("deleting a principal's grants should have removed h2")
	}

	_ = s.SetVaultGrants(ctx, "01A", []VaultGrant{{"app", "app1"}})
	if err := s.DeleteVaultItem(ctx, "bob", "OPENAI_API_KEY"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteVaultItem(ctx, "bob", "OPENAI_API_KEY"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
	if _, err := s.GetVaultItem(ctx, "alice", "OPENAI_API_KEY"); err != nil {
		t.Fatal("bob's delete must not touch alice's item")
	}
	if err := s.DeleteVaultItem(ctx, "alice", "OPENAI_API_KEY"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.HasVaultGrant(ctx, "01A", "app", "app1"); ok {
		t.Fatal("grants must go with the item")
	}
}
