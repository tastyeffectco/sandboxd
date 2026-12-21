package main

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"sort"
	"strings"
	"sync"
)

// envOverlay is the environment the control plane injects into the app's own
// processes (web and workers): the Vault items the person allowed for this app
// and its runtime-access config entries. It lives in memory only — never on
// disk, never in runtimed's own environment — so a coding-agent task (which
// builds its environment from os.Environ) never sees it.
type envOverlay struct {
	mu   sync.Mutex
	vars map[string]string
}

// set replaces the overlay and reports whether anything changed.
func (e *envOverlay) set(vars map[string]string) bool {
	if e == nil {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if maps.Equal(e.vars, vars) && (e.vars != nil || len(vars) == 0) {
		return false
	}
	e.vars = maps.Clone(vars)
	if e.vars == nil {
		e.vars = map[string]string{}
	}
	return true
}

// snapshot returns a copy of the overlay (nil-safe: an empty map).
func (e *envOverlay) snapshot() map[string]string {
	if e == nil {
		return map[string]string{}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return maps.Clone(e.vars)
}

// names lists the overlay's variable names, sorted (for logs: never values).
func (e *envOverlay) names() []string {
	vars := e.snapshot()
	out := make([]string, 0, len(vars))
	for k := range vars {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// validEnvName: what can be injected as an environment variable.
func validEnvName(k string) bool {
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

// handleSetEnv — PUT /env {"env": {"NAME": "value"}}: replaces the injected
// environment. When it changed while the app's processes run, they are
// restarted so they pick it up. The values are never logged.
func (a *app) handleSetEnv(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Env map[string]string `json:"env"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	for k, v := range req.Env {
		if !validEnvName(k) || strings.ContainsRune(v, 0) {
			http.Error(w, "invalid environment variable name: "+k, http.StatusBadRequest)
			return
		}
	}
	if a.env == nil {
		a.env = &envOverlay{}
	}
	changed := a.env.set(req.Env)
	restarted := false
	if changed {
		a.log.Info("injected environment changed", "names", a.env.names())
		restarted = a.restartAppProcesses()
	}
	writeJSON(w, http.StatusOK, map[string]any{"changed": changed, "restarted": restarted})
}

// restartAppProcesses re-runs the web process and every worker with their
// current commands (the same path as a run-settings change), so a new
// environment reaches them. Reports whether any process was running.
func (a *app) restartAppProcesses() bool {
	any := false
	for _, p := range a.appProcesses() {
		p.mu.Lock()
		command, restart, live := p.command, p.restartAfterTask, p.supervising || p.running
		p.mu.Unlock()
		if !live {
			continue
		}
		any = true
		a.log.Info("restarting process for its new environment", "process", p.name)
		p.replace(a.supervisorContext(), command, restart)
	}
	return any
}

func (a *app) appProcesses() []*process {
	var out []*process
	if a.web != nil {
		out = append(out, a.web)
	}
	return append(out, a.workers...)
}
