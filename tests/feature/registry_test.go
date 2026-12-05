package feature_test

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig"
	_ "github.com/caddyserver/caddy/v2/modules/standard"
	"github.com/devhammed/caddy-laravel"
	laravel "go.laravel.com"
	_ "modernc.org/sqlite"

	"app/bootstrap"
	"app/registry"
)

func TestEmbeddedRegistryIsServedByCaddyOverHTTPS(t *testing.T) {
	t.Setenv("APP_ENV", "testing")
	t.Setenv("APP_KEY", "base64:MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE=")
	databasePath := t.TempDir() + "/app.sqlite"
	t.Setenv("DATABASE_URL", "sqlite:"+databasePath)
	t.Setenv("SESSION_DRIVER", "memory")
	t.Setenv("CACHE_STORE", "memory")
	t.Setenv("QUEUE_CONNECTION", "sync")

	caddylaravel.SetOptionsFactory(func() laravel.Options {
		return bootstrap.Options()
	})

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}

	t.Setenv("APP_REGISTRY_STORAGE_PATH", t.TempDir())
	t.Setenv("APP_REGISTRY_HTTP_SECRET", "test-secret-at-least-32-bytes-long")
	t.Setenv("APP_PUBLIC_ORIGIN", fmt.Sprintf("https://localhost:%d", port))
	seedPATFixture(t, databasePath, "fixture-pat", "fixture-secret", "fixture-user", "repository:fixture:pull", time.Now().Add(time.Hour))
	seedPATFixture(t, databasePath, "docker-pat", "docker-secret", "docker-user", "repository:docker-fixture:pull,push", time.Now().Add(time.Hour))
	caddyfile := fmt.Sprintf(`{
	auto_https disable_redirects
}

localhost:%d {
	tls internal
	laravel
}`, port)
	adapter := caddyconfig.GetAdapter("caddyfile")
	if adapter == nil {
		t.Fatal("Caddyfile adapter is not registered")
	}
	config, _, err := adapter.Adapt([]byte(caddyfile), nil)
	if err != nil {
		t.Fatal(err)
	}

	if err := caddy.Load(config, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = caddy.Stop()
		_ = registry.Shutdown()
	})

	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true, ServerName: "localhost"},
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, fmt.Sprintf("127.0.0.1:%d", port))
			},
		},
	}
	var response *http.Response
	var requestErr error
	if !eventually(t, 10*time.Second, 100*time.Millisecond, func() bool {
		response, requestErr = client.Get(fmt.Sprintf("https://localhost:%d/v2/", port))
		return requestErr == nil
	}) {
		t.Fatalf("Caddy did not serve the embedded registry over HTTPS: %v", requestErr)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusUnauthorized {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("unexpected status: got %d, want %d, location %q, headers %v, body %q", response.StatusCode, http.StatusUnauthorized, response.Header.Get("Location"), response.Header, body)
	}
	if got := response.Header.Get("Docker-Distribution-Api-Version"); got != "registry/2.0" {
		t.Fatalf("unexpected registry API header: got %q", got)
	}
	if got := response.Header.Get("Set-Cookie"); got != "" {
		t.Fatalf("registry response unexpectedly set a browser cookie: %q", got)
	}
	if got := response.Header.Get("WWW-Authenticate"); !strings.HasPrefix(got, `Bearer realm="https://`) || !strings.HasSuffix(got, `/api/token",service="registry"`) {
		t.Fatalf("unexpected registry challenge: %q", got)
	}
	response.Body.Close()

	tokenRequest, err := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%d/api/token?service=registry&scope=repository:fixture:pull&offline_token=true", port), nil)
	if err != nil {
		t.Fatal(err)
	}
	tokenRequest.SetBasicAuth("fixture-pat", "fixture-secret")
	response, err = client.Do(tokenRequest)
	if err != nil {
		t.Fatal(err)
	}
	var tokenResponse struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Refresh     string `json:"refresh_token"`
	}
	if err := json.NewDecoder(response.Body).Decode(&tokenResponse); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || tokenResponse.Token == "" || tokenResponse.Token != tokenResponse.AccessToken || tokenResponse.ExpiresIn <= 0 || tokenResponse.Refresh != "" {
		t.Fatalf("unexpected token response: status=%d response=%+v", response.StatusCode, tokenResponse)
	}
	if len(tokenResponse.Token) != 43 {
		t.Fatalf("registry access token is not a 256-bit opaque bearer: length=%d", len(tokenResponse.Token))
	}

	requestToken := func(target, authorization string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	resourceURL := fmt.Sprintf("https://localhost:%d/v2/fixture/manifests/latest", port)
	response = requestToken(resourceURL, "Bearer "+tokenResponse.Token)
	if response.StatusCode == http.StatusUnauthorized {
		t.Fatal("granted pull scope was not accepted")
	}
	response.Body.Close()
	response = requestToken(fmt.Sprintf("https://localhost:%d/v2/other/manifests/latest", port), "Bearer "+tokenResponse.Token)
	if response.StatusCode != http.StatusUnauthorized || !strings.Contains(response.Header.Get("WWW-Authenticate"), `error="insufficient_scope"`) {
		t.Fatalf("resource outside issued scope was not rejected with a client challenge: status=%d header=%q", response.StatusCode, response.Header.Get("WWW-Authenticate"))
	}
	response.Body.Close()
	pushRequest, _ := http.NewRequest(http.MethodPut, resourceURL, strings.NewReader("manifest"))
	pushRequest.Header.Set("Authorization", "Bearer "+tokenResponse.Token)
	response, err = client.Do(pushRequest)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("pull-only bearer authorized a push action: status=%d", response.StatusCode)
	}
	response.Body.Close()
	db, err := sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE registry_personal_access_tokens SET scope_ceiling = 'repository:fixture:push' WHERE id = 'fixture-pat'`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	response = requestToken(resourceURL, "Bearer "+tokenResponse.Token)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("existing bearer retained a scope removed from its PAT: status=%d", response.StatusCode)
	}
	response.Body.Close()
	db, err = sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE registry_personal_access_tokens SET scope_ceiling = 'repository:fixture:pull' WHERE id = 'fixture-pat'`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	response = requestToken(resourceURL, "Bearer malformed token")
	if response.StatusCode != http.StatusUnauthorized || !strings.Contains(response.Header.Get("WWW-Authenticate"), `error="invalid_token"`) {
		t.Fatalf("malformed bearer was not rejected: status=%d header=%q", response.StatusCode, response.Header.Get("WWW-Authenticate"))
	}
	response.Body.Close()

	badService, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%d/api/token?service=other&scope=repository:fixture:pull", port), nil)
	badService.SetBasicAuth("fixture-pat", "fixture-secret")
	response, err = client.Do(badService)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("token service mismatch was accepted: status=%d", response.StatusCode)
	}
	badScope, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%d/api/token?service=registry&scope=repository:fixture:push", port), nil)
	badScope.SetBasicAuth("fixture-pat", "fixture-secret")
	response, err = client.Do(badScope)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusUnauthorized || !strings.Contains(response.Header.Get("WWW-Authenticate"), `error="insufficient_scope"`) {
		t.Fatalf("scope beyond PAT ceiling was not rejected: status=%d header=%q", response.StatusCode, response.Header.Get("WWW-Authenticate"))
	}
	response.Body.Close()
	malformedScope, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%d/api/token?service=registry&scope=not-a-scope", port), nil)
	malformedScope.SetBasicAuth("fixture-pat", "fixture-secret")
	response, err = client.Do(malformedScope)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("malformed requested scope was accepted: status=%d", response.StatusCode)
	}
	partialScope, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%d/api/token?service=registry&scope=repository:fixture:pull,push", port), nil)
	partialScope.SetBasicAuth("fixture-pat", "fixture-secret")
	response, err = client.Do(partialScope)
	if err != nil {
		t.Fatal(err)
	}
	var partialResponse tokenResponseFixture
	if err := json.NewDecoder(response.Body).Decode(&partialResponse); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || partialResponse.Scope != "repository:fixture:pull" {
		t.Fatalf("token response exceeded or failed to report the PAT grant ceiling: status=%d scope=%q", response.StatusCode, partialResponse.Scope)
	}
	refreshRequest, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("https://localhost:%d/api/token?grant_type=refresh_token&refresh_token=anything", port), nil)
	response, err = client.Do(refreshRequest)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("refresh grant was accepted: status=%d", response.StatusCode)
	}
	refreshGet, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%d/api/token?service=registry&grant_type=refresh_token", port), nil)
	refreshGet.SetBasicAuth("fixture-pat", "fixture-secret")
	response, err = client.Do(refreshGet)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("GET refresh grant was accepted: status=%d", response.StatusCode)
	}
	wrongPAT, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%d/api/token?service=registry&scope=repository:fixture:pull", port), nil)
	wrongPAT.SetBasicAuth("fixture-pat", "wrong-secret")
	response, err = client.Do(wrongPAT)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid PAT credential was accepted: status=%d", response.StatusCode)
	}

	request, err := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%d/v2/", port), nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+tokenResponse.Token)
	response, err = client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		t.Fatalf("opaque fixture bearer was not authorized through HTTPS: status=%d body=%q", response.StatusCode, body)
	}
	response.Body.Close()

	request, err = http.NewRequest(http.MethodPost, fmt.Sprintf("https://localhost:%d/v2/", port), nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err = client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("registry POST did not require registry authorization: got %d", response.StatusCode)
	}
	if got := response.Header.Get("Set-Cookie"); got != "" {
		t.Fatalf("registry request unexpectedly set a browser cookie: %q", got)
	}
	response.Body.Close()

	runDockerProtocol(t, databasePath, port)

	verifier := sha256.Sum256([]byte(tokenResponse.Token))
	db, err = sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE registry_access_tokens SET service = 'other' WHERE verifier = ?`, verifier[:]); err != nil {
		t.Fatal(err)
	}
	db.Close()
	response = requestToken(resourceURL, "Bearer "+tokenResponse.Token)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bearer bound to a different service was accepted: status=%d", response.StatusCode)
	}
	response.Body.Close()

	db, err = sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE registry_access_tokens SET service = 'registry' WHERE verifier = ?`, verifier[:]); err != nil {
		t.Fatal(err)
	}
	db.Close()
	response = requestToken(resourceURL, "Bearer "+tokenResponse.Token)
	if response.StatusCode == http.StatusUnauthorized {
		t.Fatal("restored service-bound bearer was not accepted")
	}
	response.Body.Close()

	db, err = sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE registry_access_tokens SET expires_at = ? WHERE verifier = ?`, time.Now().Add(-time.Second).Unix(), verifier[:]); err != nil {
		t.Fatal(err)
	}
	db.Close()
	response = requestToken(resourceURL, "Bearer "+tokenResponse.Token)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expired bearer was accepted: status=%d", response.StatusCode)
	}
	response.Body.Close()

	db, err = sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP TABLE registry_personal_access_tokens`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	response = requestToken(resourceURL, "Bearer "+tokenResponse.Token)
	defer response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("authorization did not fail closed when the database was unavailable: status=%d", response.StatusCode)
	}
}

func seedPATFixture(t *testing.T, path, id, secret, subject, scope string, expires time.Time) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS registry_personal_access_tokens (
		id TEXT PRIMARY KEY, secret_hash BLOB NOT NULL, subject TEXT NOT NULL,
		expires_at INTEGER NOT NULL, scope_ceiling TEXT NOT NULL, revoked_at INTEGER
	)`); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte(secret))
	if _, err := db.Exec(`INSERT INTO registry_personal_access_tokens(id, secret_hash, subject, expires_at, scope_ceiling)
		VALUES(?,?,?,?,?)`, id, hash[:], subject, expires.Unix(), scope); err != nil {
		t.Fatal(err)
	}
}

type tokenResponseFixture struct {
	Scope string `json:"scope"`
}

func runDockerProtocol(t *testing.T, databasePath string, port int) {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Log("Docker protocol validation skipped: docker CLI is unavailable")
		return
	}
	if output, err := exec.Command("docker", "info").CombinedOutput(); err != nil {
		t.Logf("Docker protocol validation skipped: daemon unavailable: %s", output)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	registry := fmt.Sprintf("localhost:%d", port)
	image := registry + "/docker-fixture:missing"
	configDir := t.TempDir()
	t.Setenv("DOCKER_CONFIG", configDir)
	defer func() {
		_ = exec.Command("docker", "image", "rm", image).Run()
		_ = exec.Command("docker", "logout", registry).Run()
	}()
	login := exec.CommandContext(ctx, "docker", "login", "--username", "docker-pat", "--password-stdin", registry)
	login.Env = append(os.Environ(), "DOCKER_CONFIG="+configDir)
	login.Stdin = strings.NewReader("docker-secret")
	if output, err := login.CombinedOutput(); err != nil {
		t.Fatalf("docker login failed: %v\n%s", err, output)
	}
	pull := exec.CommandContext(ctx, "docker", "pull", image)
	pull.Env = append(os.Environ(), "DOCKER_CONFIG="+configDir)
	output, err := pull.CombinedOutput()
	if err == nil || (!strings.Contains(string(output), "manifest unknown") && !strings.Contains(string(output), "not found")) {
		t.Fatalf("docker pull did not complete an authenticated scope exchange before the empty-repository response: err=%v\n%s", err, output)
	}
}

func eventually(t *testing.T, timeout, interval time.Duration, condition func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return true
		}
		time.Sleep(interval)
	}

	return false
}
