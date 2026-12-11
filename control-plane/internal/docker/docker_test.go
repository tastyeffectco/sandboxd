package docker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeDocker writes a stand-in for the docker CLI: it records its arguments
// (one per line) and answers with the given stdout, stderr and exit code.
func fakeDocker(t *testing.T, stdout, stderr string, code int) (*Client, func() []string) {
	t.Helper()
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > " + argsFile + "\n" +
		"printf '%s' '" + stdout + "'\nprintf '%s' '" + stderr + "' >&2\nexit " + string(rune('0'+code)) + "\n"
	bin := filepath.Join(dir, "docker")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return &Client{Bin: bin}, func() []string {
		b, _ := os.ReadFile(argsFile)
		return strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	}
}

func TestRunBuildsTheHardenedCommandAndReturnsTheShortID(t *testing.T) {
	c, args := fakeDocker(t, "0123456789abcdef0123\n", "", 0)
	id, err := c.Run(context.Background(), RunSpec{
		Name: "s-1", Network: "sandboxd_net", ReadOnly: true, CapDrop: []string{"ALL"},
		SecurityOpt: []string{"no-new-privileges"}, PidsLimit: 1024, Memory: "4g",
		Env: []string{"A=1"}, Volumes: []string{"/ws:/home/sandbox"}, Image: "base:1", Cmd: []string{"runtimed"},
	})
	if err != nil || id != "0123456789ab" {
		t.Fatalf("id %q err %v", id, err)
	}
	want := []string{"run", "-d", "--name", "s-1", "--network", "sandboxd_net", "--read-only", "--cap-drop=ALL",
		"--security-opt=no-new-privileges", "--memory=4g", "--pids-limit=1024", "--env", "A=1",
		"-v", "/ws:/home/sandbox", "base:1", "runtimed"}
	if got := args(); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("args\n got %q\nwant %q", got, want)
	}
}

func TestRunNeedsAnImage(t *testing.T) {
	c, _ := fakeDocker(t, "", "", 0)
	if _, err := c.Run(context.Background(), RunSpec{Name: "s-1"}); err == nil {
		t.Fatal("want an error without an image")
	}
}

func TestMissingContainersAreRecognisedInEveryWording(t *testing.T) {
	for _, msg := range []string{
		"Error response from daemon: No such object: s-1",
		"Error: no such object: s-1",
		"Error response from daemon: no such container: s-1",
	} {
		c, _ := fakeDocker(t, "", msg, 1)
		if _, err := c.Inspect(context.Background(), "s-1"); !errors.Is(err, ErrNotFound) {
			t.Errorf("Inspect with %q: %v, want ErrNotFound", msg, err)
		}
		if err := c.Remove(context.Background(), "s-1"); err != nil {
			t.Errorf("Remove of a missing container should succeed, got %v", err)
		}
	}
	c, _ := fakeDocker(t, "", "permission denied while trying to connect", 1)
	if _, err := c.Inspect(context.Background(), "s-1"); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("a daemon error is not a missing container: %v", err)
	}
}

func TestInspectParsesTheBridgeIP(t *testing.T) {
	c, _ := fakeDocker(t, `{"NetworkSettings":{"Networks":{"sandboxd_net":{"IPAddress":"172.18.0.4"}}}}`, "", 0)
	cj, err := c.Inspect(context.Background(), "s-1")
	if err != nil || cj.BridgeIP() != "172.18.0.4" {
		t.Fatalf("bridge ip %v err %v", cj, err)
	}
}

func TestBridgeIPPrefersTheTopLevelAddressThenTheDefaultBridge(t *testing.T) {
	var cj ContainerJSON
	if cj.BridgeIP() != "" {
		t.Fatal("no network yet should give an empty ip")
	}
	cj.NetworkSettings.Networks = map[string]*NetworkEndpointInfo{"other": {IPAddress: "10.0.0.2"}, "bridge": {IPAddress: "172.17.0.2"}}
	if got := cj.BridgeIP(); got != "172.17.0.2" {
		t.Fatalf("got %q, want the default bridge", got)
	}
	cj.NetworkSettings.IPAddress = "172.17.0.9"
	if got := cj.BridgeIP(); got != "172.17.0.9" {
		t.Fatalf("got %q, want the top-level address", got)
	}
}

func TestListByNamePrefix(t *testing.T) {
	c, args := fakeDocker(t, "s-1\n s-2 \n\n", "", 0)
	names, err := c.ListByNamePrefix(context.Background(), "s-")
	if err != nil || strings.Join(names, ",") != "s-1,s-2" {
		t.Fatalf("names %q err %v", names, err)
	}
	if got := strings.Join(args(), " "); !strings.Contains(got, "--filter name=^s-") {
		t.Fatalf("args %q", got)
	}
}
