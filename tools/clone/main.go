// Command clone creates a new service repository from this template:
//
//	make clone NAME=org/repo DEPS=postgres,redis,rabbitmq
//
// It copies the template's committed files, renames the service, keeps or strips
// each dependency (see markers.go), scaffolds redis/rabbitmq, verifies the result
// builds, then creates the GitHub repository with the gh CLI and pushes it.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("clone", flag.ContinueOnError)
	fs.SetOutput(stderr)
	name := fs.String("name", "", "new service as org/repo (required); the repo name is also the service name")
	depsFlag := fs.String("deps", "", "comma-separated dependencies: "+fmt.Sprint(supportedDeps)+" (rmq = rabbitmq); empty for none")
	dir := fs.String("dir", "", "where to generate (default: ../<repo>)")
	visibility := fs.String("visibility", "private", "private, public or internal")
	description := fs.String("description", "", "GitHub repository description")
	github := fs.Bool("github", true, "create the GitHub repository with gh and push; false only generates the directory")
	verifyFlag := fs.Bool("verify", true, "build and test the generated service before publishing")
	allowDirty := fs.Bool("allow-dirty", false, "allow uncommitted changes in the template checkout")
	source := fs.String("source", ".", "the template checkout")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *name == "" {
		fs.Usage()
		return fmt.Errorf("-name org/repo is required")
	}
	deps, err := ParseDeps(*depsFlag)
	if err != nil {
		return err
	}
	return Clone(context.Background(), Options{
		Name: *name, Deps: deps, Source: *source, Dir: *dir, Visibility: *visibility,
		Description: *description, GitHub: *github, Verify: *verifyFlag, AllowDirty: *allowDirty,
	}, stdout)
}
