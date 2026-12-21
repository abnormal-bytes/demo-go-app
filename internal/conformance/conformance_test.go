package conformance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const pollTimeout = 10 * time.Second

type serviceProcess struct {
	cmd     *exec.Cmd
	appURL  string
	metaURL string
}

func TestHTTPContract(t *testing.T) {
	service := startServiceIfConfigured(t)
	if service != nil {
		t.Cleanup(func() { stopService(t, service) })
	}

	baseURL, metaURL := targetURLs(t, service)
	client := &http.Client{Timeout: 5 * time.Second}

	t.Run("security headers", func(t *testing.T) {
		resp := mustRequest(t, client, http.MethodGet, baseURL+"/", nil, nil)
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d; want %d", resp.StatusCode, http.StatusOK)
		}

		assertHeader(t, resp, "Content-Security-Policy")
		assertHeaderValue(t, resp, "X-Content-Type-Options", "nosniff")
		assertHeaderValue(t, resp, "X-Frame-Options", "DENY")
		assertHeaderValue(t, resp, "Referrer-Policy", "strict-origin-when-cross-origin")
	})

	t.Run("api not found envelope", func(t *testing.T) {
		resp := mustRequest(t, client, http.MethodGet, baseURL+"/api/missing", nil, nil)
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("status = %d; want %d", resp.StatusCode, http.StatusNotFound)
		}

		var body struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		decodeJSON(t, resp.Body, &body)
		if body.Error.Code != "not_found" {
			t.Fatalf("error.code = %q; want %q", body.Error.Code, "not_found")
		}
	})

	t.Run("content type required", func(t *testing.T) {
		resp := mustRequest(t, client, http.MethodPost, baseURL+"/api/reference/echo", strings.NewReader(`{"message":"hi"}`), map[string]string{
			"Content-Type": "text/plain",
		})
		defer resp.Body.Close()

		assertErrorCode(t, resp, http.StatusUnsupportedMediaType, "unsupported_media_type")
	})

	t.Run("unknown field rejected", func(t *testing.T) {
		resp := mustRequest(t, client, http.MethodPost, baseURL+"/api/reference/echo", strings.NewReader(`{"message":"hi","extra":"nope"}`), map[string]string{
			"Content-Type": "application/json",
		})
		defer resp.Body.Close()

		assertErrorCode(t, resp, http.StatusBadRequest, "unknown_field")
	})

	t.Run("validation error envelope", func(t *testing.T) {
		resp := mustRequest(t, client, http.MethodPost, baseURL+"/api/reference/echo", strings.NewReader(`{"message":""}`), map[string]string{
			"Content-Type": "application/json",
		})
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("status = %d; want %d", resp.StatusCode, http.StatusBadRequest)
		}

		var body struct {
			Error struct {
				Code   string            `json:"code"`
				Fields map[string]string `json:"fields"`
			} `json:"error"`
		}
		decodeJSON(t, resp.Body, &body)
		if body.Error.Code != "validation_error" {
			t.Fatalf("error.code = %q; want %q", body.Error.Code, "validation_error")
		}
		if body.Error.Fields["message"] != "is required" {
			t.Fatalf("error.fields[message] = %q; want %q", body.Error.Fields["message"], "is required")
		}
	})

	t.Run("request limit enforced", func(t *testing.T) {
		var body bytes.Buffer
		body.WriteString(`{"message":"`)
		body.WriteString(strings.Repeat("a", (1<<20)+1))
		body.WriteString(`"}`)

		resp := mustRequest(t, client, http.MethodPost, baseURL+"/api/reference/echo", &body, map[string]string{
			"Content-Type": "application/json",
		})
		defer resp.Body.Close()

		assertErrorCode(t, resp, http.StatusRequestEntityTooLarge, "request_too_large")
	})

	t.Run("management endpoints", func(t *testing.T) {
		healthz := mustRequest(t, client, http.MethodGet, metaURL+"/healthz", nil, nil)
		defer healthz.Body.Close()
		if healthz.StatusCode != http.StatusOK {
			t.Fatalf("healthz status = %d; want %d", healthz.StatusCode, http.StatusOK)
		}

		readyz := mustRequest(t, client, http.MethodGet, metaURL+"/readyz", nil, nil)
		defer readyz.Body.Close()
		if readyz.StatusCode != http.StatusOK {
			t.Fatalf("readyz status = %d; want %d", readyz.StatusCode, http.StatusOK)
		}

		version := mustRequest(t, client, http.MethodGet, metaURL+"/version", nil, nil)
		defer version.Body.Close()
		if version.StatusCode != http.StatusOK {
			t.Fatalf("version status = %d; want %d", version.StatusCode, http.StatusOK)
		}
		versionBody, err := io.ReadAll(version.Body)
		if err != nil {
			t.Fatalf("read version body: %v", err)
		}
		if !strings.HasPrefix(strings.TrimSpace(string(versionBody)), "v") {
			t.Fatalf("version body = %q; want redacted semver", string(versionBody))
		}

		metrics := mustRequest(t, client, http.MethodGet, metaURL+"/metrics", nil, nil)
		defer metrics.Body.Close()
		if metrics.StatusCode != http.StatusOK {
			t.Fatalf("metrics status = %d; want %d", metrics.StatusCode, http.StatusOK)
		}
		metricsBody, err := io.ReadAll(metrics.Body)
		if err != nil {
			t.Fatalf("read metrics body: %v", err)
		}
		if !bytes.Contains(metricsBody, []byte("http_requests_total")) {
			t.Fatalf("metrics output missing http_requests_total")
		}
	})
}

func TestUnsafeConfigRejection(t *testing.T) {
	binary := requireBinary(t)

	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{
			name: "plain http identity provider in production",
			env:  map[string]string{"APP_ENV": "production", "OIDC_ISSUER": "http://idp.example.com", "OIDC_AUDIENCE": "api://x"},
			want: "OIDC_ISSUER must use https",
		},
		{
			name: "identity provider without an audience",
			env:  map[string]string{"OIDC_ISSUER": "https://idp.example.com"},
			want: "OIDC_AUDIENCE",
		},
		{
			name: "public meta host needs a token",
			env:  map[string]string{"META_HOST": "0.0.0.0", "ALLOW_PUBLIC_META_HOST": "true"},
			want: "META_AUTH_TOKEN",
		},
		{
			name: "unknown dependency",
			env:  map[string]string{"DEPENDENCIES": "postgress"},
			want: `unknown dependency "postgress"`,
		},
		// >>> postgres
		{
			name: "postgres requires DATABASE_URL",
			env:  map[string]string{"DEPENDENCIES": "postgres"},
			want: "DATABASE_URL is required",
		},
		{
			name: "production database must require verify-full",
			env: map[string]string{
				"APP_ENV":      "production",
				"DEPENDENCIES": "postgres",
				"DATABASE_URL": "postgres://testuser:testpassword@db.example.test:5432/demo-go-app?sslmode=disable",
			},
			want: "sslmode=verify-full or verify-ca",
		},
		// <<< postgres
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{"PORT": strconv.Itoa(reservePort(t)), "META_PORT": strconv.Itoa(reservePort(t))}
			for key, value := range tt.env {
				env[key] = value
			}
			if output := runExpectingFailure(t, binary, env); !strings.Contains(output, tt.want) {
				t.Fatalf("output = %q; want to contain %q", output, tt.want)
			}
		})
	}
}

// >>> postgres
// A service with a declared dependency that is down must stay alive (liveness
// passes) but not ready, and must say why in dependency_up.
func TestUnreachableDependencyKeepsServiceUnready(t *testing.T) {
	service := startManagedService(t, serviceOptions{
		env: map[string]string{
			"DEPENDENCIES": "postgres",
			"DATABASE_URL": "postgres://nobody:nothing@127.0.0.1:1/none?sslmode=disable",
		},
		skipReadyWait: true,
	})
	t.Cleanup(func() { stopService(t, service) })

	client := &http.Client{Timeout: 5 * time.Second}

	healthz := mustRequest(t, client, http.MethodGet, service.metaURL+"/healthz", nil, nil)
	defer healthz.Body.Close()
	if healthz.StatusCode != http.StatusOK {
		t.Fatalf("healthz status = %d; want %d", healthz.StatusCode, http.StatusOK)
	}

	readyz := mustRequest(t, client, http.MethodGet, service.metaURL+"/readyz", nil, nil)
	defer readyz.Body.Close()
	if readyz.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("readyz status = %d; want %d", readyz.StatusCode, http.StatusServiceUnavailable)
	}

	metrics := mustRequest(t, client, http.MethodGet, service.metaURL+"/metrics", nil, nil)
	defer metrics.Body.Close()
	body, _ := io.ReadAll(metrics.Body)
	if !bytes.Contains(body, []byte(`dependency_up{dependency="postgres"} 0`)) {
		t.Fatalf("metrics missing dependency_up 0 for postgres")
	}
}

// Runs only when CONFORMANCE_DATABASE_URL points at a migrated Postgres.
func TestPostgresDependencyBecomesReady(t *testing.T) {
	databaseURL := os.Getenv("CONFORMANCE_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set CONFORMANCE_DATABASE_URL to run the postgres dependency conformance test")
	}

	service := startManagedService(t, serviceOptions{env: map[string]string{
		"DEPENDENCIES": "postgres",
		"DATABASE_URL": databaseURL,
	}})
	t.Cleanup(func() { stopService(t, service) })

	client := &http.Client{Timeout: 5 * time.Second}
	metrics := mustRequest(t, client, http.MethodGet, service.metaURL+"/metrics", nil, nil)
	defer metrics.Body.Close()
	body, _ := io.ReadAll(metrics.Body)
	if !bytes.Contains(body, []byte(`dependency_up{dependency="postgres"} 1`)) {
		t.Fatalf("metrics missing dependency_up 1 for postgres")
	}
}

// <<< postgres

func TestGracefulShutdown(t *testing.T) {
	service := startManagedService(t)
	stopService(t, service)

	client := &http.Client{Timeout: 2 * time.Second}
	req, err := http.NewRequest(http.MethodGet, service.appURL+"/", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	_, err = client.Do(req)
	if err == nil {
		t.Fatal("request unexpectedly succeeded after shutdown")
	}
}

func startServiceIfConfigured(t *testing.T) *serviceProcess {
	t.Helper()
	if os.Getenv("CONFORMANCE_BINARY") == "" {
		return nil
	}
	return startManagedService(t)
}

type serviceOptions struct {
	env map[string]string
	// skipReadyWait is for services that are expected to stay unready.
	skipReadyWait bool
}

func startManagedService(t *testing.T, opts ...serviceOptions) *serviceProcess {
	t.Helper()
	binary := requireBinary(t)
	var opt serviceOptions
	if len(opts) > 0 {
		opt = opts[0]
	}

	appPort := reservePort(t)
	metaPort := reservePort(t)
	appURL := "http://127.0.0.1:" + strconv.Itoa(appPort)
	metaURL := "http://127.0.0.1:" + strconv.Itoa(metaPort)

	cmd := exec.Command(binary)
	cmd.Dir = projectRoot(t)
	cmd.Env = append(os.Environ(),
		"DEPENDENCIES=",
		"DATABASE_URL=",
		"APP_ENV=development",
		"PORT="+strconv.Itoa(appPort),
		"META_HOST=127.0.0.1",
		"META_PORT="+strconv.Itoa(metaPort),
	)
	for key, value := range opt.env {
		cmd.Env = append(cmd.Env, key+"="+value)
	}

	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output

	if err := cmd.Start(); err != nil {
		t.Fatalf("start service: %v", err)
	}

	if opt.skipReadyWait {
		waitForListening(t, cmd, metaURL+"/healthz", &output)
	} else {
		waitForReady(t, cmd, appURL+"/", metaURL+"/readyz", &output)
	}

	return &serviceProcess{
		cmd:     cmd,
		appURL:  appURL,
		metaURL: metaURL,
	}
}

func stopService(t *testing.T, service *serviceProcess) {
	t.Helper()
	if service == nil || service.cmd == nil || service.cmd.Process == nil {
		return
	}

	_ = service.cmd.Process.Signal(syscall.SIGTERM)

	done := make(chan error, 1)
	go func() {
		done <- service.cmd.Wait()
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("service exit error: %v", err)
		}
	// Longer than SHUTDOWN_TIMEOUT (10s by default): the service must finish by its
	// own deadline. A client's spare, never-used connection can hold the server's
	// Shutdown for up to 5s, so a shorter wait here fails at random.
	case <-time.After(15 * time.Second):
		_ = service.cmd.Process.Kill()
		t.Fatal("timed out waiting for graceful shutdown")
	}

	service.cmd = nil
}

func runExpectingFailure(t *testing.T, binary string, overrides map[string]string) string {
	t.Helper()

	cmd := exec.Command(binary)
	cmd.Dir = projectRoot(t)
	cmd.Env = append(os.Environ(), "META_HOST=127.0.0.1", "DEPENDENCIES=", "DATABASE_URL=")
	for key, value := range overrides {
		cmd.Env = append(cmd.Env, key+"="+value)
	}

	output, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("command unexpectedly succeeded")
	}
	return string(output)
}

func targetURLs(t *testing.T, service *serviceProcess) (string, string) {
	t.Helper()
	if service != nil {
		return service.appURL, service.metaURL
	}

	baseURL := os.Getenv("APP_BASE_URL")
	metaURL := os.Getenv("META_BASE_URL")
	if baseURL == "" || metaURL == "" {
		t.Skip("set CONFORMANCE_BINARY or APP_BASE_URL and META_BASE_URL to run HTTP conformance")
	}
	return strings.TrimRight(baseURL, "/"), strings.TrimRight(metaURL, "/")
}

func requireBinary(t *testing.T) string {
	t.Helper()
	binary := os.Getenv("CONFORMANCE_BINARY")
	if binary == "" {
		t.Skip("set CONFORMANCE_BINARY to run process lifecycle conformance")
	}

	if !filepath.IsAbs(binary) {
		binary = filepath.Join(projectRoot(t), binary)
	}
	return binary
}

func waitForListening(t *testing.T, cmd *exec.Cmd, url string, output *bytes.Buffer) {
	t.Helper()
	deadline := time.Now().Add(pollTimeout)
	client := &http.Client{Timeout: 500 * time.Millisecond}
	for time.Now().Before(deadline) {
		if resp, err := client.Get(url); err == nil {
			resp.Body.Close()
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	t.Fatalf("service did not start listening: %s", output.String())
}

func waitForReady(t *testing.T, cmd *exec.Cmd, appURL, readyURL string, output *bytes.Buffer) {
	t.Helper()
	deadline := time.Now().Add(pollTimeout)
	client := &http.Client{Timeout: 500 * time.Millisecond}

	for time.Now().Before(deadline) {
		if cmd.ProcessState != nil && cmd.ProcessState.Exited() {
			t.Fatalf("service exited before ready: %s", output.String())
		}

		appResp, appErr := client.Get(appURL)
		if appErr == nil {
			appResp.Body.Close()
		}

		readyResp, readyErr := client.Get(readyURL)
		if readyErr == nil {
			readyResp.Body.Close()
		}

		if appErr == nil && readyErr == nil && readyResp.StatusCode == http.StatusOK {
			return
		}

		time.Sleep(100 * time.Millisecond)
	}

	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	_ = cmd.Wait()
	t.Fatalf("service did not become ready: %s", output.String())
}

func reservePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func projectRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("project root: %v", err)
	}
	return root
}

func mustRequest(t *testing.T, client *http.Client, method, url string, body io.Reader, headers map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("request %s %s: %v", method, url, err)
	}
	return resp
}

func assertHeader(t *testing.T, resp *http.Response, key string) {
	t.Helper()
	if resp.Header.Get(key) == "" {
		t.Fatalf("%s header missing", key)
	}
}

func assertHeaderValue(t *testing.T, resp *http.Response, key, want string) {
	t.Helper()
	if got := resp.Header.Get(key); got != want {
		t.Fatalf("%s = %q; want %q", key, got, want)
	}
}

func assertErrorCode(t *testing.T, resp *http.Response, wantStatus int, wantCode string) {
	t.Helper()
	if resp.StatusCode != wantStatus {
		t.Fatalf("status = %d; want %d", resp.StatusCode, wantStatus)
	}

	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	decodeJSON(t, resp.Body, &body)
	if body.Error.Code != wantCode {
		t.Fatalf("error.code = %q; want %q", body.Error.Code, wantCode)
	}
}

func decodeJSON(t *testing.T, body io.Reader, dst any) {
	t.Helper()
	if err := json.NewDecoder(body).Decode(dst); err != nil {
		t.Fatalf("decode json: %v", err)
	}
}

func TestProcessWaitHelper(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "true")
	if err := cmd.Run(); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("sanity check command failed: %v", err)
	}
}
