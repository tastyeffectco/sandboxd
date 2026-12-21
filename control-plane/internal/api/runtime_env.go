// runtime_env.go — the environment an app's own processes get: the Vault
// items the person allowed for the app ("injected", docs/vault.md) and the
// app's config entries with a runtime access policy. The control plane
// computes it and pushes it to the app's runtimed (PUT /env over the
// workspace socket), which keeps it in memory and restarts the web and
// worker processes when it changed. Coding-agent tasks never get it.
//
// Pushed when a sandbox is created, after a wake, and whenever the allow
// list, an item's value or a runtime-access config entry changes. A failed
// push is logged (app id only, never a value) and never fails the request.
package api

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/tastyeffectco/sandboxd/control-plane/internal/store"
)

// runtimeEnvReadyWait bounds how long a push waits for a fresh sandbox's
// runtimed to answer on its socket.
var runtimeEnvReadyWait = 2 * time.Minute

// appRuntimeEnv computes the environment for an app's web and worker
// processes: every Vault item granted to the app, then the app's own config
// entries whose access_policy is runtime_access or both (sensitive ones
// decrypted). An app's own entry wins over a Vault item of the same name.
func (s *Server) appRuntimeEnv(ctx context.Context, app *store.App) (map[string]string, error) {
	env := map[string]string{}
	items, err := s.Store.VaultItemsForPrincipal(ctx, app.OwnerToken, store.VaultPrincipalApp, app.ID)
	if err != nil {
		return nil, err
	}
	for _, v := range items {
		value, err := s.openVaultValue(v)
		if err != nil {
			return nil, errors.New("could not decrypt vault item " + v.Name)
		}
		env[v.Name] = value
	}
	cfg, err := s.Store.ListAppConfig(ctx, app.ID)
	if err != nil {
		return nil, err
	}
	for _, c := range cfg {
		if !configReachesRuntime(c.AccessPolicy) || !validEnvVarName(c.Key) {
			continue
		}
		value, err := s.effectiveConfigValue(c, nil)
		if err != nil {
			return nil, errors.New("could not decrypt config entry " + c.Key)
		}
		env[c.Key] = value
	}
	return env, nil
}

func configReachesRuntime(policy string) bool {
	return policy == "runtime_access" || policy == "both"
}

// validEnvVarName: a config key an app can get as an environment variable.
func validEnvVarName(k string) bool {
	if k == "" || len(k) > 256 {
		return false
	}
	for i, r := range k {
		switch {
		case r == '_', r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

// pushRuntimeEnvForApps pushes the environment to each app's running
// sandbox, in the background; the caller's request never waits or fails.
func (s *Server) pushRuntimeEnvForApps(ctx context.Context, appIDs []string) {
	if s.Loopback == nil { // no workspaces on this server (tests): nothing to reach
		return
	}
	for _, id := range dedupe(appIDs) {
		go s.pushAppRuntimeEnv(context.WithoutCancel(ctx), id)
	}
}

// pushAppRuntimeEnv pushes an app's environment to its current sandbox when
// that sandbox is running. Logged, never fatal.
func (s *Server) pushAppRuntimeEnv(ctx context.Context, appID string) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	sb, err := s.Store.CurrentSandboxForApp(ctx, appID)
	if err != nil || sb.Status != "running" {
		return
	}
	if err := s.sendRuntimeEnv(ctx, appID, sb.ID); err != nil {
		s.Log.Warn("vault: could not update an app's environment", "app_id", appID, "sandbox_id", sb.ID, "err", err.Error())
	}
}

// PushRuntimeEnvWhenReady pushes a sandbox's app environment as soon as its
// runtimed answers (a fresh container takes a few seconds to boot). It
// returns at once; the push runs in the background. No-op for a sandbox
// without an app.
func (s *Server) PushRuntimeEnvWhenReady(sb *store.Sandbox) {
	if sb == nil || !sb.AppID.Valid || sb.AppID.String == "" || s.Loopback == nil {
		return
	}
	appID, sandboxID := sb.AppID.String, sb.ID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), runtimeEnvReadyWait)
		defer cancel()
		client := s.runtimeClientFor(sandboxID)
		for {
			if _, err := client.Status(ctx); err == nil {
				break
			}
			select {
			case <-ctx.Done():
				s.Log.Warn("vault: the app's workspace did not answer; its environment was not updated", "app_id", appID, "sandbox_id", sandboxID)
				return
			case <-time.After(time.Second):
			}
		}
		if err := s.sendRuntimeEnv(ctx, appID, sandboxID); err != nil {
			s.Log.Warn("vault: could not update an app's environment", "app_id", appID, "sandbox_id", sandboxID, "err", err.Error())
		}
	}()
}

// sendRuntimeEnv computes and pushes one app's environment to one sandbox.
func (s *Server) sendRuntimeEnv(ctx context.Context, appID, sandboxID string) error {
	app, err := s.Store.GetApp(ctx, appID)
	if err != nil {
		return err
	}
	env, err := s.appRuntimeEnv(ctx, app)
	if err != nil {
		return err
	}
	if err := s.runtimeClientFor(sandboxID).SetEnv(ctx, env); err != nil {
		// Only the names ever reach a log line.
		return errors.New(strings.TrimSpace(err.Error()))
	}
	return nil
}

// runtimeSocket is the path of a sandbox's runtimed socket (for tests that
// stand in a runtimed).
func (s *Server) runtimeSocket(sandboxID string) string {
	_, mnt := s.Loopback.Paths(sandboxID)
	return filepath.Join(mnt, ".runtimed", "sock")
}
