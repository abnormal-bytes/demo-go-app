package conformance

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// These need CONFORMANCE_DATABASE_URL to point at a migrated Postgres.
func postgresURL(t *testing.T) string {
	t.Helper()
	databaseURL := os.Getenv("CONFORMANCE_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set CONFORMANCE_DATABASE_URL to run the postgres conformance tests")
	}
	return databaseURL
}

func connect(t *testing.T, databaseURL string) *pgx.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect to postgres: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

func TestSessionsWithPostgres(t *testing.T) {
	databaseURL := postgresURL(t)
	service := startManagedService(t, serviceOptions{env: map[string]string{
		"DEPENDENCIES":     "postgres",
		"DATABASE_URL":     databaseURL,
		"SESSIONS_ENABLED": "true",
		"SESSION_STORE":    "postgres",
	}})
	t.Cleanup(func() { stopService(t, service) })

	conn := connect(t, databaseURL)
	ctx := context.Background()
	if _, err := conn.Exec(ctx, `DELETE FROM sessions`); err != nil {
		t.Fatalf("clearing sessions: %v", err)
	}

	issued := exerciseSessions(t, service.appURL)

	// The flow ended in logout: that session's row must be gone. (Replaying the
	// old cookie afterwards starts a new anonymous session, so the table is not
	// necessarily empty.)
	sum := sha256.Sum256([]byte(issued.Value))
	var left int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE id_hash = $1`, hex.EncodeToString(sum[:])).Scan(&left); err != nil || left != 0 {
		t.Fatalf("rows for the logged-out session = %d, %v; want 0", left, err)
	}
	if _, err := conn.Exec(ctx, `DELETE FROM sessions`); err != nil {
		t.Fatal(err)
	}

	client := &http.Client{Timeout: 5 * time.Second}
	resp := mustRequest(t, client, http.MethodGet, service.appURL+"/api/reference/session", nil, nil)
	resp.Body.Close()
	var token string
	for _, c := range resp.Cookies() {
		token = c.Value
	}
	var stored []string
	rows, err := conn.Query(ctx, `SELECT id_hash FROM sessions`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		stored = append(stored, id)
	}
	rows.Close()
	if len(stored) != 1 || token == "" || strings.Contains(stored[0], token) || stored[0] == issued.Value {
		t.Fatalf("stored ids = %v for cookie %q; want exactly one id that is a hash, not the cookie", stored, token)
	}
}

func TestCountersThroughTheDatabase(t *testing.T) {
	databaseURL := postgresURL(t)
	service := startManagedService(t, serviceOptions{env: map[string]string{
		"DEPENDENCIES": "postgres",
		"DATABASE_URL": databaseURL,
	}})
	t.Cleanup(func() { stopService(t, service) })

	conn := connect(t, databaseURL)
	if _, err := conn.Exec(context.Background(),
		`INSERT INTO counters (name, value) VALUES ('conformance', 0) ON CONFLICT (name) DO UPDATE SET value = 0`); err != nil {
		t.Fatalf("seeding the counter: %v", err)
	}

	client := &http.Client{Timeout: 5 * time.Second}
	var counter struct {
		Name  string `json:"name"`
		Value int64  `json:"value"`
	}
	for want := int64(1); want <= 2; want++ {
		resp := mustRequest(t, client, http.MethodPost, service.appURL+"/api/reference/counters/conformance/increment", nil, nil)
		decodeJSON(t, resp.Body, &counter)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || counter.Value != want {
			t.Fatalf("increment = %d, %+v; want 200 and value %d", resp.StatusCode, counter, want)
		}
	}
	resp := mustRequest(t, client, http.MethodGet, service.appURL+"/api/reference/counters/conformance", nil, nil)
	decodeJSON(t, resp.Body, &counter)
	resp.Body.Close()
	if counter.Value != 2 {
		t.Fatalf("get = %+v; want value 2", counter)
	}

	missing := mustRequest(t, client, http.MethodPost, service.appURL+"/api/reference/counters/never-created/increment", nil, nil)
	defer missing.Body.Close()
	assertErrorCode(t, missing, http.StatusNotFound, "not_found")
}
