package main

import (
	"fmt"
	"regexp"
	"strings"
)

// The name of the template service. Everything spelled like this in the
// template is renamed to the new service.
const templateName = "demo-go-app"

var (
	orgPattern  = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,37}[A-Za-z0-9])?$`)
	repoPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,18}[a-z0-9]$`)
)

// supportedDeps are the dependencies make clone can set up. postgres ships in the
// template; the others are scaffolded from tools/clone/scaffold.
var supportedDeps = []string{"postgres", "redis", "rabbitmq"}

var depAliases = map[string]string{"rmq": "rabbitmq", "rabbit": "rabbitmq"}

// features are the names allowed in ">>> name" / "<<< name" markers.
var features = map[string]bool{
	"postgres": true, "redis": true, "rabbitmq": true,
	"infra":         true, // any dependency (docker compose for local development)
	"template-only": true, // this template repo; never present in a clone
}

// ParseName splits and validates "org/repo". The repository name becomes the
// service name, the Helm chart, the container image and the Terraform
// service_name, so it is held to the strictest of those rules: 3-20 lowercase
// letters, digits and hyphens, starting with a letter.
func ParseName(name string) (org, repo string, err error) {
	parts := strings.Split(name, "/")
	if len(parts) != 2 {
		return "", "", fmt.Errorf("name must be org/repo, got %q", name)
	}
	org, repo = parts[0], parts[1]
	if !orgPattern.MatchString(org) {
		return "", "", fmt.Errorf("invalid organization %q: letters, digits and hyphens only", org)
	}
	if !repoPattern.MatchString(repo) {
		return "", "", fmt.Errorf("invalid repository name %q: 3-20 characters, lowercase letters, digits and hyphens, starting with a letter "+
			"(it is also the service name, chart name and Terraform service_name)", repo)
	}
	if repo == templateName {
		return "", "", fmt.Errorf("choose a name other than the template's %q", templateName)
	}
	return org, repo, nil
}

// ParseDeps turns "postgres,redis,rmq" into canonical names. Empty or "none"
// means no dependencies. Unknown names are rejected so a typo cannot silently
// produce a service without the dependency.
func ParseDeps(value string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, raw := range strings.Split(value, ",") {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" || name == "none" {
			continue
		}
		if canonical, ok := depAliases[name]; ok {
			name = canonical
		}
		if !contains(supportedDeps, name) {
			return nil, fmt.Errorf("unknown dependency %q; supported: %s (others are added by hand: see the README section on dependencies)",
				raw, strings.Join(supportedDeps, ", "))
		}
		if seen[name] {
			return nil, fmt.Errorf("dependency %q listed more than once", name)
		}
		seen[name] = true
		out = append(out, name)
	}
	return out, nil
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// Spec is everything the generator needs to know about the new service.
type Spec struct {
	Org, Repo    string
	Module       string // import path of the new service
	TemplateMod  string // import path of the template it was created from
	SourceCommit string
	Deps         []string
	Enabled      map[string]bool // features kept in the generated service
	// License is the template repository's license text, credited in NOTICE.
	License string
}

func newSpec(org, repo, templateModule, commit string, deps []string) Spec {
	enabled := map[string]bool{}
	for _, dep := range deps {
		enabled[dep] = true
	}
	enabled["infra"] = len(deps) > 0
	return Spec{
		Org:          org,
		Repo:         repo,
		Module:       "github.com/" + org + "/" + repo,
		TemplateMod:  templateModule,
		SourceCommit: commit,
		Deps:         deps,
		Enabled:      enabled,
	}
}

// replacer renames the template to the new service. The module path goes
// first because it contains the service name.
func (s Spec) replacer() *strings.Replacer {
	return strings.NewReplacer(
		s.TemplateMod, s.Module,
		templateName, s.Repo,
		strings.ReplaceAll(templateName, "-", "_"), strings.ReplaceAll(s.Repo, "-", "_"),
	)
}
