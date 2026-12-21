package main

import (
	"embed"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"strings"
	"text/template"
)

//go:embed scaffold templates
var assets embed.FS

// scaffoldDep writes the code for a dependency that the template does not ship
// (redis, rabbitmq) and wires it in: factory, registration, local docker compose
// service and `make run` settings.
func scaffoldDep(dest string, spec Spec, dep string) error {
	dir := "scaffold/" + dep

	for _, name := range []string{dep + ".go", dep + "_test.go"} {
		body, err := render(dir+"/"+name+".tmpl", spec)
		if err != nil {
			return err
		}
		if err := writeFile(filepath.Join(dest, "internal", "deps", dep, name), body, 0o644); err != nil {
			return err
		}
	}

	if err := scaffoldSessionStore(dest, spec, dep); err != nil {
		return err
	}

	register := fmt.Sprintf("\t%s.Name: %s.Factory,\n", dep, dep)
	importLine := fmt.Sprintf("\t\"%s/internal/deps/%s\"\n", spec.Module, dep)
	if err := editFile(filepath.Join(dest, "cmd", "web", "dependencies.go"), func(s string) (string, error) {
		s, err := insertAfter(s, `internal/deps"`+"\n", importLine)
		if err != nil {
			return "", err
		}
		// With no postgres the map is empty, and gofmt writes an empty map on one line.
		s = strings.Replace(s, "var availableDependencies = map[string]deps.Factory{}", "var availableDependencies = map[string]deps.Factory{\n}", 1)
		s, err = insertBeforeClose(s, "var availableDependencies = map[string]deps.Factory{\n", register)
		if err != nil {
			return "", err
		}
		formatted, err := format.Source([]byte(s))
		return string(formatted), err
	}); err != nil {
		return err
	}

	compose, err := assets.ReadFile(dir + "/compose.yaml")
	if err != nil {
		return err
	}
	if err := editFile(filepath.Join(dest, "tools", "docker", "compose.yaml"), func(s string) (string, error) {
		return insertAfter(s, "services:\n", string(compose))
	}); err != nil {
		return err
	}

	snippet, err := assets.ReadFile(dir + "/Makefile.mk")
	if err != nil {
		return err
	}
	return editFile(filepath.Join(dest, "Makefile"), func(s string) (string, error) {
		return s + string(snippet), nil
	})
}

// sessionStorePackages are the dependencies that can also hold sessions
// (SESSION_STORE=<dep>), and the package each one's store is generated into.
var sessionStorePackages = map[string]string{"redis": "redisstore"}

// scaffoldSessionStore writes the dependency's auth.Store, if it has one, and
// registers it in cmd/web/sessions.go.
func scaffoldSessionStore(dest string, spec Spec, dep string) error {
	pkg, ok := sessionStorePackages[dep]
	if !ok {
		return nil
	}
	for _, name := range []string{"sessionstore.go", "sessionstore_test.go"} {
		body, err := render("scaffold/"+dep+"/"+name+".tmpl", spec)
		if err != nil {
			return err
		}
		target := pkg + ".go"
		if name == "sessionstore_test.go" {
			target = pkg + "_test.go"
		}
		if err := writeFile(filepath.Join(dest, "internal", "auth", pkg, target), body, 0o644); err != nil {
			return err
		}
	}

	importLine := fmt.Sprintf("\t\"%s/internal/auth/%s\"\n", spec.Module, pkg)
	register := fmt.Sprintf("\t%q: %s.Factory,\n", dep, pkg)
	return editFile(filepath.Join(dest, "cmd", "web", "sessions.go"), func(s string) (string, error) {
		s, err := insertAfter(s, `internal/auth"`+"\n", importLine)
		if err != nil {
			return "", err
		}
		s, err = insertBeforeClose(s, "var sessionStores = map[string]func(*deps.Registry) (auth.Store, error){\n", register)
		if err != nil {
			return "", err
		}
		formatted, err := format.Source([]byte(s))
		return string(formatted), err
	})
}

func render(name string, spec Spec) ([]byte, error) {
	raw, err := assets.ReadFile(name)
	if err != nil {
		return nil, err
	}
	tmpl, err := template.New(name).Funcs(template.FuncMap{"join": strings.Join}).Parse(string(raw))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	var out strings.Builder
	if err := tmpl.Execute(&out, spec); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return []byte(out.String()), nil
}

// insertAfter adds text on the line after the first occurrence of anchor. A
// missing anchor is an error: it means the template changed and this tool did not.
func insertAfter(content, anchor, text string) (string, error) {
	i := strings.Index(content, anchor)
	if i < 0 {
		return "", fmt.Errorf("anchor %q not found; the template and tools/clone are out of step", strings.TrimSpace(anchor))
	}
	i += len(anchor)
	return content[:i] + text + content[i:], nil
}

// insertBeforeClose adds text at the end of the block that starts at opener: just
// before the first "}" at the start of a line after it.
func insertBeforeClose(content, opener, text string) (string, error) {
	i := strings.Index(content, opener)
	if i < 0 {
		return "", fmt.Errorf("anchor %q not found; the template and tools/clone are out of step", strings.TrimSpace(opener))
	}
	start := i + len(opener)
	rest := content[start:]
	end := 0 // an empty block: the closing brace is already on the next line
	if !strings.HasPrefix(rest, "}") {
		i := strings.Index(rest, "\n}")
		if i < 0 {
			return "", fmt.Errorf("the block after %q is not closed", strings.TrimSpace(opener))
		}
		end = i + 1
	}
	end += start
	return content[:end] + text + content[end:], nil
}

func writeFile(path string, content []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	return os.WriteFile(path, content, mode) // #nosec G703 -- the destination directory is the tool's argument, validated empty by Clone
}

func editFile(path string, edit func(string) (string, error)) error {
	raw, err := os.ReadFile(path) // #nosec G304 -- a path inside the directory being generated
	if err != nil {
		return err
	}
	updated, err := edit(string(raw))
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	return os.WriteFile(path, []byte(updated), info.Mode().Perm())
}
