package sandboxspec

import (
	"database/sql"
	"slices"
	"strings"
	"testing"

	"github.com/tastyeffectco/sandboxd/control-plane/internal/previewhost"
	"github.com/tastyeffectco/sandboxd/control-plane/internal/store"
)

func row() *store.Sandbox {
	return &store.Sandbox{
		ID:           "01TEST",
		Status:       "stopped",
		Image:        "sandboxd-base:0.3.0", // what it was CREATED from
		WorkspaceMnt: "/var/lib/sandboxd/workspaces/01TEST",
		Ports:        []int{3000},
		WebPort:      sql.NullInt64{Int64: 3000, Valid: true},
		Visibility:   "private",
	}
}

func TestBuildReproducesTheHardenedCreateFlags(t *testing.T) {
	s := Build(row(), Env{Image: "sandboxd-base:0.4.0", Network: "sandboxd_net", PreviewDomain: "example.test", PreviewEntrypoint: "web"})

	if s.Name != "s-01TEST" || s.Hostname != "s-01TEST" {
		t.Errorf("name/hostname = %q/%q", s.Name, s.Hostname)
	}
	// The point of recreation: the CURRENT image, not the row's old one.
	if s.Image != "sandboxd-base:0.4.0" {
		t.Errorf("image = %q, want the instance's current image", s.Image)
	}
	if !s.ReadOnly {
		t.Error("rootfs must stay read-only")
	}
	if len(s.CapDrop) != 1 || s.CapDrop[0] != "ALL" {
		t.Errorf("CapDrop = %v, want [ALL]", s.CapDrop)
	}
	if len(s.SecurityOpt) != 1 || s.SecurityOpt[0] != "no-new-privileges" {
		t.Errorf("SecurityOpt = %v", s.SecurityOpt)
	}
	if s.PidsLimit != 1024 {
		t.Errorf("PidsLimit = %d", s.PidsLimit)
	}
	// The workspace bind mount is what makes recreation safe.
	if len(s.Volumes) == 0 || !strings.HasSuffix(s.Volumes[0], ":/home/sandbox") {
		t.Errorf("volumes = %v, want the workspace mounted at /home/sandbox", s.Volumes)
	}
}

func TestBuildEmitsPreviewLabelsForStoredPorts(t *testing.T) {
	s := Build(row(), Env{Image: "img", PreviewDomain: "example.test", PreviewEntrypoint: "web"})
	joined := strings.Join(s.Labels, "\n")
	for _, want := range []string{"traefik.enable=true", "s-01TEST-3000", "example.test"} {
		if !strings.Contains(joined, want) {
			t.Errorf("labels missing %q\ngot: %s", want, joined)
		}
	}
}

func TestBuildAddsTheWebPortWhenMissingFromPorts(t *testing.T) {
	r := row()
	r.Ports = []int{8080}
	r.WebPort = sql.NullInt64{Int64: 3000, Valid: true}
	s := Build(r, Env{Image: "img", PreviewDomain: "d", PreviewEntrypoint: "web"})
	joined := strings.Join(s.Labels, "\n")
	if !strings.Contains(joined, "s-01TEST-3000") || !strings.Contains(joined, "s-01TEST-8080") {
		t.Errorf("both the requested and the web port need routers, got:\n%s", joined)
	}
}

func TestBuildPortlessSandboxGetsNoPreviewRouters(t *testing.T) {
	r := row()
	r.Ports = nil
	s := Build(r, Env{Image: "img", PreviewDomain: "d", PreviewEntrypoint: "web"})
	if strings.Contains(strings.Join(s.Labels, "\n"), "routers") {
		t.Errorf("a port-less sandbox must stay preview-less, got %v", s.Labels)
	}
}

func TestBuildPassesRuntimeAndDNSForGvisor(t *testing.T) {
	s := Build(row(), Env{Image: "img", Runtime: "runsc", DNSResolvConf: "/var/lib/sandboxd/gvisor-resolv.conf"})
	if s.Runtime != "runsc" {
		t.Errorf("Runtime = %q", s.Runtime)
	}
	if !strings.Contains(strings.Join(s.Volumes, "\n"), "/etc/resolv.conf:ro") {
		t.Errorf("gVisor needs the resolv.conf mount, got %v", s.Volumes)
	}
}

func TestBuildForwardsRuntimedEnv(t *testing.T) {
	s := Build(row(), Env{
		Image: "img", RuntimePreset: "node-express",
		AgentProxyURL: "http://sandboxd:9100", OpencodeZenPath: "zen",
	})
	joined := strings.Join(s.Env, "\n")
	for _, want := range []string{
		"RUNTIMED_RUNTIME_PRESET=node-express",
		"RUNTIMED_ANTHROPIC_PROXY=http://sandboxd:9100",
		"SANDBOXD_OPENCODE_ZEN_PATH=zen",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("env missing %q\ngot: %s", want, joined)
		}
	}
}

func TestNeedsRecreate(t *testing.T) {
	cases := []struct {
		name, container, current string
		want                     bool
	}{
		{"stale image after upgrade", "sandboxd-base:0.3.0", "sandboxd-base:0.4.0", true},
		{"already current", "sandboxd-base:0.4.0", "sandboxd-base:0.4.0", false},
		{"unknown container image", "", "sandboxd-base:0.4.0", false},
		{"unknown current image", "sandboxd-base:0.3.0", "", false},
	}
	for _, tc := range cases {
		if got := NeedsRecreate(tc.container, tc.current); got != tc.want {
			t.Errorf("%s: NeedsRecreate(%q,%q) = %v, want %v", tc.name, tc.container, tc.current, got, tc.want)
		}
	}
}

func TestPreviewLabelsStale(t *testing.T) {
	rule := func(host string) map[string]string {
		return map[string]string{
			"sandboxd.managed":                            "true",
			"traefik.http.routers.s-01A-3000.rule":        "Host(`s-01A-3000.preview." + host + "`)",
			"traefik.http.routers.s-01A-3000.entrypoints": "web",
		}
	}
	cases := []struct {
		name   string
		labels map[string]string
		domain string
		want   bool
	}{
		{"same domain", rule("old.example"), "old.example", false},
		{"domain changed", rule("old.example"), "new.example", true},
		{"changed to org subdomain", rule("1.2.3.4.sslip.io"), "san.sandboxd.io", true},
		{"no routers (worker)", map[string]string{"sandboxd.managed": "true"}, "new.example", false},
		{"no domain configured", rule("old.example"), "", false},
		{"nil labels", nil, "x.example", false},
	}
	for _, c := range cases {
		if got := PreviewLabelsStale(c.labels, previewhost.Scheme{Domain: c.domain}); got != c.want {
			t.Errorf("%s: PreviewLabelsStale = %v; want %v", c.name, got, c.want)
		}
	}
	// Switching host style or tag re-labels too: the old nested router does
	// not serve the flat host, and a flat router of another tag is stale.
	flat := previewhost.Scheme{Domain: "old.example", Style: previewhost.StyleFlat, Tag: "eu1"}
	if !PreviewLabelsStale(rule("old.example"), flat) {
		t.Error("nested labels under a flat scheme: want stale")
	}
	flatRule := map[string]string{"traefik.http.routers.s-01A-3000.rule": "Host(`s-01A-3000--eu1.old.example`)"}
	if PreviewLabelsStale(flatRule, flat) {
		t.Error("flat labels matching the scheme: want fresh")
	}
	if !PreviewLabelsStale(flatRule, previewhost.Scheme{Domain: "old.example", Style: previewhost.StyleFlat, Tag: "eu2"}) {
		t.Error("flat labels of another tag: want stale")
	}
}

// The container carries its own public preview URL (for Expo Go), matching the
// API's preview_url; a preview-less sandbox carries none.
func TestBuildPassesPreviewURL(t *testing.T) {
	e := Env{Image: "img", PreviewDomain: "example.test", PreviewTLS: true, PublicHTTPPort: "443"}
	if env := Build(row(), e).Env; !slices.Contains(env, "RUNTIMED_PREVIEW_URL=https://s-01TEST-3000.preview.example.test") {
		t.Errorf("preview URL env missing: %v", env)
	}

	sb := row()
	sb.WebPort = sql.NullInt64{Int64: 4321, Valid: true}
	desktop := Env{Image: "img", PreviewDomain: "localhost", PublicHTTPPort: "8080"}
	if got := PreviewURL(sb, desktop); got != "http://s-01TEST-4321.preview.localhost:8080" {
		t.Errorf("desktop preview URL = %q", got)
	}

	worker := row()
	worker.Ports = nil
	if strings.Contains(strings.Join(Build(worker, e).Env, "\n"), "RUNTIMED_PREVIEW_URL") {
		t.Error("a preview-less sandbox must not get a preview URL")
	}
}

func TestPreviewURLStale(t *testing.T) {
	env := []string{"PATH=/bin", "RUNTIMED_PREVIEW_URL=http://s-A-3000.preview.ex.test"}
	cases := []struct {
		name string
		env  []string
		want string
		out  bool
	}{
		{"same URL", env, "http://s-A-3000.preview.ex.test", false},
		{"scheme changed", env, "https://s-A-3000.preview.ex.test", true},
		{"no preview now", env, "", false},
		{"created before the env existed", []string{"PATH=/bin"}, "http://s-A-3000.preview.ex.test", false},
	}
	for _, c := range cases {
		if got := PreviewURLStale(c.env, c.want); got != c.out {
			t.Errorf("%s: got %v want %v", c.name, got, c.out)
		}
	}
}
