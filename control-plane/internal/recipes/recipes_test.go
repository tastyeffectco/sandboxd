package recipes

import (
	"strings"
	"testing"

	"github.com/tastyeffectco/sandboxd/control-plane/internal/manifest"
)

func TestAllLoadAndValidate(t *testing.T) {
	all, err := All()
	if err != nil {
		t.Fatalf("registry failed to load/validate: %v", err)
	}
	if len(all) < 10 {
		t.Fatalf("expected >=10 recipes, got %d", len(all))
	}
	for _, r := range all {
		if r.ID == "" || r.DisplayName == "" || r.SuggestedManifest == "" {
			t.Errorf("recipe %q missing required fields", r.ID)
		}
		// every suggested_manifest must validate (the contribution gate)
		res := manifest.Validate([]byte(r.SuggestedManifest))
		if !res.Valid {
			t.Errorf("recipe %q manifest invalid: %v", r.ID, res.Errors)
			continue
		}
		// The real contract is web.port == 3000 (the field) — the command may
		// declare the port many ways (:3000, --port=3000, PORT=3000, or in code).
		if res.Effective == nil || res.Effective.Web == nil || res.Effective.Web.Port != 3000 {
			t.Errorf("recipe %q must declare web.port 3000; got %+v", r.ID, res.Effective)
		}
		// A node recipe with a single framework binary should guard on it (the
		// fragile `[ -d node_modules ]` reinstalls forever after an interrupted
		// install). Stacks with no single bin (bun/hono) may use the dir guard.
	}
}

// Install-guard invariant: a recipe that installs node deps must guard on the
// framework BINARY (`[ -x node_modules/.bin/<tool> ]`), never `[ -d node_modules ]`
// (true even for an empty dir pnpm leaves behind → install skipped → binary missing).
// Exceptions: stacks with no single stable binary.
func TestNodeRecipesGuardOnBinary(t *testing.T) {
	exceptions := map[string]bool{"bun": true, "hono": true} // no single stable local bin
	all, err := All()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range all {
		if strings.Contains(r.SuggestedManifest, "[ -d node_modules ]") && !exceptions[r.ID] {
			t.Errorf("recipe %q uses the fragile `[ -d node_modules ]` guard; use `[ -x node_modules/.bin/<tool> ]`", r.ID)
		}
	}
}

func TestMatch(t *testing.T) {
	cases := []struct {
		name string
		deps []string
		file string // single config file present ("" = none)
		req  string // requirements/pyproject text ("" = none)
		want string // recipe id expected to match
	}{
		{"nextjs", []string{"next", "react"}, "", "", "nextjs"},
		{"react-vite", []string{"vite", "react"}, "", "", "react-vite"},
		{"vite-vue", []string{"vite", "vue"}, "", "", "vite-vue"},
		{"astro", []string{"astro"}, "", "", "astro"},
		{"docusaurus", []string{"@docusaurus/core"}, "", "", "docusaurus"},
		{"gatsby", []string{"gatsby"}, "", "", "gatsby"},
		{"nuxt", []string{"nuxt"}, "", "", "nuxt"},
		{"sveltekit", []string{"@sveltejs/kit"}, "", "", "sveltekit"},
		{"remix", []string{"@remix-run/dev"}, "", "", "remix-vite"},
		{"eleventy by config", nil, ".eleventy.js", "", "eleventy"},
		// new extended stacks
		{"angular", []string{"@angular/core"}, "", "", "angular"},
		{"nestjs", []string{"@nestjs/core"}, "", "", "nestjs"},
		{"solidstart", []string{"@solidjs/start"}, "", "", "solidstart"},
		{"qwik", []string{"@builder.io/qwik-city"}, "", "", "qwik"},
		{"hono node", []string{"hono", "@hono/node-server"}, "", "", "hono"},
		{"directus", []string{"directus"}, "", "", "directus"},
		{"n8n", []string{"n8n"}, "", "", "n8n"},
		{"strapi", []string{"@strapi/strapi"}, "", "", "strapi"},
		{"payload", []string{"payload"}, "", "", "payload"},
		{"ghost", []string{"ghost"}, "", "", "ghost"},
		{"tanstack-start", []string{"@tanstack/react-start", "vite", "react"}, "", "", "tanstack-start"},
		{"astro-node-server", []string{"astro", "@astrojs/node"}, "", "", "astro-node-server"},
		{"storybook by config", nil, ".storybook/main.ts", "", "storybook"},
		{"bun by lockfile", nil, "bun.lockb", "", "bun"},
		{"django by manage.py", nil, "manage.py", "", "django"},
		// Python recipes via requirements_contains
		{"flask", nil, "", "Flask==3.0\ngunicorn", "flask"},
		{"streamlit", nil, "", "streamlit==1.38", "streamlit"},
		{"gradio", nil, "", "gradio>=4", "gradio"},
		{"jupyter", nil, "", "jupyterlab", "jupyter"},
		{"dash", nil, "", "dash\nplotly", "dash"},
		{"python-asgi litestar", nil, "", "litestar\nuvicorn", "python-asgi"},
		{"python-asgi starlette", nil, "", "starlette", "python-asgi"},
		{"nicegui", nil, "", "nicegui==2.0", "nicegui"},
		{"sanic", nil, "", "sanic>=24", "sanic"},
		{"react-router", []string{"@react-router/dev", "vite", "react"}, "", "", "react-router"},
		{"fasthtml", nil, "", "python-fasthtml", "fasthtml"},
		{"slidev by config", []string{"@slidev/cli"}, "", "", "slidev"},
		{"chainlit", nil, "", "chainlit", "chainlit"},
		{"drizzle-sqlite", []string{"drizzle-orm", "better-sqlite3", "tsx"}, "", "", "drizzle-sqlite"},
		{"expo", []string{"expo", "react-native", "react"}, "", "", "expo"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			deps := map[string]bool{}
			for _, d := range c.deps {
				deps[d] = true
			}
			exists := func(p string) bool { return c.file != "" && p == c.file }
			matched, err := Match(deps, exists, c.req)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, m := range matched {
				if m.Recipe.ID == c.want {
					found = true
				}
			}
			if !found {
				var ids []string
				for _, m := range matched {
					ids = append(ids, m.Recipe.ID)
				}
				t.Errorf("expected %q in matches, got %v", c.want, ids)
			}
		})
	}
}

// n8n: tagged service+sqlite_app+heavy_install, dep-detected, and NOT suggested for
// an empty app (no n8n signal).
func TestN8nRecipe(t *testing.T) {
	all, err := All()
	if err != nil {
		t.Fatal(err)
	}
	var n8n *Recipe
	for i := range all {
		if all[i].ID == "n8n" {
			n8n = &all[i]
		}
	}
	if n8n == nil {
		t.Fatal("no n8n recipe")
	}
	has := func(tag string) bool {
		for _, x := range n8n.Tags {
			if x == tag {
				return true
			}
		}
		return false
	}
	for _, tag := range []string{"service", "sqlite_app", "heavy_install", "first_boot_slow"} {
		if !has(tag) {
			t.Errorf("n8n missing tag %q (have %v)", tag, n8n.Tags)
		}
	}
	if res := manifest.Validate([]byte(n8n.SuggestedManifest)); !res.Valid {
		t.Errorf("n8n manifest invalid: %v", res.Errors)
	}
	// detected for a package.json with the n8n dep
	if m, _ := Match(map[string]bool{"n8n": true}, func(string) bool { return false }, ""); !hasRecipe(m, "n8n") {
		t.Error("n8n should be detected via the n8n dependency")
	}
	// NOT suggested for an empty app (no deps, no files, no requirements)
	if m, _ := Match(map[string]bool{}, func(string) bool { return false }, ""); hasRecipe(m, "n8n") {
		t.Error("n8n must NOT be suggested for an empty app (no n8n signal)")
	}
}

func hasRecipe(m []Matched, id string) bool {
	for _, x := range m {
		if x.Recipe.ID == id {
			return true
		}
	}
	return false
}

// react-vite must NOT match a Next.js / Remix / Astro app (exclude_deps).
func TestMatchExcludes(t *testing.T) {
	deps := map[string]bool{"vite": true, "react": true, "next": true}
	matched, _ := Match(deps, func(string) bool { return false }, "")
	for _, m := range matched {
		if m.Recipe.ID == "react-vite" {
			t.Error("react-vite must be excluded when next is present")
		}
	}
}

// TanStack Start (vite+react+@tanstack/react-start) must detect as tanstack-start and
// NOT fall through to react-vite (which would mislabel an SSR/server framework).
func TestTanStackBeatsReactVite(t *testing.T) {
	deps := map[string]bool{"vite": true, "react": true, "@tanstack/react-start": true}
	matched, _ := Match(deps, func(string) bool { return false }, "")
	if !hasRecipe(matched, "tanstack-start") {
		t.Error("@tanstack/react-start must match tanstack-start")
	}
	if hasRecipe(matched, "react-vite") {
		t.Error("react-vite must be excluded when @tanstack/react-start is present")
	}
}

// React Router framework mode (@react-router/dev, vite+react) must detect as
// react-router and NOT fall through to react-vite (SPA) — RR7/8 is SSR.
func TestReactRouterBeatsReactVite(t *testing.T) {
	deps := map[string]bool{"vite": true, "react": true, "@react-router/dev": true}
	matched, _ := Match(deps, func(string) bool { return false }, "")
	if !hasRecipe(matched, "react-router") {
		t.Error("@react-router/dev must match react-router")
	}
	if hasRecipe(matched, "react-vite") {
		t.Error("react-vite must be excluded when @react-router/dev is present")
	}
}

// slidev carries the standalone-vite.config allowedHosts snippet.
func TestSlidevHasConfigSnippet(t *testing.T) {
	matched, _ := Match(map[string]bool{"@slidev/cli": true}, func(string) bool { return false }, "")
	var s *Recipe
	for i := range matched {
		if matched[i].Recipe.ID == "slidev" {
			s = &matched[i].Recipe
		}
	}
	if s == nil {
		t.Fatal("slidev not matched")
	}
	if len(s.ConfigSnippets) == 0 || !strings.Contains(s.ConfigSnippets[0].Note, "allowedHosts") {
		t.Errorf("slidev should carry an allowedHosts config_snippet: %+v", s.ConfigSnippets)
	}
}
