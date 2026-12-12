package feature_test

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eslym/registry-auth/tests"
	"go.laravel.com/date"
	"go.laravel.com/db"
)

func TestRegistryTokenExpiryUsesApplicationClockOverHTTPS(t *testing.T) {
	app := newHTTPSApplication(t)
	now := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	app.clock.TravelTo(now)
	seedPATFixture(t, app.databasePath, "short-lived", "secret", "subject", "repository:fixture:pull", now.Add(time.Minute))
	issue := func(id string) *http.Response {
		request, _ := http.NewRequest("GET", app.origin+"/api/token?service=registry&scope=repository:fixture:pull", nil)
		request.SetBasicAuth(id, "secret")
		response, err := app.http.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		return response
	}
	response := issue("short-lived")
	var issued struct {
		Token     string `json:"token"`
		ExpiresIn int    `json:"expires_in"`
		IssuedAt  string `json:"issued_at"`
	}
	if err := json.NewDecoder(response.Body).Decode(&issued); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || issued.ExpiresIn != 60 || issued.IssuedAt != "2030-01-02T03:04:05Z" {
		t.Fatalf("incorrect deterministic parent-bounded issuance: status=%d issued=%+v", response.StatusCode, issued)
	}
	probe := func(want int) {
		request, _ := http.NewRequest("GET", app.origin+"/v2/", nil)
		request.Header.Set("Authorization", "Bearer "+issued.Token)
		response, err := app.http.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != want {
			t.Fatalf("probe at controlled time: got %d want %d", response.StatusCode, want)
		}
	}
	app.clock.TravelTo(now.Add(59 * time.Second))
	probe(http.StatusOK)
	app.clock.TravelTo(now.Add(time.Minute))
	probe(http.StatusUnauthorized)
	response = issue("short-lived")
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatal("expired parent issued another bearer")
	}
	seedPATFixture(t, app.databasePath, "long-lived", "secret", "subject", "repository:fixture:pull", now.Add(time.Hour))
	app.clock.TravelTo(now)
	response = issue("long-lived")
	if err := json.NewDecoder(response.Body).Decode(&issued); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || issued.ExpiresIn != 300 {
		t.Fatalf("incorrect default bearer lifetime: status=%d expires_in=%d", response.StatusCode, issued.ExpiresIn)
	}
	app.clock.TravelTo(now.Add(299 * time.Second))
	probe(http.StatusOK)
	app.clock.TravelTo(now.Add(5 * time.Minute))
	probe(http.StatusUnauthorized)
	response = issue("long-lived")
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatal("unexpired parent could not renew expired bearer")
	}
}

func TestRegistryTokenLifetimeIsConfigurable(t *testing.T) {
	app := newHTTPSApplicationWithEnv(t, map[string]string{"REGISTRY_ACCESS_TOKEN_LIFETIME": "2m"})
	now := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	app.clock.TravelTo(now)
	seedPATFixture(t, app.databasePath, "configured-lifetime", "secret", "subject", "repository:fixture:pull", now.Add(time.Hour))

	request, _ := http.NewRequest(http.MethodGet, app.origin+"/api/token?service=registry&scope=repository:fixture:pull", nil)
	request.SetBasicAuth("configured-lifetime", "secret")
	response, err := app.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	var issued struct {
		ExpiresIn int `json:"expires_in"`
	}
	if err := json.NewDecoder(response.Body).Decode(&issued); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || issued.ExpiresIn != 120 {
		t.Fatalf("configured bearer lifetime was not applied: status=%d expires_in=%d", response.StatusCode, issued.ExpiresIn)
	}
}

func TestRegistryLaravelServe(t *testing.T) {
	p := newRegistryProcess(t)
	port := strconv.Itoa(freePort(t))
	p.origin = "http://127.0.0.1:" + port
	p.startCommand([]string{"laravel", "serve"}, "SERVER_HOST=127.0.0.1", "SERVER_PORT="+port, "APP_PUBLIC_ORIGIN="+p.origin,
		"APP_BASE_PATH="+p.root, "DATABASE_URL=sqlite:./app.sqlite", "REGISTRY_STORAGE_PATH=storage/content")
	p.waitHealthy()
	if info, err := os.Stat(filepath.Join(p.root, "storage", "content")); err != nil || !info.IsDir() {
		t.Fatalf("registry content directory missing under application base path: %v", err)
	}

	response, err := p.client.Get(p.origin + "/v2/")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	challenge := response.Header.Get("WWW-Authenticate")
	if response.StatusCode != http.StatusUnauthorized || !strings.Contains(challenge, p.origin+"/api/token") {
		t.Fatalf("expected local registry challenge, got %d %q", response.StatusCode, challenge)
	}
	p.stop()
	if !strings.Contains(p.logs(), "registry owner stopped") {
		t.Fatal("development server did not release the registry")
	}
}

func TestRegistryProcessReloadAndShutdown(t *testing.T) {
	process := newRegistryProcess(t)
	clock := tests.New(t)
	seedPATFixture(t, filepath.Join(process.root, "app.sqlite"), "process-pat", "never-log-this-pat", "subject",
		"repository:fixture:pull", date.Now(clock.Context()).Add(time.Hour))
	process.start()
	process.waitHealthy()
	for range 3 {
		process.reload()
		process.waitHealthy()
		assertHTTPStatus(t, process.client, process.origin+"/v2/", http.StatusUnauthorized)
	}
	request, _ := http.NewRequest("GET", process.origin+"/api/token?"+url.Values{"service": {"registry"}}.Encode(), nil)
	request.SetBasicAuth("process-pat", "never-log-this-pat")
	response, err := process.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var issued struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(response.Body).Decode(&issued); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if issued.Token == "" {
		t.Fatal("process token issuance failed")
	}
	process.stop()
	logs := process.logs()
	if strings.Count(logs, "registry owner started") != 1 || strings.Count(logs, "registry owner stopped") != 1 {
		t.Fatalf("reload duplicated or leaked a registry owner:\n%s", logs)
	}
	if strings.Count(logs, "Laravel application closed") != 4 {
		t.Fatalf("Laravel generations were not all closed:\n%s", logs)
	}
	if got := strings.Count(logs, "registry browsing reconciliation completed"); got != 1 {
		t.Fatalf("reload started duplicate reconciliation workers or lost initial recovery: completions=%d\n%s", got, logs)
	}
	if strings.Contains(logs, "never-log-this-pat") || strings.Contains(logs, issued.Token) {
		t.Fatal("operational logs leaked reusable credentials")
	}
	// The same persistence can be reopened after supported shutdown.
	process.start()
	process.waitHealthy()
	process.stop()
}

func TestRepeatedCaddyReloadKeepsRegistryHealthyUnderSQLiteContention(t *testing.T) {
	process := newRegistryProcess(t)
	seedPATFixture(t, filepath.Join(process.root, "app.sqlite"), "reload-load-pat", "reload-load-secret",
		"reload-load-user", "repository:reload-load:pull", time.Now().Add(time.Hour))
	process.start()
	process.waitHealthy()

	const workers, reloads = 8, 12
	var successes atomic.Int64
	var failures atomic.Int64
	var slowest atomic.Int64
	var reloadPhase atomic.Int64
	reloadPhase.Store(-1)
	startedInReload := make([]atomic.Int64, reloads)
	completedInReload := make([]atomic.Int64, reloads)
	startedDuringCall := make([]atomic.Int64, reloads)
	completedDuringCall := make([]atomic.Int64, reloads)
	inFlightByReload := make([]atomic.Int64, reloads)
	var inFlight atomic.Int64
	var reloadCallActive atomic.Bool
	activity := make(chan struct{}, 1)
	failureDetails := make(chan string, 8)
	start := make(chan struct{})
	loadContext, cancelLoad := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancelLoad()
	var requests sync.WaitGroup
	for range workers {
		requests.Add(1)
		go func() {
			defer requests.Done()
			<-start
			for loadContext.Err() == nil {
				began := time.Now()
				var lastFailure string
				for range 4 {
					if loadContext.Err() != nil {
						return
					}
					phase := reloadPhase.Load()
					if phase >= 0 {
						startedInReload[phase].Add(1)
						inFlightByReload[phase].Add(1)
						if reloadCallActive.Load() {
							startedDuringCall[phase].Add(1)
						}
					}
					inFlight.Add(1)
					select {
					case activity <- struct{}{}:
					default:
					}
					err := issueReloadLoadToken(loadContext, process)
					inFlight.Add(-1)
					if phase >= 0 {
						inFlightByReload[phase].Add(-1)
					}
					if err == nil {
						lastFailure = ""
						successes.Add(1)
						if phase >= 0 {
							completedInReload[phase].Add(1)
							if reloadCallActive.Load() {
								completedDuringCall[phase].Add(1)
							}
						}
						break
					}
					if loadContext.Err() != nil {
						return
					}
					lastFailure = err.Error()
				}
				if lastFailure != "" {
					failures.Add(1)
					select {
					case failureDetails <- lastFailure:
					default:
					}
				}
				elapsed := time.Since(began).Nanoseconds()
				for prior := slowest.Load(); elapsed > prior && !slowest.CompareAndSwap(prior, elapsed); prior = slowest.Load() {
				}
			}
		}()
	}
	close(start)
	defer func() {
		cancelLoad()
		requests.Wait()
	}()
	fdBefore, rssBefore := processResources(t, process.command.Process.Pid)
	resourceSamples := make([]string, 0, reloads)
	var firstSampleFD int
	reloadSamples := make([]string, 0, reloads)
	for i := range reloads {
		reloadPhase.Store(int64(i))
		if err := waitForReloadTraffic(loadContext, &inFlightByReload[i], activity); err != nil {
			t.Fatalf("issuance traffic did not reach reload %d: %v", i+1, err)
		}
		inFlightAtStart := inFlight.Load()
		if inFlightAtStart == 0 {
			t.Fatalf("no token issuance was in flight at reload %d boundary", i+1)
		}
		completedBefore := completedDuringCall[i].Load()
		reloadCallActive.Store(true)
		if err := process.reloadContext(loadContext); err != nil {
			reloadCallActive.Store(false)
			reloadPhase.Store(-1)
			t.Fatalf("reload %d: %v", i+1, err)
		}
		inFlightAtReturn := inFlightByReload[i].Load()
		reloadCallActive.Store(false)
		reloadPhase.Store(-1)
		completedInCall := completedDuringCall[i].Load() - completedBefore
		if startedDuringCall[i].Load() == 0 || (completedInCall == 0 && inFlightAtReturn == 0) {
			t.Fatalf("reload %d had no measured issuance overlap: started_during_call=%d completed_during_call=%d in_flight_at_return=%d",
				i+1, startedDuringCall[i].Load(), completedInCall, inFlightAtReturn)
		}
		reloadSamples = append(reloadSamples, fmt.Sprintf("reload=%d in_flight_at_start=%d started_during_call=%d completed_during_call=%d in_flight_at_return=%d",
			i+1, inFlightAtStart, startedDuringCall[i].Load(), completedInCall, inFlightAtReturn))
		process.waitHealthy()
		if i%3 == 2 {
			fds, rss := processResources(t, process.command.Process.Pid)
			if firstSampleFD == 0 {
				firstSampleFD = fds
			}
			resourceSamples = append(resourceSamples, fmt.Sprintf("reload=%d fds=%d rss=%dKiB", i+1, fds, rss))
		}
	}
	cancelLoad()
	requests.Wait()
	close(failureDetails)
	var failuresSeen []string
	for detail := range failureDetails {
		failuresSeen = append(failuresSeen, detail)
	}
	for i := range reloads {
		if completedInReload[i].Load() == 0 {
			t.Fatalf("issuance started during reload %d did not complete successfully: successes=%d",
				i+1, completedInReload[i].Load())
		}
	}
	if failures.Load() != 0 {
		t.Fatalf("SQLite contention caused %d failed issuances; slowest=%s details=%v",
			failures.Load(), time.Duration(slowest.Load()), failuresSeen)
	}
	fdAfter, rssAfter := processResources(t, process.command.Process.Pid)
	if fdAfter > firstSampleFD+8 {
		t.Fatalf("process descriptors grew after the initial loaded sample: first=%d after=%d (allowance=8) samples=%v",
			firstSampleFD, fdAfter, resourceSamples)
	}
	process.stop()
	logs := process.logs()
	if got := strings.Count(logs, "registry owner started"); got != 1 {
		t.Fatalf("overlapping reloads started %d registry owners:\n%s", got, logs)
	}
	if got := strings.Count(logs, "registry owner stopped"); got != 1 {
		t.Fatalf("registry owner shutdown count=%d:\n%s", got, logs)
	}
	if got := strings.Count(logs, "registry browsing reconciliation completed"); got != 1 {
		t.Fatalf("reload started duplicate reconciliation workers: completions=%d\n%s", got, logs)
	}
	if strings.Contains(logs, "reload-load-secret") {
		t.Fatal("concurrent operational logs leaked the PAT secret")
	}
	t.Logf("SQLite token issuance across %d reloads: requests=%d max_latency=%s failures=%d fds(initial=%d loaded=%d final=%d) rss(initial=%d final=%d) resources=%v reload_activity=%v owners=1",
		reloads, successes.Load(), time.Duration(slowest.Load()), failures.Load(), fdBefore, firstSampleFD, fdAfter, rssBefore, rssAfter, resourceSamples, reloadSamples)
}

func issueReloadLoadToken(ctx context.Context, process *registryProcess) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet,
		process.origin+"/api/token?service=registry&scope=repository:reload-load:pull", nil)
	if err != nil {
		return err
	}
	request.SetBasicAuth("reload-load-pat", "reload-load-secret")
	response, err := process.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	var issued struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(response.Body).Decode(&issued); err != nil {
		return err
	}
	if response.StatusCode != http.StatusOK || issued.Token == "" {
		return fmt.Errorf("status=%d token=%t", response.StatusCode, issued.Token != "")
	}
	return nil
}

func waitForReloadTraffic(ctx context.Context, inFlight *atomic.Int64, activity <-chan struct{}) error {
	for inFlight.Load() == 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-activity:
		}
	}
	return nil
}

func processResources(t *testing.T, pid int) (int, int64) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("process resource sampling currently requires Linux /proc")
	}
	entries, err := os.ReadDir(fmt.Sprintf("/proc/%d/fd", pid))
	if err != nil {
		t.Fatalf("read process file descriptors: %v", err)
	}
	status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		t.Fatalf("read process status: %v", err)
	}
	var rss int64
	for _, line := range strings.Split(string(status), "\n") {
		if value, ok := strings.CutPrefix(line, "VmRSS:"); ok {
			fields := strings.Fields(value)
			if len(fields) > 0 {
				rss, err = strconv.ParseInt(fields[0], 10, 64)
				if err != nil {
					t.Fatalf("parse process RSS: %v", err)
				}
			}
		}
	}
	if rss == 0 {
		t.Fatal("process RSS was not reported")
	}
	return len(entries), rss
}

func TestDurableMaintenanceBarrierSurvivesCaddyReloadOverlap(t *testing.T) {
	process := newRegistryProcess(t)
	process.start()
	process.waitHealthy()

	database := openRegistryFixture(t, filepath.Join(process.root, "app.sqlite"))
	fixtureUpdate(t, database, "registry_maintenance", "id", 1, db.Values{
		"blocked": false, "ready": false, "actor": "operator",
		"outcome": "draining", "updated_at_unix": int64(1_800_000_000),
	})
	assertProcessStatus(t, process, http.MethodPost, "/v2/team/app/blobs/uploads/", http.StatusServiceUnavailable)

	process.reload()
	process.waitHealthy()
	assertProcessStatus(t, process, http.MethodPost, "/v2/team/app/blobs/uploads/", http.StatusServiceUnavailable)
	assertProcessStatus(t, process, http.MethodGet, "/v2/", http.StatusUnauthorized)
}

func TestResumableUploadCanContinueAfterProcessInterruption(t *testing.T) {
	process := newRegistryProcess(t)
	clock := tests.New(t)
	seedPATFixture(t, filepath.Join(process.root, "app.sqlite"), "resume-pat", "resume-secret", "resume-user",
		"repository:resume-fixture:pull,push", date.Now(clock.Context()).Add(time.Hour))
	process.start()
	process.waitHealthy()

	tokenRequest, err := http.NewRequest(http.MethodGet,
		process.origin+"/api/token?service=registry&scope=repository:resume-fixture:pull,push", nil)
	if err != nil {
		t.Fatal(err)
	}
	tokenRequest.SetBasicAuth("resume-pat", "resume-secret")
	tokenResponse, err := process.client.Do(tokenRequest)
	if err != nil {
		t.Fatal(err)
	}
	var issued struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(tokenResponse.Body).Decode(&issued); err != nil {
		t.Fatal(err)
	}
	tokenResponse.Body.Close()
	if tokenResponse.StatusCode != http.StatusOK || issued.Token == "" {
		t.Fatalf("token issuance failed: status=%d", tokenResponse.StatusCode)
	}

	start, err := http.NewRequest(http.MethodPost, process.origin+"/v2/resume-fixture/blobs/uploads/", nil)
	if err != nil {
		t.Fatal(err)
	}
	start.Header.Set("Authorization", "Bearer "+issued.Token)
	startResponse, err := process.client.Do(start)
	if err != nil {
		t.Fatal(err)
	}
	uploadURL := startResponse.Header.Get("Location")
	startResponse.Body.Close()
	if uploadURL == "" {
		t.Fatal("upload initiation did not return a resumable location")
	}
	if strings.HasPrefix(uploadURL, "/") {
		uploadURL = process.origin + uploadURL
	}

	chunk, err := http.NewRequest(http.MethodPatch, uploadURL, strings.NewReader("first "))
	if err != nil {
		t.Fatal(err)
	}
	chunk.Header.Set("Authorization", "Bearer "+issued.Token)
	chunk.Header.Set("Content-Type", "application/octet-stream")
	chunkResponse, err := process.client.Do(chunk)
	if err != nil {
		t.Fatal(err)
	}
	chunkResponse.Body.Close()
	if chunkResponse.StatusCode != http.StatusAccepted {
		t.Fatalf("initial chunk returned %d", chunkResponse.StatusCode)
	}
	if location := chunkResponse.Header.Get("Location"); location != "" {
		if strings.HasPrefix(location, "/") {
			location = process.origin + location
		}
		uploadURL = location
	}

	process.interrupt()
	process.start()
	process.waitHealthy()

	content := "first resumed"
	digest := sha256.Sum256([]byte(content))
	completeURL, err := url.Parse(uploadURL)
	if err != nil {
		t.Fatal(err)
	}
	query := completeURL.Query()
	query.Set("digest", "sha256:"+hex.EncodeToString(digest[:]))
	completeURL.RawQuery = query.Encode()
	complete, err := http.NewRequest(http.MethodPut, completeURL.String(),
		strings.NewReader("resumed"))
	if err != nil {
		t.Fatal(err)
	}
	complete.Header.Set("Authorization", "Bearer "+issued.Token)
	complete.Header.Set("Content-Type", "application/octet-stream")
	completed, err := process.client.Do(complete)
	if err != nil {
		t.Fatal(err)
	}
	completed.Body.Close()
	if completed.StatusCode != http.StatusCreated {
		t.Fatalf("resumed upload completion returned %d", completed.StatusCode)
	}
	process.stop()
}

func TestPublicFailedMaintenanceRecoverySurvivesProcessRestart(t *testing.T) {
	process := newRegistryProcess(t)
	bootstrap := exec.CommandContext(t.Context(), process.binary, "laravel", "admin:bootstrap", "--email=admin@example.test")
	bootstrap.Env = process.env
	invitation, err := bootstrap.Output()
	if err != nil {
		t.Fatalf("bootstrap administrator: %v", err)
	}
	database := openRegistryFixture(t, filepath.Join(process.root, "app.sqlite"))
	if _, err := database.Pool().ExecContext(t.Context(), `CREATE TRIGGER reject_draining BEFORE UPDATE ON registry_maintenance
		WHEN NEW.outcome = 'draining' BEGIN SELECT RAISE(ABORT, 'simulated transition failure'); END`); err != nil {
		t.Fatal(err)
	}

	process.start()
	process.waitHealthy()

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	browser := exec.CommandContext(ctx, "bun", "tests/browser/maintenance-restart.ts")
	browser.Dir = "../.."
	browser.Env = append(os.Environ(), "TEST_ORIGIN="+process.origin, "TEST_INVITATION="+strings.TrimSpace(string(invitation)))
	stdin, err := browser.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := browser.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	browser.Stderr = &stderr
	if err := browser.Start(); err != nil {
		t.Fatal(err)
	}

	scanner := bufio.NewScanner(stdout)
	var output strings.Builder
	marker := false
	for scanner.Scan() {
		line := scanner.Text()
		output.WriteString(line)
		output.WriteByte('\n')
		if line == "MAINTENANCE_FAILED_VISIBLE" {
			marker = true
			break
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read browser output: %v\n%s%s", err, output.String(), stderr.String())
	}
	if !marker {
		t.Fatalf("browser did not show the persisted failed transition: %s%s", output.String(), stderr.String())
	}

	if _, err := database.Pool().ExecContext(t.Context(), "DROP TRIGGER reject_draining"); err != nil {
		t.Fatal(err)
	}
	process.stop()
	process.start()
	process.waitHealthy()
	assertProcessStatus(t, process, http.MethodPost, "/v2/process-restart/blobs/uploads/", http.StatusServiceUnavailable)
	if _, err := fmt.Fprintln(stdin, "continue"); err != nil {
		t.Fatal(err)
	}
	_ = stdin.Close()

	recovered := false
	for scanner.Scan() {
		line := scanner.Text()
		output.WriteString(line)
		output.WriteByte('\n')
		if line == "MAINTENANCE_RECOVERED" {
			recovered = true
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read browser output: %v\n%s%s", err, output.String(), stderr.String())
	}
	if err := browser.Wait(); err != nil {
		t.Fatalf("public maintenance recovery: %v\n%s%s", err, output.String(), stderr.String())
	}
	if !recovered {
		t.Fatalf("browser did not recover maintenance: %s%s", output.String(), stderr.String())
	}
	process.stop()
}

func TestCaddyReloadOverlapsGarbageCollectionDrainingAnAdmittedUpload(t *testing.T) {
	process := newRegistryProcess(t)
	bootstrap := exec.CommandContext(t.Context(), process.binary, "laravel", "admin:bootstrap", "--email=admin@example.test")
	bootstrap.Env = process.env
	invitation, err := bootstrap.Output()
	if err != nil {
		t.Fatalf("bootstrap administrator: %v", err)
	}
	seedPATFixture(t, filepath.Join(process.root, "app.sqlite"), "reload-gc-pat", "reload-gc-secret",
		"reload-gc-user", "repository:reload-gc-fixture:pull,push", time.Now().Add(time.Hour))
	process.start()
	process.waitHealthy()

	tokenRequest, err := http.NewRequest(http.MethodGet,
		process.origin+"/api/token?service=registry&scope=repository:reload-gc-fixture:pull,push", nil)
	if err != nil {
		t.Fatal(err)
	}
	tokenRequest.SetBasicAuth("reload-gc-pat", "reload-gc-secret")
	tokenResponse, err := process.client.Do(tokenRequest)
	if err != nil {
		t.Fatal(err)
	}
	var issued struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(tokenResponse.Body).Decode(&issued); err != nil {
		t.Fatal(err)
	}
	tokenResponse.Body.Close()
	if tokenResponse.StatusCode != http.StatusOK || issued.Token == "" {
		t.Fatalf("issue registry token: status=%d", tokenResponse.StatusCode)
	}

	start, err := http.NewRequest(http.MethodPost, process.origin+"/v2/reload-gc-fixture/blobs/uploads/", nil)
	if err != nil {
		t.Fatal(err)
	}
	start.Header.Set("Authorization", "Bearer "+issued.Token)
	startResponse, err := process.client.Do(start)
	if err != nil {
		t.Fatal(err)
	}
	uploadURL := startResponse.Header.Get("Location")
	startResponse.Body.Close()
	if strings.HasPrefix(uploadURL, "/") {
		uploadURL = process.origin + uploadURL
	}
	if uploadURL == "" {
		t.Fatal("upload initiation did not return a resumable location")
	}

	reader, writer := io.Pipe()
	t.Cleanup(func() { _ = writer.Close() })
	chunk, err := http.NewRequest(http.MethodPatch, uploadURL, reader)
	if err != nil {
		t.Fatal(err)
	}
	chunk.Header.Set("Authorization", "Bearer "+issued.Token)
	chunk.Header.Set("Content-Type", "application/octet-stream")
	chunk.Header.Set("Expect", "100-continue")
	continueSent := make(chan struct{})
	chunk = chunk.WithContext(httptrace.WithClientTrace(chunk.Context(), &httptrace.ClientTrace{
		Got100Continue: func() { close(continueSent) },
	}))
	uploadDone := make(chan error, 1)
	go func() {
		response, err := process.client.Do(chunk)
		if err == nil {
			response.Body.Close()
			if response.StatusCode != http.StatusAccepted {
				err = fmt.Errorf("streaming upload returned %d", response.StatusCode)
			}
		}
		uploadDone <- err
	}()
	select {
	case <-continueSent:
	case err := <-uploadDone:
		t.Fatalf("upload was not admitted before GC: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("server did not admit streaming upload")
	}
	if _, err := writer.Write([]byte("held upload chunk")); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	browser := exec.CommandContext(ctx, "bun", "tests/browser/maintenance-reload-gc.ts")
	browser.Dir = "../.."
	browser.Env = append(os.Environ(),
		"TEST_ORIGIN="+process.origin,
		"TEST_INVITATION="+strings.TrimSpace(string(invitation)),
		"PLAYWRIGHT_EXECUTABLE_PATH=/opt/chromium/chromium_headless_shell-1255/chrome-headless-shell-linux64/chrome-headless-shell")
	stdin, err := browser.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := browser.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	browser.Stderr = &stderr
	if err := browser.Start(); err != nil {
		t.Fatal(err)
	}

	scanner := bufio.NewScanner(stdout)
	var output strings.Builder
	draining := false
	for scanner.Scan() {
		line := scanner.Text()
		output.WriteString(line + "\n")
		if line == "GC_DRAINING" {
			draining = true
			break
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read browser output: %v\n%s%s", err, output.String(), stderr.String())
	}
	if !draining {
		t.Fatalf("browser did not observe durable GC draining state: %s%s", output.String(), stderr.String())
	}
	assertProcessStatus(t, process, http.MethodPost, "/v2/reload-gc-fixture/blobs/uploads/", http.StatusServiceUnavailable)
	process.reload()
	process.waitHealthy()
	assertProcessStatus(t, process, http.MethodPost, "/v2/reload-gc-fixture/blobs/uploads/", http.StatusServiceUnavailable)

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-uploadDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("admitted upload did not drain after Caddy reload")
	}
	if _, err := fmt.Fprintln(stdin, "continue"); err != nil {
		t.Fatal(err)
	}
	_ = stdin.Close()

	recovered := false
	for scanner.Scan() {
		line := scanner.Text()
		output.WriteString(line + "\n")
		if line == "GC_RELOAD_RECOVERED" {
			recovered = true
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read browser output: %v\n%s%s", err, output.String(), stderr.String())
	}
	if err := browser.Wait(); err != nil {
		t.Fatalf("GC across Caddy reload: %v\n%s%s\n%s", err, output.String(), stderr.String(), process.logs())
	}
	if !recovered {
		t.Fatalf("browser did not complete GC and explicit recovery: %s%s", output.String(), stderr.String())
	}
	reopened, err := http.NewRequest(http.MethodPost, process.origin+"/v2/reload-gc-fixture/blobs/uploads/", nil)
	if err != nil {
		t.Fatal(err)
	}
	reopened.Header.Set("Authorization", "Bearer "+issued.Token)
	reopenedResponse, err := process.client.Do(reopened)
	if err != nil {
		t.Fatal(err)
	}
	reopenedResponse.Body.Close()
	if reopenedResponse.StatusCode != http.StatusAccepted {
		t.Fatalf("authorized write after recovery returned %d", reopenedResponse.StatusCode)
	}
	process.stop()
}

func assertProcessStatus(t *testing.T, process *registryProcess, method, path string, want int) {
	t.Helper()
	request, err := http.NewRequest(method, process.origin+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := process.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != want {
		t.Fatalf("%s %s: got %d want %d", method, path, response.StatusCode, want)
	}
}

func TestRegistryStartupRejectsInvalidStorageSettings(t *testing.T) {
	process := newRegistryProcess(t)
	for _, scenario := range []struct {
		name    string
		env     []string
		message string
	}{
		{"unknown backend", []string{"REGISTRY_STORAGE=unknown"}, "storage must be filesystem or s3"},
		{"short HTTP secret", []string{"REGISTRY_HTTP_SECRET=short"}, "secret must contain at least 32 bytes"},
		{"unsafe public origin", []string{"APP_PUBLIC_ORIGIN=http://registry.example.test"}, "HTTPS except for loopback development origins"},
		{"invalid access-token lifetime", []string{"REGISTRY_ACCESS_TOKEN_LIFETIME=0s"}, "access-token lifetime must be positive"},
		{"incomplete S3", []string{"REGISTRY_STORAGE=s3", "REGISTRY_S3_BUCKET=", "REGISTRY_S3_REGION="}, "S3 bucket and region are required"},
		{"unsafe S3 endpoint", []string{"REGISTRY_STORAGE=s3", "REGISTRY_S3_BUCKET=fixture", "REGISTRY_S3_REGION=us-east-1", "REGISTRY_S3_ENDPOINT=http://example.com"}, "S3 endpoint must be an HTTPS URL"},
		{"incomplete S3 credentials", []string{"REGISTRY_STORAGE=s3", "REGISTRY_S3_BUCKET=fixture", "REGISTRY_S3_REGION=us-east-1", "REGISTRY_S3_ACCESS_KEY=only-one", "REGISTRY_S3_SECRET_KEY="}, "keys must be provided together"},
		{"shared persistence boundary", []string{"REGISTRY_STORAGE_PATH=" + process.root}, "database must be separate"},
		{"relative overlap", []string{"APP_BASE_PATH=" + process.root, "DATABASE_URL=sqlite:./app.sqlite", "REGISTRY_STORAGE_PATH=content/.."}, "database must be separate"},
		{"empty storage path", []string{"REGISTRY_STORAGE_PATH="}, "registry storage path"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			process.start(scenario.env...)
			select {
			case err := <-process.done:
				if err == nil {
					t.Fatal("unsafe configuration started successfully")
				}
			case <-time.After(15 * time.Second):
				t.Fatal("unsafe startup did not fail promptly")
			}
			_ = process.log.Close()
			process.command = nil
			if !strings.Contains(process.logs(), scenario.message) {
				t.Fatalf("missing actionable startup error:\n%s", process.logs())
			}
		})
	}
	process.start()
	process.waitHealthy()
	process.stop()
	t.Run("configured S3 driver constructs without local filesystem settings", func(t *testing.T) {
		process.start("REGISTRY_STORAGE=s3", "REGISTRY_STORAGE_PATH=",
			"REGISTRY_S3_BUCKET=configuration-fixture", "REGISTRY_S3_REGION=us-east-1",
			"REGISTRY_S3_ACCESS_KEY=fixture", "REGISTRY_S3_SECRET_KEY=fixture")
		process.waitHealthy()
		assertHTTPStatus(t, process.client, process.origin+"/v2/", http.StatusUnauthorized)
		process.stop()
		if !strings.Contains(process.logs(), "registry owner started storage=s3") {
			t.Fatalf("S3 backend was not selected:\n%s", process.logs())
		}
	})
	t.Run("later provisioning failure releases acquired resources", func(t *testing.T) {
		process.configPath = filepath.Join(process.root, "failure.json")
		config := `{"admin":{"listen":` + fmt.Sprintf("%q", process.admin) + `},"apps":{"http":{"servers":{"failure":{"listen":[":0"],"routes":[{"handle":[{"handler":"laravel"},{"handler":"encode","encodings":{"not_registered":{}}}]}]}}}}}`
		if err := os.WriteFile(process.configPath, []byte(config), 0600); err != nil {
			t.Fatal(err)
		}
		process.start()
		select {
		case err := <-process.done:
			if err == nil {
				t.Fatal("expected later provisioning error")
			}
		case <-time.After(15 * time.Second):
			t.Fatal("failed provisioning did not stop")
		}
		_ = process.log.Close()
		process.command = nil
		logs := process.logs()
		if strings.Count(logs, "registry owner started") != 1 || strings.Count(logs, "registry owner stopped") != 1 || strings.Count(logs, "Laravel application closed") != 1 {
			t.Fatalf("provisioning failure leaked application resources:\n%s", logs)
		}
	})
}
