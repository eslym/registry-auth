package feature_test

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	"github.com/eslym/registry-auth/app/opaqueauth"
	"github.com/eslym/registry-auth/app/services"
	"github.com/eslym/registry-auth/bootstrap"
)

type httpsApplication struct {
	origin       string
	http         *http.Client
	clock        *laraveltest.Client
	databasePath string
	resources    io.Closer
}

func newHTTPSApplication(t *testing.T) *httpsApplication {
	return newHTTPSApplicationWithEnv(t, nil)
}

func newHTTPSApplicationWithEnv(t *testing.T, extraEnv map[string]string) *httpsApplication {
	t.Helper()
	opaqueKey, err := opaqueauth.CreateSetup()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(nil)
	t.Cleanup(server.Close)
	origin := "https://" + server.Listener.Addr().String()
	path := filepath.Join(t.TempDir(), "application.sqlite")
	migrateRegistryFixture(t, path)
	var app *laravel.App
	options := bootstrap.Options()
	options.Services = laravel.BuildServices(func(env *config.Env, built *laravel.App) services.Services {
		app = built
		return services.New(env, built)
	})
	env := map[string]string{
		"APP_ENV": "testing", "DATABASE_URL": "sqlite:" + path,
		"REGISTRY_STORAGE": "filesystem", "REGISTRY_STORAGE_PATH": t.TempDir(),
		"REGISTRY_HTTP_SECRET":     "deterministic-test-secret-at-least-32-bytes",
		"APP_PUBLIC_ORIGIN":        origin,
		"AUTH_ENROLLMENT_LIFETIME": "",
		"SESSION_DRIVER":           "memory", "CACHE_STORE": "memory", "QUEUE_CONNECTION": "sync",
		"APP_KEY":                  "base64:MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE=",
		"AUTH_OPAQUE_SERVER_SETUP": opaqueKey,
	}
	for key, value := range extraEnv {
		env[key] = value
	}
	clock := laraveltest.New(t, options, laraveltest.Env(env))
	resources, err := services.From(clock.Context()).Start(clock.Context())
	if err != nil {
		t.Fatal(err)
	}
	p := &httpsApplication{origin: origin, http: server.Client(), clock: clock, databasePath: path, resources: resources}
	t.Cleanup(func() {
		if p.resources != nil {
			if err := p.resources.Close(); err != nil {
				t.Error(err)
			}
		}
	})
	server.Config.Handler = app
	server.StartTLS()
	p.http = server.Client()
	t.Cleanup(server.Close)
	return p
}

func (p *httpsApplication) restartRegistry(t *testing.T) {
	t.Helper()
	if err := p.resources.Close(); err != nil {
		t.Error(err)
	}
	resources, err := services.From(p.clock.Context()).Start(p.clock.Context())
	if err != nil {
		t.Fatal(err)
	}
	p.resources = resources
}

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

type registryProcess struct {
	t                                       *testing.T
	binary, root, origin, admin, configPath string
	env                                     []string
	command                                 *exec.Cmd
	logPath                                 string
	log                                     *os.File
	done                                    chan error
	client                                  *http.Client
}

func newRegistryProcess(t *testing.T) *registryProcess {
	t.Helper()
	root := t.TempDir()
	binary := filepath.Join(root, "registry-app")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".")
	build.Dir = "../.."
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build process harness: %v\n%s", err, output)
	}
	p := &registryProcess{t: t, root: root, binary: binary}
	opaqueKey, err := opaqueauth.CreateSetup()
	if err != nil {
		t.Fatal(err)
	}
	p.origin = fmt.Sprintf("https://localhost:%d", freePort(t))
	p.admin = fmt.Sprintf("127.0.0.1:%d", freePort(t))
	p.configPath = filepath.Join(root, "Caddyfile")
	caddyfile := fmt.Sprintf("{\n admin %s\n auto_https disable_redirects\n skip_install_trust\n}\n%s {\n tls internal\n laravel\n}\n", p.admin, p.origin)
	if err := os.WriteFile(p.configPath, []byte(caddyfile), 0600); err != nil {
		t.Fatal(err)
	}
	p.env = append(os.Environ(),
		"APP_ENV=testing", "DATABASE_URL=sqlite:"+filepath.Join(root, "app.sqlite"),
		"REGISTRY_STORAGE=filesystem", "REGISTRY_STORAGE_PATH="+filepath.Join(root, "content"),
		"REGISTRY_HTTP_SECRET=process-secret-at-least-thirty-two-bytes",
		"APP_PUBLIC_ORIGIN="+p.origin,
		"APP_KEY=base64:MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE=",
		"AUTH_OPAQUE_SERVER_SETUP="+opaqueKey,
		"SESSION_DRIVER=database", "CACHE_STORE=memory", "QUEUE_CONNECTION=sync",
		"XDG_DATA_HOME="+filepath.Join(root, "data"), "XDG_CONFIG_HOME="+filepath.Join(root, "config"),
	)
	migrate := exec.CommandContext(t.Context(), binary, "laravel", "migrate", "--force")
	migrate.Env = p.env
	if output, err := migrate.CombinedOutput(); err != nil {
		t.Fatalf("migrate command: %v\n%s", err, output)
	}
	p.client = &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	t.Cleanup(func() { p.stop() })
	return p
}

func (p *registryProcess) start(extra ...string) {
	p.t.Helper()
	args := []string{"run", "--config", p.configPath}
	if filepath.Ext(p.configPath) != ".json" {
		args = append(args, "--adapter", "caddyfile")
	}
	p.startCommand(args, extra...)
}

func (p *registryProcess) startCommand(args []string, extra ...string) {
	p.t.Helper()
	p.logPath = filepath.Join(p.root, fmt.Sprintf("process-%d.log", time.Now().UnixNano()))
	log, err := os.Create(p.logPath)
	if err != nil {
		p.t.Fatal(err)
	}
	p.log = log
	p.command = exec.Command(p.binary, args...)
	p.command.Env = append(append([]string{}, p.env...), extra...)
	p.command.Stdout, p.command.Stderr = log, log
	if err := p.command.Start(); err != nil {
		p.t.Fatal(err)
	}
	p.done = make(chan error, 1)
	go func() { p.done <- p.command.Wait() }()
}

func (p *registryProcess) waitHealthy() {
	p.t.Helper()
	if !eventually(p.t, 15*time.Second, 50*time.Millisecond, func() bool {
		response, err := p.client.Get(p.origin + "/up")
		if err != nil {
			return false
		}
		defer response.Body.Close()
		return response.StatusCode == http.StatusOK
	}) {
		p.t.Fatalf("process never became healthy:\n%s", p.logs())
	}
}

func (p *registryProcess) logs() string {
	data, err := os.ReadFile(p.logPath)
	if err != nil {
		p.t.Fatal(err)
	}
	return string(data)
}

func (p *registryProcess) stop() {
	if p.command == nil {
		return
	}
	if err := p.command.Process.Signal(syscall.SIGTERM); err != nil && !strings.Contains(err.Error(), "process already finished") {
		p.t.Error(err)
	}
	select {
	case err := <-p.done:
		if err != nil {
			p.t.Errorf("graceful process exit: %v\n%s", err, p.logs())
		}
	case <-time.After(15 * time.Second):
		_ = p.command.Process.Kill()
		<-p.done
		p.t.Error("process did not finish graceful shutdown")
	}
	_ = p.log.Close()
	p.command = nil
}

func (p *registryProcess) interrupt() {
	p.t.Helper()
	if p.command == nil {
		return
	}
	if err := p.command.Process.Kill(); err != nil {
		p.t.Fatal(err)
	}
	<-p.done
	_ = p.log.Close()
	p.command = nil
}

func (p *registryProcess) reload() {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(p.t.Context(), 15*time.Second)
	defer cancel()
	if err := p.reloadContext(ctx); err != nil {
		p.t.Fatal(err)
	}
}

func (p *registryProcess) reloadContext(ctx context.Context) error {
	command := exec.CommandContext(ctx, p.binary, "reload", "--config", p.configPath, "--adapter", "caddyfile", "--address", p.admin, "--force")
	command.Env = p.env
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("reload: %w\n%s", err, output)
	}
	return nil
}

func assertHTTPStatus(t *testing.T, client *http.Client, target string, want int) {
	t.Helper()
	response, err := client.Get(target)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != want {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("GET %s: got %d want %d: %s", target, response.StatusCode, want, body)
	}
}
