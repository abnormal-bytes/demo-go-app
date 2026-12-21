package db

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// The migration Job runs before the new pods roll out, so for a while the old
// version of the code runs against the new schema. Migrations must therefore be
// backward compatible ("expand"); removing or reshaping something the old code
// still uses is a separate, later migration ("contract") that says so with
//
//	-- migration:contract
//
// once no running version reads it.
var breaking = regexp.MustCompile(`(?i)\b(drop\s+(table|column|schema|type)|rename\s+(to|column)|alter\s+column\s+\S+\s+(set\s+not\s+null|type)|truncate)\b`)

func TestUpMigrationsAreBackwardCompatibleUnlessMarked(t *testing.T) {
	files, err := fs.Glob(Migrations(), "*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	for _, name := range files {
		data, err := fs.ReadFile(Migrations(), name)
		if err != nil {
			t.Fatal(err)
		}
		up := string(data)
		if i := strings.Index(up, "-- +goose Down"); i >= 0 {
			up = up[:i] // rolling back may be destructive by nature
		}
		if strings.Contains(up, "-- migration:contract") {
			continue
		}
		if match := breaking.FindString(up); match != "" {
			t.Errorf("%s: %q breaks the previous release while it is still running. "+
				"Split it into an expand step now and a contract step later, or mark the file "+
				"`-- migration:contract` once no running version depends on it.", name, match)
		}
	}
}

func TestMigrationGuardRecognisesBreakingStatements(t *testing.T) {
	for _, sql := range []string{
		"DROP TABLE counters;",
		"alter table t drop column c;",
		"ALTER TABLE t RENAME COLUMN a TO b;",
		"ALTER TABLE t RENAME TO u;",
		"ALTER TABLE t ALTER COLUMN a SET NOT NULL;",
		"ALTER TABLE t ALTER COLUMN a TYPE bigint;",
		"TRUNCATE t;",
	} {
		if !breaking.MatchString(sql) {
			t.Errorf("guard missed %q", sql)
		}
	}
	for _, sql := range []string{
		"CREATE TABLE t (a int);",
		"ALTER TABLE t ADD COLUMN b int;",
		"CREATE INDEX CONCURRENTLY i ON t (a);",
	} {
		if breaking.MatchString(sql) {
			t.Errorf("guard flagged safe statement %q", sql)
		}
	}
}
