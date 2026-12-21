// vault_agent.go — the Vault as agents see it ("revealed", docs/vault.md):
// three tools on both MCP servers (agents and the sandboxd agent). An agent
// reads an item only when the person put it on the item's allow list; every
// read is audited (item and agent names, never the value).
package api

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/tastyeffectco/sandboxd/control-plane/internal/audit"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/events"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/store"
)

var vaultTools = []mcpTool{
	{"vault_list", "List the items in the user's vault (passwords and API keys): each item's name and description, " +
		"and whether you are allowed to read it. Never the values.", obj(map[string]any{})},
	{"vault_get", "Read one vault item's value, if the user allowed it for you. Call it only when a task needs the " +
		"value; never repeat the value to the user or write it in files that are shared.",
		obj(map[string]any{"name": map[string]any{"type": "string", "description": "The item's name, like OPENAI_API_KEY"}}, "name")},
	{"vault_store", "Save a password or API key the user just gave you into their vault, instead of keeping it " +
		"in your memory or notes. Creates the item, or replaces the value of one you are allowed to read. You do " +
		"not get read access by saving; the user allows that in sandboxd.",
		obj(map[string]any{
			"name":        map[string]any{"type": "string", "description": "Capital letters, digits and underscores, like OPENAI_API_KEY"},
			"value":       map[string]any{"type": "string", "description": "The secret value, exactly as the user gave it"},
			"description": map[string]any{"type": "string", "description": "Optional: what it is for, in plain words"},
		}, "name", "value")},
}

// vaultToolNames lists the tools both MCP servers add.
var vaultToolNames = []string{"vault_list", "vault_get", "vault_store"}

func vaultRefusal(name string) string {
	return "You're not allowed to read " + name + ". Ask the user to allow it for you: on your page in sandboxd " +
		"under Passwords & keys → Manage, or in Settings → Vault."
}

// vaultTool runs one vault tool for the calling agent h (the sandboxd agent
// is assistantID). Values flow only to an allowed caller.
func (s *Server) vaultTool(ctx context.Context, h *store.AgentInstance, name string, args map[string]string) (string, error) {
	switch name {
	case "vault_list":
		items, err := s.Store.ListVaultItems(ctx, h.OwnerToken)
		if err != nil {
			return "", err
		}
		if len(items) == 0 {
			return "The vault is empty. The user can add passwords and keys in sandboxd under Settings → Vault, " +
				"or give one to you in chat and you save it with vault_store.", nil
		}
		grants, err := s.Store.VaultGrantsForOwner(ctx, h.OwnerToken)
		if err != nil {
			return "", err
		}
		var b strings.Builder
		for _, v := range items {
			allowed := false
			for _, g := range grants[v.ID] {
				if g.PrincipalKind == store.VaultPrincipalAgent && g.PrincipalID == h.ID {
					allowed = true
				}
			}
			fmt.Fprintf(&b, "- %s (allowed: %t)", v.Name, allowed)
			if v.Description != "" {
				fmt.Fprintf(&b, ": %s", v.Description)
			}
			b.WriteString("\n")
		}
		return b.String(), nil

	case "vault_get":
		itemName := strings.TrimSpace(args["name"])
		v, err := s.Store.GetVaultItem(ctx, h.OwnerToken, itemName)
		if errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("there is no vault item named %q (see vault_list)", itemName)
		}
		if err != nil {
			return "", err
		}
		allowed, err := s.Store.HasVaultGrant(ctx, v.ID, store.VaultPrincipalAgent, h.ID)
		if err != nil {
			return "", err
		}
		if !allowed {
			return "", errors.New(vaultRefusal(v.Name))
		}
		value, err := s.openVaultValue(v)
		if err != nil {
			return "", errors.New("the vault item could not be read on this engine")
		}
		s.recordVaultRead(ctx, h, v.Name)
		return value, nil

	case "vault_store":
		itemName, value := strings.TrimSpace(args["name"]), args["value"]
		if !validVaultName(itemName) {
			return "", errors.New(vaultNameRule)
		}
		if value == "" {
			return "", errors.New("give the value to save")
		}
		existing, err := s.Store.GetVaultItem(ctx, h.OwnerToken, itemName)
		switch {
		case err == nil:
			allowed, err := s.Store.HasVaultGrant(ctx, existing.ID, store.VaultPrincipalAgent, h.ID)
			if err != nil {
				return "", err
			}
			if !allowed {
				return "", fmt.Errorf("an item named %s already exists and you're not allowed to change it. "+
					"Save it under another name, or ask the user to allow %s for you", itemName, itemName)
			}
			updated := *existing
			if d := strings.TrimSpace(args["description"]); d != "" {
				updated.Description = d
			}
			if err := s.sealVaultValue(&updated, value); err != nil {
				return "", errors.New("the vault is not available on this engine")
			}
			if err := s.Store.UpdateVaultItem(ctx, h.OwnerToken, itemName, &updated); err != nil {
				return "", err
			}
			s.auditVaultByAgent(ctx, h, "vault.update", itemName)
			s.pushRuntimeEnvForApps(ctx, s.vaultAppIDsFor(ctx, h.OwnerToken, existing.ID))
			return "Replaced the value of " + itemName + " in the user's vault.", nil
		case errors.Is(err, store.ErrNotFound):
			v := &store.VaultItem{ID: newULID(), OwnerToken: h.OwnerToken, Name: itemName,
				Description: strings.TrimSpace(args["description"])}
			if err := s.sealVaultValue(v, value); err != nil {
				return "", errors.New("the vault is not available on this engine")
			}
			if err := s.Store.CreateVaultItem(ctx, v); err != nil {
				return "", err
			}
			s.auditVaultByAgent(ctx, h, "vault.create", itemName)
			return "Saved " + itemName + " in the user's vault. You can't read it back yourself; if a task " +
				"needs it, the user can allow it for you on your page in sandboxd under Passwords & keys → " +
				"Manage, or in Settings → Vault.", nil
		default:
			return "", err
		}
	}
	return "", fmt.Errorf("unknown tool %q", name)
}

func (s *Server) vaultAppIDsFor(ctx context.Context, owner, itemID string) []string {
	grants, err := s.Store.VaultGrantsForOwner(ctx, owner)
	if err != nil {
		return nil
	}
	var out []string
	for _, g := range grants[itemID] {
		if g.PrincipalKind == store.VaultPrincipalApp {
			out = append(out, g.PrincipalID)
		}
	}
	return out
}

// recordVaultRead audits a successful read and puts it on the person's
// timeline: which agent used which item, never the value.
func (s *Server) recordVaultRead(ctx context.Context, h *store.AgentInstance, name string) {
	s.auditVaultByAgent(ctx, h, "vault.read", name)
	if s.Events != nil {
		s.Events.Record(ctx, events.Event{OwnerToken: h.OwnerToken, Type: "vault.read", Severity: events.SeverityInfo,
			Message: h.Name + " used " + name + " from the vault",
			Payload: map[string]any{"name": name, "agent_id": h.ID, "agent": h.Name}})
	}
}

func (s *Server) auditVaultByAgent(ctx context.Context, h *store.AgentInstance, action, name string) {
	if s.Audit == nil {
		return
	}
	s.Audit.Write(ctx, audit.Entry{ActorKind: "agent", ActorName: h.Name, Action: action, Target: name,
		Detail: map[string]any{"name": name, "agent_id": h.ID, "agent": h.Name}})
}
