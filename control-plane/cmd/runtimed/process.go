package main

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// After maxFastFails consecutive fast failures the supervisor stops
// restarting (a hopelessly broken process — reported down, not crash-looped).
const (
	maxFastFails = 5
	maxBackoff   = 30 * time.Second
)

// Variables so tests can run the supervisor quickly.
var (
	// A run shorter than this counts as a fast failure.
	fastFailWindow = 10 * time.Second
	// The first backoff; it doubles with each consecutive fast failure.
	backoffUnit = time.Second
)

// process supervises one long-running child — the web dev server OR a
// background worker. One child is kept running, restarted with exponential
// backoff on unexpected exit, and abandoned after repeated fast failures.
// (Generalized from the original single dev-server supervisor so an app's
// manifest can declare a web process and/or workers.)
type process struct {
	name    string // "web" or the worker's name
	kind    string // "web" | "worker"
	appDir  string
	command string // shell command, run via `bash -lc`
	logPath string
	log     *slog.Logger

	restartAfterTask bool // bounce this process after each task (manifest restart_after_task)
	// env is the environment the control plane injects (Vault items and
	// runtime-access config); nil for none. Shared by all of an app's processes.
	env *envOverlay

	mu          sync.Mutex
	proc        *os.Process
	running     bool
	restarts    int
	supervising bool // a supervise loop owns this process
	// replaced: replace() swapped the command and stopped the child on
	// purpose; that exit is not a failure. wake ends a backoff early.
	replaced bool
	wake     chan struct{}
}

func newProcess(name, kind, appDir, command, logPath string, log *slog.Logger) *process {
	return &process{name: name, kind: kind, appDir: appDir, command: command, logPath: logPath,
		log: log.With("process", name, "kind", kind), wake: make(chan struct{}, 1)}
}

// supervise is the process's whole lifecycle; it runs until ctx is cancelled
// (runtimed shutdown) or the child keeps failing fast.
func (p *process) supervise(ctx context.Context) {
	p.mu.Lock()
	p.supervising = true
	p.mu.Unlock()
	fastFails := 0
	for {
		if ctx.Err() != nil {
			p.quit()
			return
		}
		start := time.Now()
		p.runOnce()
		if ctx.Err() != nil {
			p.quit() // intentional shutdown — do not restart
			return
		}
		p.mu.Lock()
		p.restarts++
		restarts := p.restarts
		replaced := p.replaced
		p.replaced = false
		p.mu.Unlock()
		if replaced {
			// Stopped to run a new command: run it now, with a fresh count.
			p.drainWake()
			fastFails = 0
			continue
		}
		if time.Since(start) < fastFailWindow {
			fastFails++
		} else {
			fastFails = 0
		}
		if fastFails >= maxFastFails {
			// Give up under the lock replace() checks, so a new command
			// that arrives now starts a new supervisor instead of being lost.
			p.mu.Lock()
			if p.replaced {
				p.replaced = false
				p.mu.Unlock()
				p.drainWake()
				fastFails = 0
				continue
			}
			p.supervising = false
			p.mu.Unlock()
			p.log.Error("process failing repeatedly — giving up until next start", "restarts", restarts)
			return
		}
		delay := backoff(fastFails)
		p.log.Warn("process exited; restarting after backoff", "delay", delay.String(), "restarts", restarts)
		select {
		case <-time.After(delay):
		case <-p.wake: // a new command arrived while waiting: run it now
			p.mu.Lock()
			p.replaced = false
			p.mu.Unlock()
			fastFails = 0
		case <-ctx.Done():
			p.quit()
			return
		}
	}
}

func (p *process) quit() {
	p.mu.Lock()
	p.supervising = false
	p.mu.Unlock()
}

func (p *process) drainWake() {
	select {
	case <-p.wake:
	default:
	}
}

// runOnce starts the child, records it live, and blocks until it exits.
func (p *process) runOnce() {
	// `bash -lc` so the login PATH (pnpm, node, …) is in scope.
	p.mu.Lock()
	command := p.command
	p.mu.Unlock()
	cmd := exec.Command("bash", "-lc", command)
	cmd.Dir = p.appDir
	cmd.Env = appEnv(os.Environ(), p.env.snapshot())
	// Own process group so the whole `bash → … ` tree can be signalled as a unit.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if f, err := os.Create(p.logPath); err == nil {
		cmd.Stdout, cmd.Stderr = f, f
		defer f.Close()
	} else {
		p.log.Warn("process log file", "path", p.logPath, "err", err.Error())
	}
	if err := cmd.Start(); err != nil {
		p.log.Error("process start failed", "err", err.Error())
		return
	}
	p.mu.Lock()
	p.proc = cmd.Process
	p.running = true
	p.mu.Unlock()
	p.log.Info("process started", "pid", cmd.Process.Pid)

	_ = cmd.Wait()

	p.mu.Lock()
	p.proc = nil
	p.running = false
	p.mu.Unlock()
	p.log.Info("process exited")
}

// appEnv is the environment of the app's own processes (web and workers):
// runtimed's, plus EXPO_PACKAGER_PROXY_URL set to the sandbox's public preview
// URL (RUNTIMED_PREVIEW_URL, from the control plane). Expo's dev server then
// puts that URL in the manifest it gives Expo Go, so a phone loads the app
// through the preview route instead of an internal address. Set for every app,
// not only the expo preset, so imported Expo projects work too; nothing else
// reads it. A value already in the environment wins.
//
// injected is the environment the control plane pushed (PUT /env: the Vault
// items allowed for this app and its runtime-access config). It is added
// last and replaces a same-named variable, since the person set it on purpose.
func appEnv(base []string, injected map[string]string) []string {
	var preview string
	hasProxy := false
	for _, kv := range base {
		if strings.HasPrefix(kv, "EXPO_PACKAGER_PROXY_URL=") {
			hasProxy = true
		}
		if v, ok := strings.CutPrefix(kv, "RUNTIMED_PREVIEW_URL="); ok {
			preview = v
		}
	}
	out := append([]string(nil), base...)
	if preview != "" && !hasProxy {
		out = append(out, "EXPO_PACKAGER_PROXY_URL="+preview)
	}
	if len(injected) == 0 {
		return out
	}
	kept := out[:0]
	for _, kv := range out {
		name, _, _ := strings.Cut(kv, "=")
		if _, replaced := injected[name]; !replaced {
			kept = append(kept, kv)
		}
	}
	names := make([]string, 0, len(injected))
	for k := range injected {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		kept = append(kept, k+"="+injected[k])
	}
	return kept
}

// stop terminates the child's process group: SIGTERM, then SIGKILL if it has
// not exited within the grace window.
func (p *process) stop() {
	p.mu.Lock()
	proc := p.proc
	p.mu.Unlock()
	if proc == nil {
		return
	}
	pgid := proc.Pid // == process group id (Setpgid made it the leader)
	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	for i := 0; i < 50; i++ { // up to ~5s
		time.Sleep(100 * time.Millisecond)
		p.mu.Lock()
		running := p.running
		p.mu.Unlock()
		if !running {
			return
		}
	}
	p.log.Warn("process did not exit on SIGTERM; sending SIGKILL")
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
}

// replace swaps the start command and restarts the child with it. A supervisor
// that gave up after repeated fast failures is started again, so a fixed
// command gets a fresh chance.
func (p *process) replace(ctx context.Context, command string, restartAfterTask bool) {
	p.mu.Lock()
	p.command = command
	p.restartAfterTask = restartAfterTask
	supervising := p.supervising
	if supervising {
		p.replaced = true
	} else {
		p.supervising = true // claimed here, so two replaces start one supervisor
	}
	p.mu.Unlock()
	if supervising {
		// The supervisor runs the new command at once: after this stop, or
		// right away if it was waiting out a backoff.
		select {
		case p.wake <- struct{}{}:
		default:
		}
		p.stop()
		return
	}
	go p.supervise(ctx)
}

// snapshot returns the current process state for GET /status.
func (p *process) snapshot() (pid, restarts int, running bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.proc != nil {
		pid = p.proc.Pid
	}
	return pid, p.restarts, p.running
}

// backoff is exponential in the consecutive-fast-failure count, capped.
func backoff(fastFails int) time.Duration {
	if fastFails < 1 {
		fastFails = 1
	}
	d := backoffUnit << (fastFails - 1)
	if d <= 0 || d > maxBackoff {
		return maxBackoff
	}
	return d
}
