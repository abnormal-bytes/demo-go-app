package main

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// These tests generate real services, so they need git, Go and network access
// (go mod tidy). They run with `make clone-test` (CLONE_E2E=1) and in CI.
func requireE2E(t *testing.T) {
	t.Helper()
	if os.Getenv("CLONE_E2E") == "" {
		t.Skip("set CLONE_E2E=1 (make clone-test) to generate and build sample services")
	}
}

func baseOptions(t *testing.T, name string, deps []string) Options {
	t.Helper()
	return Options{
		Name:       name,
		Deps:       deps,
		Source:     filepath.Join("..", ".."),
		Dir:        filepath.Join(t.TempDir(), "out"),
		Visibility: "private",
		Verify:     true,
		AllowDirty: true, // a developer's checkout may be mid-change; CI's is clean
	}
}

func TestCloneVariantsBuildAndPass(t *testing.T) {
	requireE2E(t)

	tests := []struct {
		name string
		deps []string
		has  []string // paths that must exist
		not  []string // paths that must not
		text map[string]string
	}{
		{
			name: "acme/plainsvc",
			has:  []string{"cmd/web/main.go", "charts/plainsvc/ci/full-values.yaml", ".template-origin", "README.md"},
			not: []string{"cmd/migrate", "internal/db", "internal/models", "internal/deps/postgres", "terraform",
				"tools/docker", "tools/clone", "charts/plainsvc/templates/migration-job.yaml", "cmd/web/handlers/counters"},
			text: map[string]string{"Makefile": "DEPENDENCIES ?=\n"},
		},
		{
			name: "acme/ledger",
			deps: []string{"postgres"},
			has: []string{"cmd/migrate/main.go", "internal/db/migrations", "terraform/modules/app-provisioning/main.tf", "terraform/stacks/stg/main.tf", "tools/docker/compose.yaml",
				"charts/ledger/templates/migration-job.yaml", "cmd/web/handlers/counters/counters.go"},
			not: []string{"tools/clone", "internal/deps/redis"},
			text: map[string]string{
				"Makefile":                     "DEPENDENCIES ?= postgres\n",
				"charts/ledger/values.yaml":    "dependencies: [postgres]",
				"terraform/stacks/dev/main.tf": `service_name      = "ledger"`,
			},
		},
		{
			name: "acme/fanout",
			deps: []string{"redis", "rmq"}, // alias is parsed by the CLI; Options carries canonical names
			has:  []string{"internal/deps/redis/redis.go", "internal/deps/rabbitmq/rabbitmq.go", "tools/docker/compose.yaml"},
			not:  []string{"cmd/migrate", "terraform", "internal/deps/postgres"},
			text: map[string]string{
				"cmd/web/dependencies.go":   "redis.Name:    redis.Factory",
				"tools/docker/compose.yaml": "image: rabbitmq:4-alpine",
				"Makefile":                  "REDIS_URL ?= redis://localhost:16379/0",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deps, err := ParseDeps(strings.Join(tt.deps, ","))
			if err != nil {
				t.Fatal(err)
			}
			opts := baseOptions(t, tt.name, deps)
			var out bytes.Buffer
			if err := Clone(context.Background(), opts, &out); err != nil {
				t.Fatalf("Clone() error = %v\n%s", err, out.String())
			}

			for _, path := range tt.has {
				if _, err := os.Stat(filepath.Join(opts.Dir, path)); err != nil {
					t.Errorf("missing %s", path)
				}
			}
			for _, path := range tt.not {
				if _, err := os.Stat(filepath.Join(opts.Dir, path)); err == nil {
					t.Errorf("%s should not exist", path)
				}
			}
			for path, want := range tt.text {
				raw, err := os.ReadFile(filepath.Join(opts.Dir, path)) // #nosec G304 -- inside the test's temp dir
				if err != nil || !strings.Contains(string(raw), want) {
					t.Errorf("%s does not contain %q (err %v)", path, want, err)
				}
			}

			// Nothing of the template's identity may survive, except the origin record.
			assertNoTemplateLeftovers(t, opts.Dir)
			assertMarkdownLinksResolve(t, opts.Dir)
			assertGovernanceFiles(t, opts.Dir)

			// The result is a git repository with one commit on main.
			log, err := gitOutput(context.Background(), opts.Dir, "log", "--oneline")
			if err != nil || strings.Count(log, "\n") != 0 || !strings.Contains(log, "Initial commit from") {
				t.Errorf("git log = %q, %v; want a single initial commit", log, err)
			}
		})
	}
}

// A generated service is not the template: it keeps the template's attribution
// and its generic pull request template, but not its license, owners, maintainer
// or security contact.
func assertGovernanceFiles(t *testing.T, dir string) {
	t.Helper()
	read := func(path string) string {
		raw, err := os.ReadFile(filepath.Join(dir, path)) // #nosec G304 -- inside the test's temp dir
		if err != nil {
			t.Errorf("missing %s: %v", path, err)
		}
		return string(raw)
	}
	for _, gone := range []string{"LICENSE", "CONTRIBUTING.md", ".github/CODEOWNERS"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); err == nil {
			t.Errorf("%s belongs to the template and must not be copied", gone)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".github", "pull_request_template.md")); err != nil {
		t.Error("the pull request template should be kept")
	}
	// One README, assembled from the template's: generated header, the shared
	// body, and none of the template-only sections.
	readme := read("README.md")
	for _, want := range []string{"## Conventions", "## Security", "## Before production", "Created from `"} {
		if !strings.Contains(readme, want) {
			t.Errorf("README.md does not contain %q", want)
		}
	}
	for _, unwanted := range []string{"## Start a new service", "## License", "make clone-test", "CONTRIBUTING.md"} {
		if strings.Contains(readme, unwanted) {
			t.Errorf("README.md should not contain %q (template-only)", unwanted)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "docs")); err == nil {
		t.Error("there is no docs directory: the README is the documentation")
	}
	if got := read("SECURITY.md"); !strings.Contains(got, "security@example.com") || !strings.Contains(got, "Replace the placeholder") {
		t.Errorf("SECURITY.md should be a placeholder, got:\n%s", got)
	}
	notice := read("NOTICE")
	for _, want := range []string{"MIT License", "Christopher Wozniak", "Permission is hereby granted", "does not license this service"} {
		if !strings.Contains(notice, want) {
			t.Errorf("NOTICE does not contain %q", want)
		}
	}
}

func assertNoTemplateLeftovers(t *testing.T, dir string) {
	t.Helper()
	// The template's maintainer contact must never leak into a generated service.
	for _, needle := range []string{"demo-go-app", "demo_go_app", ">>> ", "<<< ", "wozniak@", "cwoz117"} {
		cmd := exec.Command("grep", "-rIl", "--exclude-dir=.git", "--exclude=go.sum", "--exclude=.template-origin", "--exclude=README.md", "--exclude=NOTICE", needle, dir) // #nosec G204 -- fixed arguments
		if out, _ := cmd.Output(); len(bytes.TrimSpace(out)) > 0 {
			t.Errorf("%q still appears in:\n%s", needle, out)
		}
	}
}

var markdownLink = regexp.MustCompile(`\]\(([^)\s#]+)(?:#[^)]*)?\)`)

// Pruning a doc that other docs link to is how dead links appear in generated
// services, so every relative link must point at a file that exists.
func assertMarkdownLinksResolve(t *testing.T, dir string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".md") {
			return nil
		}
		raw, err := os.ReadFile(path) // #nosec G304 -- inside the test's temp dir
		if err != nil {
			return err
		}
		for _, match := range markdownLink.FindAllStringSubmatch(string(raw), -1) {
			target := match[1]
			if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(path), target)); err != nil {
				rel, _ := filepath.Rel(dir, path)
				t.Errorf("%s links to %s, which does not exist", rel, target)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// fakeGH puts a stub `gh` first on PATH. It records every call and behaves like
// a logged-in CLI for a repository that does not exist yet (or does, if exists).
func fakeGH(t *testing.T, exists bool) (logFile string) {
	t.Helper()
	dir := t.TempDir()
	logFile = filepath.Join(dir, "gh.log")
	viewResult := `echo "GraphQL: Could not resolve to a Repository with the name 'x'. (repository)" >&2; exit 1`
	if exists {
		viewResult = `echo '{"name":"x"}'; exit 0`
	}
	script := "#!/bin/sh\necho \"$@\" >> \"" + logFile + "\"\n" +
		"case \"$1 $2\" in\n" +
		"  \"auth status\") exit 0;;\n" +
		"  \"repo view\") " + viewResult + ";;\n" +
		"  \"repo create\") exit 0;;\n" +
		"esac\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o700); err != nil { // #nosec G306 -- a test stub that must be executable
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return logFile
}

func TestCloneCreatesTheGitHubRepository(t *testing.T) {
	requireE2E(t)
	logFile := fakeGH(t, false)

	opts := baseOptions(t, "acme/gateway", nil)
	opts.GitHub = true
	opts.Verify = false
	opts.Visibility = "internal"
	var out bytes.Buffer
	if err := Clone(context.Background(), opts, &out); err != nil {
		t.Fatalf("Clone() error = %v\n%s", err, out.String())
	}

	raw, _ := os.ReadFile(logFile) // #nosec G304 -- the test's own log
	calls := string(raw)
	for _, want := range []string{"auth status", "repo view acme/gateway", "repo create acme/gateway --internal", "--source " + opts.Dir, "--push"} {
		if !strings.Contains(calls, want) {
			t.Errorf("gh calls missing %q:\n%s", want, calls)
		}
	}
	// The existence check must happen before anything is created.
	if strings.Index(calls, "repo view") > strings.Index(calls, "repo create") {
		t.Errorf("repo view must precede repo create:\n%s", calls)
	}
}

func TestCloneRefusesAnExistingRepositoryBeforeGenerating(t *testing.T) {
	requireE2E(t)
	logFile := fakeGH(t, true)

	opts := baseOptions(t, "acme/taken", nil)
	opts.GitHub = true
	err := Clone(context.Background(), opts, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("Clone() error = %v; want 'already exists'", err)
	}
	if _, statErr := os.Stat(opts.Dir); statErr == nil {
		t.Error("generated files although the repository already exists")
	}
	if raw, _ := os.ReadFile(logFile); strings.Contains(string(raw), "repo create") { // #nosec G304
		t.Error("tried to create a repository that exists")
	}
}

func TestCloneRefusesANonEmptyDirectory(t *testing.T) {
	requireE2E(t)
	opts := baseOptions(t, "acme/clash", nil)
	if err := os.MkdirAll(opts.Dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(opts.Dir, "keep.txt"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Clone(context.Background(), opts, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Fatalf("Clone() error = %v; want 'not empty'", err)
	}
}

// Skipping verification must not skip go mod tidy: without it a scaffolded
// dependency is missing from go.mod and the service does not build.
func TestCloneTidiesEvenWhenVerificationIsSkipped(t *testing.T) {
	requireE2E(t)
	opts := baseOptions(t, "acme/cachey", []string{"redis"})
	opts.Verify = false
	if err := Clone(context.Background(), opts, &bytes.Buffer{}); err != nil {
		t.Fatalf("Clone() error = %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(opts.Dir, "go.mod")) // #nosec G304 -- inside the test's temp dir
	if err != nil || !strings.Contains(string(raw), "github.com/redis/go-redis/v9") {
		t.Fatalf("go.mod lacks go-redis after a clone with -verify=false (err %v)", err)
	}
}
