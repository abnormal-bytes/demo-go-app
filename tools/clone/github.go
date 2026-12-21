package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// preflightGitHub checks, before anything is generated, that gh is installed and
// logged in and that the repository does not exist yet.
func preflightGitHub(ctx context.Context, name string) error {
	if _, err := exec.LookPath("gh"); err != nil {
		return fmt.Errorf("the GitHub CLI (gh) is required to create the repository; install it, or pass -github=false")
	}
	if _, stderr, err := runGH(ctx, "auth", "status"); err != nil {
		return fmt.Errorf("gh is not logged in (run `gh auth login`): %s", stderr)
	}
	_, stderr, err := runGH(ctx, "repo", "view", name, "--json", "name")
	if err == nil {
		return fmt.Errorf("github.com/%s already exists; pick another name", name)
	}
	lower := strings.ToLower(stderr)
	if strings.Contains(lower, "could not resolve") || strings.Contains(lower, "not found") {
		return nil
	}
	return fmt.Errorf("could not check whether github.com/%s exists: %s", name, strings.TrimSpace(stderr))
}

func createGitHubRepo(ctx context.Context, name, visibility, dir, description string) error {
	_, stderr, err := runGH(ctx, "repo", "create", name, "--"+visibility,
		"--source", dir, "--remote", "origin", "--push", "--description", description)
	if err != nil {
		return fmt.Errorf("gh repo create: %w: %s", err, strings.TrimSpace(stderr))
	}
	return nil
}

func runGH(ctx context.Context, args ...string) (stdout, stderr string, err error) {
	cmd := exec.CommandContext(ctx, "gh", args...) // #nosec G204 -- fixed gh subcommands; arguments are validated names
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &outBuf, &errBuf
	err = cmd.Run()
	return outBuf.String(), errBuf.String(), err
}

// initRepo makes the generated directory a git repository with one commit.
func initRepo(ctx context.Context, dir string, spec Spec) error {
	message := fmt.Sprintf("Initial commit from %s@%s", spec.TemplateMod, spec.SourceCommit)

	// A machine with no git identity (a CI runner) would otherwise fail to commit.
	identity := []string{}
	if email, _ := gitOutput(ctx, dir, "config", "user.email"); email == "" {
		identity = []string{"-c", "user.name=make clone", "-c", "user.email=make-clone@users.noreply.github.com"}
	}

	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"add", "-A"},
		append(append([]string{}, identity...), "commit", "-q", "-m", message),
	} {
		if _, err := gitOutput(ctx, dir, args...); err != nil {
			return err
		}
	}
	return nil
}

// tidy brings go.mod and go.sum in line with the generated code: it adds the
// client libraries of scaffolded dependencies and drops the ones of removed
// features. It is part of generating a correct service, not an optional check.
func tidy(ctx context.Context, dir string) error {
	cmd := exec.CommandContext(ctx, "go", "mod", "tidy") // #nosec G204 -- fixed arguments
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go mod tidy: %w\n%s", err, out)
	}
	return nil
}

// verify proves the generated service is healthy before anyone sees it.
func verify(ctx context.Context, dir string, out io.Writer) error {
	for _, args := range [][]string{
		{"build", "./..."},
		{"vet", "./..."},
		{"test", "-count=1", "./..."},
	} {
		cmd := exec.CommandContext(ctx, "go", args...) // #nosec G204 -- fixed go subcommands
		cmd.Dir = dir
		var combined bytes.Buffer
		cmd.Stdout, cmd.Stderr = &combined, &combined
		if err := cmd.Run(); err != nil {
			fmt.Fprint(out, combined.String())
			return fmt.Errorf("go %s: %w", strings.Join(args, " "), err)
		}
	}
	if unformatted, err := exec.CommandContext(ctx, "gofmt", "-l", dir).Output(); err == nil && len(bytes.TrimSpace(unformatted)) > 0 { // #nosec G204
		return fmt.Errorf("files need gofmt:\n%s", unformatted)
	}
	return nil
}
