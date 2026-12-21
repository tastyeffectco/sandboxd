// v1_vault.go — the Vault: one place for the person's passwords and API keys,
// used only where they allow it (docs/vault.md). Items are tenant-scoped,
// AES-256-GCM-encrypted at rest and WRITE-ONLY over the API: no response,
// log, event or audit row ever carries a value. Each item has an allow list
// of apps (the value is injected into their processes, see runtime_env.go)
// and agents (they may read it with vault_get, see vault_agent.go).
package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tastyeffectco/sandboxd/control-plane/internal/audit"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/store"
)

type v1VaultAccess struct {
	Apps   []string `json:"apps"`
	Agents []string `json:"agents"`
}

type v1VaultItem struct {
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Username    string        `json:"username"`
	URL         string        `json:"url"`
	ValueSet    bool          `json:"value_set"`
	Access      v1VaultAccess `json:"access"`
	CreatedAt   string        `json:"created_at"`
	UpdatedAt   string        `json:"updated_at"`
}

// vaultView builds the API view of an item. The value is never part of it.
func vaultView(v *store.VaultItem, grants []store.VaultGrant) v1VaultItem {
	out := v1VaultItem{
		Name: v.Name, Description: v.Description, Username: v.Username, URL: v.URL,
		ValueSet:  len(v.ValueCiphertext) > 0,
		Access:    v1VaultAccess{Apps: []string{}, Agents: []string{}},
		CreatedAt: v.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt: v.UpdatedAt.UTC().Format(time.RFC3339),
	}
	for _, g := range grants {
		switch g.PrincipalKind {
		case store.VaultPrincipalApp:
			out.Access.Apps = append(out.Access.Apps, g.PrincipalID)
		case store.VaultPrincipalAgent:
			out.Access.Agents = append(out.Access.Agents, g.PrincipalID)
		}
	}
	return out
}

// validVaultName: an item's name doubles as the environment variable an app
// gets, so it follows the env-var rule: capital letters, digits and
// underscores, not starting with a digit.
// reservedVaultNames are environment variables an app's processes depend on;
// an item with one of these names would be injected over them and break the
// app (or, for LD_* and *_OPTIONS, change how its programs load code).
var reservedVaultNames = map[string]bool{
	"PATH": true, "HOME": true, "USER": true, "SHELL": true, "PWD": true, "TMPDIR": true, "LANG": true,
	"LD_PRELOAD": true, "LD_LIBRARY_PATH": true, "NODE_OPTIONS": true, "PYTHONPATH": true, "PYTHONSTARTUP": true,
	"GIT_DIR": true, "SANDBOXD_AGENT_SECRET": true,
}

func validVaultName(name string) bool {
	if name == "" || len(name) > 128 || reservedVaultNames[name] || strings.HasPrefix(name, "RUNTIMED_") {
		return false
	}
	for i, r := range name {
		switch {
		case r == '_', r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

const vaultNameRule = "name must use capital letters, digits and underscores, like OPENAI_API_KEY"

// vaultItemView loads the grants and writes the item.
func (s *Server) vaultItemView(w http.ResponseWriter, r *http.Request, code int, v *store.VaultItem) {
	grants, err := s.Store.VaultGrantsForOwner(r.Context(), tenantToken(r))
	if err != nil {
		writeV1Err(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	writeJSON(w, code, vaultView(v, grants[v.ID]))
}

// sealVaultValue encrypts a value into the item. 503 material when the host
// has no secrets key.
func (s *Server) sealVaultValue(v *store.VaultItem, value string) error {
	if s.Secrets == nil {
		return errors.New("the vault is not available on this engine (no secrets key)")
	}
	ct, nonce, err := s.Secrets.Seal([]byte(value))
	if err != nil {
		return err
	}
	v.ValueCiphertext, v.ValueNonce = ct, nonce
	return nil
}

// openVaultValue decrypts an item's value. Control-plane-only: the result
// goes to an app's processes or an allowed agent, never into a response.
func (s *Server) openVaultValue(v *store.VaultItem) (string, error) {
	if s.Secrets == nil {
		return "", errors.New("the vault is not available on this engine (no secrets key)")
	}
	pt, err := s.Secrets.Open(v.ValueCiphertext, v.ValueNonce)
	if err != nil {
		return "", err
	}
	return string(pt), nil
}

// v1ListVault — GET /v1/vault.
func (s *Server) v1ListVault(w http.ResponseWriter, r *http.Request) {
	owner := tenantToken(r)
	items, err := s.Store.ListVaultItems(r.Context(), owner)
	if err != nil {
		writeV1Err(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	grants, err := s.Store.VaultGrantsForOwner(r.Context(), owner)
	if err != nil {
		writeV1Err(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	out := make([]v1VaultItem, 0, len(items))
	for _, v := range items {
		out = append(out, vaultView(v, grants[v.ID]))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

type v1CreateVaultReq struct {
	Name        string `json:"name"`
	Value       string `json:"value"`
	Description string `json:"description"`
	Username    string `json:"username"`
	URL         string `json:"url"`
}

// v1CreateVaultItem — POST /v1/vault.
func (s *Server) v1CreateVaultItem(w http.ResponseWriter, r *http.Request) {
	var req v1CreateVaultReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeV1Err(w, http.StatusBadRequest, "invalid_request", "invalid json: "+err.Error())
		return
	}
	if !validVaultName(req.Name) {
		writeV1Err(w, http.StatusBadRequest, "invalid_request", vaultNameRule)
		return
	}
	if req.Value == "" {
		writeV1Err(w, http.StatusBadRequest, "invalid_request", "value is required")
		return
	}
	v := &store.VaultItem{ID: newULID(), OwnerToken: tenantToken(r), Name: req.Name,
		Description: req.Description, Username: req.Username, URL: req.URL}
	if err := s.sealVaultValue(v, req.Value); err != nil {
		writeV1Err(w, http.StatusServiceUnavailable, "internal", err.Error())
		return
	}
	if err := s.Store.CreateVaultItem(r.Context(), v); err != nil {
		if errors.Is(err, store.ErrConflict) {
			writeV1Err(w, http.StatusConflict, "conflict", "an item with this name already exists")
			return
		}
		writeV1Err(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	s.auditVault(r, "vault.create", v.Name, nil)
	writeJSON(w, http.StatusCreated, vaultView(v, nil))
}

type v1PatchVaultReq struct {
	Value       *string `json:"value"`
	Description *string `json:"description"`
	Username    *string `json:"username"`
	URL         *string `json:"url"`
}

// v1PatchVaultItem — PATCH /v1/vault/{name}.
func (s *Server) v1PatchVaultItem(w http.ResponseWriter, r *http.Request) {
	owner, name := tenantToken(r), r.PathValue("name")
	existing, err := s.Store.GetVaultItem(r.Context(), owner, name)
	if errors.Is(err, store.ErrNotFound) {
		writeV1Err(w, http.StatusNotFound, "not_found", "no such vault item")
		return
	}
	if err != nil {
		writeV1Err(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	var req v1PatchVaultReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeV1Err(w, http.StatusBadRequest, "invalid_request", "invalid json: "+err.Error())
		return
	}
	updated := *existing
	if req.Description != nil {
		updated.Description = *req.Description
	}
	if req.Username != nil {
		updated.Username = *req.Username
	}
	if req.URL != nil {
		updated.URL = *req.URL
	}
	if req.Value != nil {
		if *req.Value == "" {
			writeV1Err(w, http.StatusBadRequest, "invalid_request", "value cannot be empty")
			return
		}
		if err := s.sealVaultValue(&updated, *req.Value); err != nil {
			writeV1Err(w, http.StatusServiceUnavailable, "internal", err.Error())
			return
		}
	}
	if err := s.Store.UpdateVaultItem(r.Context(), owner, name, &updated); err != nil {
		writeV1Err(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	got, err := s.Store.GetVaultItem(r.Context(), owner, name)
	if err != nil {
		writeV1Err(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	s.auditVault(r, "vault.update", name, nil)
	if req.Value != nil {
		// Apps that use this item get the new value right away.
		s.pushRuntimeEnvForApps(r.Context(), s.vaultAppIDs(r, got.ID))
	}
	s.vaultItemView(w, r, http.StatusOK, got)
}

// v1DeleteVaultItem — DELETE /v1/vault/{name}.
func (s *Server) v1DeleteVaultItem(w http.ResponseWriter, r *http.Request) {
	owner, name := tenantToken(r), r.PathValue("name")
	var apps []string
	if v, err := s.Store.GetVaultItem(r.Context(), owner, name); err == nil {
		apps = s.vaultAppIDs(r, v.ID)
	}
	if err := s.Store.DeleteVaultItem(r.Context(), owner, name); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeV1Err(w, http.StatusNotFound, "not_found", "no such vault item")
			return
		}
		writeV1Err(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	s.auditVault(r, "vault.delete", name, nil)
	s.pushRuntimeEnvForApps(r.Context(), apps)
	w.WriteHeader(http.StatusNoContent)
}

// v1SetVaultAccess — PUT /v1/vault/{name}/access {apps, agents}: replaces
// who can use the item.
func (s *Server) v1SetVaultAccess(w http.ResponseWriter, r *http.Request) {
	owner, name := tenantToken(r), r.PathValue("name")
	v, err := s.Store.GetVaultItem(r.Context(), owner, name)
	if errors.Is(err, store.ErrNotFound) {
		writeV1Err(w, http.StatusNotFound, "not_found", "no such vault item")
		return
	}
	if err != nil {
		writeV1Err(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	var req v1VaultAccess
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeV1Err(w, http.StatusBadRequest, "invalid_request", "invalid json: "+err.Error())
		return
	}
	var grants []store.VaultGrant
	for _, id := range dedupe(req.Apps) {
		if _, err := s.Store.GetAppForOwner(r.Context(), id, owner); err != nil {
			writeV1Err(w, http.StatusBadRequest, "invalid_request", "no such app: "+id)
			return
		}
		grants = append(grants, store.VaultGrant{PrincipalKind: store.VaultPrincipalApp, PrincipalID: id})
	}
	for _, id := range dedupe(req.Agents) {
		if id != assistantID {
			if _, err := s.Store.GetAgentInstanceForOwner(r.Context(), id, owner); err != nil {
				writeV1Err(w, http.StatusBadRequest, "invalid_request", "no such agent: "+id)
				return
			}
		}
		grants = append(grants, store.VaultGrant{PrincipalKind: store.VaultPrincipalAgent, PrincipalID: id})
	}
	before := s.vaultAppIDs(r, v.ID)
	if err := s.Store.SetVaultGrants(r.Context(), v.ID, grants); err != nil {
		writeV1Err(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	s.auditVault(r, "vault.access", name, map[string]any{"apps": dedupe(req.Apps), "agents": dedupe(req.Agents)})
	// Apps added get the value; apps removed lose it.
	s.pushRuntimeEnvForApps(r.Context(), append(before, dedupe(req.Apps)...))
	s.vaultItemView(w, r, http.StatusOK, v)
}

// vaultAppIDs lists the apps on an item's allow list.
func (s *Server) vaultAppIDs(r *http.Request, itemID string) []string {
	grants, err := s.Store.VaultGrantsForOwner(r.Context(), tenantToken(r))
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

func dedupe(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// auditVault records a vault mutation: the item's name, never its value.
func (s *Server) auditVault(r *http.Request, action, name string, extra map[string]any) {
	detail := map[string]any{"name": name}
	for k, v := range extra {
		detail[k] = v
	}
	s.auditAction(r, audit.Entry{Action: action, Target: name, Detail: detail})
}
