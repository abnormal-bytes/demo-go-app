package main

import (
	"bytes"
	"context"
	"fmt"
	"go/format"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Options configures one clone.
type Options struct {
	Name        string   // org/repo
	Deps        []string // canonical names
	Source      string   // the template checkout
	Dir         string   // where to generate; default ../<repo>
	Visibility  string   // private | public | internal
	Description string
	GitHub      bool // create the repository and push
	Verify      bool // build and test the result before publishing
	AllowDirty  bool
}

// prune lists the paths that exist only for one feature. A feature that is off
// drops them.
var prune = map[string][]string{
	"postgres": {
		"internal/db/", "internal/models/", "internal/deps/postgres/", "cmd/migrate/", "terraform/",
		"cmd/web/handlers/counters/", "cmd/web/router/router_counters_test.go", "internal/conformance/postgres_test.go",
		"charts/" + templateName + "/templates/migration-job.yaml",
		"charts/" + templateName + "/ci/with-postgres-values.yaml",
		"charts/" + templateName + "/ci/cloudsql-iam-values.yaml",
		"charts/" + templateName + "/ci/egress-values.yaml",
	},
	"infra": {"tools/docker/"},
	// The template's own governance files: a generated service has its own owners
	// and maintainers, and must not inherit the template author's contact. Its
	// LICENSE and SECURITY.md are handled in generate (as NOTICE and a placeholder).
	"template-only": {"tools/clone/", "CONTRIBUTING.md", ".github/CODEOWNERS"},
}

// Clone generates the service, optionally verifies it, and optionally creates and
// pushes the GitHub repository.
func Clone(ctx context.Context, opts Options, out io.Writer) error {
	org, repo, err := ParseName(opts.Name)
	if err != nil {
		return err
	}
	if !contains([]string{"private", "public", "internal"}, opts.Visibility) {
		return fmt.Errorf("visibility must be private, public or internal, got %q", opts.Visibility)
	}
	source, err := filepath.Abs(opts.Source)
	if err != nil {
		return err
	}
	dest := opts.Dir
	if dest == "" {
		dest = filepath.Join(filepath.Dir(source), repo)
	}
	if err := requireEmptyDir(dest); err != nil {
		return err
	}

	module, err := moduleOf(source)
	if err != nil {
		return err
	}
	commit, err := gitOutput(ctx, source, "rev-parse", "--short", "HEAD")
	if err != nil {
		return fmt.Errorf("%s is not a git checkout of the template: %w", source, err)
	}
	if !opts.AllowDirty {
		if dirty, _ := gitOutput(ctx, source, "status", "--porcelain", "--untracked-files=no"); dirty != "" {
			return fmt.Errorf("the template checkout has uncommitted changes; commit them or pass -allow-dirty")
		}
	}

	// Fail before doing any work if GitHub is not going to cooperate.
	if opts.GitHub {
		if err := preflightGitHub(ctx, opts.Name); err != nil {
			return err
		}
	}

	spec := newSpec(org, repo, module, commit, opts.Deps)
	fmt.Fprintf(out, "Generating %s (dependencies: %s) in %s\n", opts.Name, depsLabel(spec.Deps), dest)
	if err := generate(ctx, source, dest, spec); err != nil {
		return err
	}

	fmt.Fprintln(out, "Running go mod tidy...")
	if err := tidy(ctx, dest); err != nil {
		return fmt.Errorf("%w (generated files are in %s)", err, dest)
	}

	if opts.Verify {
		fmt.Fprintln(out, "Verifying the new service builds and its tests pass (build, vet, test)...")
		if err := verify(ctx, dest, out); err != nil {
			return fmt.Errorf("the generated service failed verification (left in %s): %w", dest, err)
		}
	}

	if err := initRepo(ctx, dest, spec); err != nil {
		return err
	}

	if opts.GitHub {
		description := opts.Description
		if description == "" {
			description = repo + " service, created from " + module
		}
		if err := createGitHubRepo(ctx, opts.Name, opts.Visibility, dest, description); err != nil {
			return fmt.Errorf("created %s locally but pushing to GitHub failed: %w", dest, err)
		}
		fmt.Fprintf(out, "\nCreated https://github.com/%s (%s)\n", opts.Name, opts.Visibility)
	}
	printNextSteps(out, spec, dest, opts.GitHub)
	return nil
}

func generate(ctx context.Context, source, dest string, spec Spec) error {
	files, err := listFiles(ctx, source)
	if err != nil {
		return err
	}
	replacer := spec.replacer()
	var readme []byte

	for _, rel := range files {
		if rel == "LICENSE" {
			// Not copied as the service's license: the service is not MIT-licensed
			// because the template is. Its text goes into NOTICE as attribution.
			raw, err := os.ReadFile(filepath.Join(source, "LICENSE")) // #nosec G304 -- listed by git ls-files
			if err != nil {
				return err
			}
			spec.License = strings.TrimSpace(string(raw))
			continue
		}
		if prunedFor(rel, spec.Enabled) || rel == "SECURITY.md" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(source, filepath.FromSlash(rel))) // #nosec G304 -- listed by git ls-files
		if err != nil {
			return err
		}
		info, err := os.Stat(filepath.Join(source, filepath.FromSlash(rel)))
		if err != nil {
			return err
		}

		body := raw
		if isText(raw) {
			text := string(raw)
			if hasMarkers(text) {
				if text, err = processMarkers(rel, text, spec.Enabled); err != nil {
					return err
				}
			}
			body = []byte(replacer.Replace(text))
			// Renaming the module changes how imports sort.
			if strings.HasSuffix(rel, ".go") {
				formatted, err := format.Source(body)
				if err != nil {
					return fmt.Errorf("%s: %w", rel, err)
				}
				body = formatted
			}
		}
		if rel == "README.md" {
			// The service's README is this one, with a generated header and footer
			// (see writeGenerated), so there is a single README to maintain.
			readme = body
			continue
		}
		target := filepath.Join(dest, filepath.FromSlash(strings.ReplaceAll(rel, templateName, spec.Repo)))
		if err := writeFile(target, body, info.Mode().Perm()); err != nil {
			return err
		}
	}

	if err := tailor(dest, spec); err != nil {
		return err
	}
	for _, dep := range spec.Deps {
		if dep == "postgres" {
			continue // ships in the template
		}
		if err := scaffoldDep(dest, spec, dep); err != nil {
			return fmt.Errorf("scaffold %s: %w", dep, err)
		}
	}
	return writeGenerated(dest, spec, readme)
}

// tailor applies the few edits that cannot be expressed as marker blocks.
func tailor(dest string, spec Spec) error {
	if len(spec.Deps) > 0 {
		csv := strings.Join(spec.Deps, ",")
		if err := editFile(filepath.Join(dest, "Makefile"), func(s string) (string, error) {
			return replaceOnce(s, "\nDEPENDENCIES ?=\n", "\nDEPENDENCIES ?= "+csv+"\n")
		}); err != nil {
			return err
		}
		values := filepath.Join(dest, "charts", spec.Repo, "values.yaml")
		if err := editFile(values, func(s string) (string, error) {
			return replaceOnce(s, "\n  dependencies: []\n", "\n  dependencies: ["+strings.Join(spec.Deps, ", ")+"]\n")
		}); err != nil {
			return err
		}
	}
	return nil
}

func writeGenerated(dest string, spec Spec, body []byte) error {
	header, err := render("templates/README.header.md.tmpl", spec)
	if err != nil {
		return err
	}
	footer := fmt.Sprintf("\n---\n\nCreated from `%s@%s` (recorded in `.template-origin`).\n", spec.TemplateMod, spec.SourceCommit)
	readme := append(append(header, bytes.TrimSpace(body)...), footer...)
	if err := writeFile(filepath.Join(dest, "README.md"), readme, 0o644); err != nil {
		return err
	}
	security, err := render("templates/SECURITY.md.tmpl", spec)
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(dest, "SECURITY.md"), security, 0o644); err != nil {
		return err
	}
	if spec.License != "" { // a template without a license has nothing to credit
		notice, err := render("templates/NOTICE.tmpl", spec)
		if err != nil {
			return err
		}
		if err := writeFile(filepath.Join(dest, "NOTICE"), notice, 0o644); err != nil {
			return err
		}
	}
	origin := fmt.Sprintf("# Written by make clone: where this service started.\ntemplate: %s\ncommit: %s\ndependencies: [%s]\n",
		spec.TemplateMod, spec.SourceCommit, strings.Join(spec.Deps, ", "))
	return writeFile(filepath.Join(dest, ".template-origin"), []byte(origin), 0o644)
}

func replaceOnce(content, old, replacement string) (string, error) {
	if !strings.Contains(content, old) {
		return "", fmt.Errorf("expected %q not found; the template and tools/clone are out of step", strings.TrimSpace(old))
	}
	return strings.Replace(content, old, replacement, 1), nil
}

func prunedFor(rel string, enabled map[string]bool) bool {
	for feature, paths := range prune {
		if enabled[feature] {
			continue
		}
		for _, path := range paths {
			if rel == path || (strings.HasSuffix(path, "/") && strings.HasPrefix(rel, path)) {
				return true
			}
		}
	}
	return false
}

func isText(content []byte) bool {
	return !bytes.Contains(content, []byte{0})
}

func depsLabel(deps []string) string {
	if len(deps) == 0 {
		return "none"
	}
	return strings.Join(deps, ", ")
}

func requireEmptyDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return fmt.Errorf("%s already exists and is not empty", dir)
	}
	return nil
}

func moduleOf(source string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(source, "go.mod")) // #nosec G304 G703 -- the developer's own template checkout, given on the command line
	if err != nil {
		return "", fmt.Errorf("%s does not look like the template: %w", source, err)
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if module, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			return strings.TrimSpace(module), nil
		}
	}
	return "", fmt.Errorf("no module line in %s/go.mod", source)
}

func listFiles(ctx context.Context, source string) ([]string, error) {
	out, err := gitOutput(ctx, source, "ls-files", "-z")
	if err != nil {
		return nil, err
	}
	var files []string
	for _, name := range strings.Split(out, "\x00") {
		if name != "" {
			files = append(files, name)
		}
	}
	return files, nil
}

func printNextSteps(out io.Writer, spec Spec, dest string, pushed bool) {
	fmt.Fprintf(out, "\nDone: %s\n\nNext:\n  cd %s\n  make run        # try it\n  make verify     # what CI runs\n", dest, dest)
	if !pushed {
		fmt.Fprintf(out, "  gh repo create %s/%s --private --source . --push   # when you are ready to publish\n", spec.Org, spec.Repo)
	}
	fmt.Fprintln(out, "\nThen: enable branch protection on main, set the contact in SECURITY.md, add .github/CODEOWNERS and your own LICENSE, and replace the reference handlers.")
	if spec.Enabled["postgres"] {
		fmt.Fprintln(out, "Database access: see terraform/modules/app-provisioning/main.tf.")
	}
}

func gitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...) // #nosec G204 -- fixed git subcommands
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}
