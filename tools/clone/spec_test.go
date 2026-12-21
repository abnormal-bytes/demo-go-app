package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseName(t *testing.T) {
	tests := []struct {
		name    string
		org     string
		repo    string
		wantErr string
	}{
		{"acme/billing", "acme", "billing", ""},
		{"Abnormal-Bytes/payments-api", "Abnormal-Bytes", "payments-api", ""},
		{"billing", "", "", "org/repo"},
		{"a/b/c", "", "", "org/repo"},
		{"/billing", "", "", "organization"},
		{"acme/", "", "", "repository name"},
		{"acme/Billing", "", "", "repository name"},
		{"acme/bi", "", "", "repository name"},
		{"acme/1billing", "", "", "repository name"},
		{"acme/billing_api", "", "", "repository name"},
		{"acme/" + strings.Repeat("a", 21), "", "", "repository name"},
		{"acme/demo-go-app", "", "", "other than the template"},
		{"-acme/billing", "", "", "organization"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			org, repo, err := ParseName(tt.name)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("ParseName(%q) error = %v; want to contain %q", tt.name, err, tt.wantErr)
				}
				return
			}
			if err != nil || org != tt.org || repo != tt.repo {
				t.Fatalf("ParseName(%q) = %q, %q, %v", tt.name, org, repo, err)
			}
		})
	}
}

func TestParseDeps(t *testing.T) {
	tests := []struct {
		value   string
		want    []string
		wantErr string
	}{
		{"", nil, ""},
		{"none", nil, ""},
		{"postgres", []string{"postgres"}, ""},
		{"postgres,redis,rmq", []string{"postgres", "redis", "rabbitmq"}, ""},
		{" Postgres , REDIS ", []string{"postgres", "redis"}, ""},
		{"rabbit", []string{"rabbitmq"}, ""},
		{"postgres,", []string{"postgres"}, ""},
		{"postgress", nil, "unknown dependency"},
		{"cassandra", nil, "supported: postgres, redis, rabbitmq"},
		{"redis,redis", nil, "more than once"},
		{"rmq,rabbitmq", nil, "more than once"},
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			got, err := ParseDeps(tt.value)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("ParseDeps(%q) error = %v; want to contain %q", tt.value, err, tt.wantErr)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("ParseDeps(%q) = %v, %v; want %v", tt.value, got, err, tt.want)
			}
		})
	}
}

func TestReplacerRenamesModuleThenName(t *testing.T) {
	spec := newSpec("acme", "billing-api", "github.com/abnormal-bytes/demo-go-app", "abc123", nil)
	got := spec.replacer().Replace(
		`import "github.com/abnormal-bytes/demo-go-app/internal/deps"; name=demo-go-app; vol=demo_go_app_dev_pgdata`)
	want := `import "github.com/acme/billing-api/internal/deps"; name=billing-api; vol=billing_api_dev_pgdata`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestNewSpecEnablesInfraOnlyWithDependencies(t *testing.T) {
	if newSpec("a", "bbb", "m", "c", nil).Enabled["infra"] {
		t.Fatal("infra enabled with no dependencies")
	}
	spec := newSpec("a", "bbb", "m", "c", []string{"redis"})
	if !spec.Enabled["infra"] || !spec.Enabled["redis"] || spec.Enabled["postgres"] {
		t.Fatalf("Enabled = %v", spec.Enabled)
	}
}

func TestPrunedFor(t *testing.T) {
	none := map[string]bool{}
	withPG := map[string]bool{"postgres": true, "infra": true}
	for path, want := range map[string]bool{
		"cmd/migrate/main.go":                             true,
		"internal/db/migrations/001_create_counters.sql":  true,
		"terraform/modules/app-provisioning/main.tf":      true,
		"terraform/stacks/dev/main.tf":                    true,
		"tools/clone/main.go":                             true,
		"tools/docker/compose.yaml":                       true,
		"charts/demo-go-app/templates/migration-job.yaml": true,
		"charts/demo-go-app/templates/deployment.yaml":    false,
		"cmd/web/main.go":                                 false,
		"internal/deps/deps.go":                           false,
		"internal/deps/postgres/postgres.go":              true,
		"cmd/migrated/other.go":                           false, // prefix match must respect the slash
	} {
		if got := prunedFor(path, none); got != want {
			t.Errorf("no features: prunedFor(%q) = %v; want %v", path, got, want)
		}
	}
	if prunedFor("cmd/migrate/main.go", withPG) || prunedFor("terraform/stacks/dev/main.tf", withPG) || prunedFor("tools/docker/compose.yaml", withPG) {
		t.Error("postgres files pruned although postgres is enabled")
	}
	if !prunedFor("tools/clone/main.go", withPG) {
		t.Error("tools/clone must never reach a generated service")
	}
}
