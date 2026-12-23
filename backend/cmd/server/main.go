package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/nebari-dev/skillsctl/backend/internal/auth"
	"github.com/nebari-dev/skillsctl/backend/internal/seed"
	"github.com/nebari-dev/skillsctl/backend/internal/server"
	"github.com/nebari-dev/skillsctl/backend/internal/store/database"
	skillpkg "github.com/nebari-dev/skillsctl/internal/skillpkg"
	"github.com/nebari-dev/skillsctl/skills"
)

// buildVersion is the release this binary was built from, injected at build
// time with -ldflags "-X main.buildVersion=<version>". Local builds leave it
// at "dev".
var buildVersion = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		if err := checkHealth(os.Getenv("HEALTH_PORT")); err != nil {
			log.Fatalf("health check: %v", err)
		}
		return
	}

	port := envOr("PORT", "8080")

	dbCfg := database.Config{
		SQLitePath:  envOr("DB_PATH", "skillsctl.db"),
		URL:         os.Getenv("SKILLSCTL_DB_URL"),
		Schema:      os.Getenv("SKILLSCTL_DB_SCHEMA"),
		TablePrefix: os.Getenv("SKILLSCTL_DB_TABLE_PREFIX"),
	}
	repo, err := database.Open(context.Background(), dbCfg)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer func() { _ = repo.Close() }()

	authCfg := auth.Config{
		IssuerURL:      envOr("OIDC_ISSUER_URL", ""),
		ClientID:       envOr("OIDC_CLIENT_ID", ""),
		DeviceClientID: envOr("OIDC_DEVICE_CLIENT_ID", ""),
		AdminGroup:     adminGroup(),
		GroupsClaim:    envOr("OIDC_GROUPS_CLAIM", "groups"),
	}

	if (authCfg.IssuerURL == "") != (authCfg.ClientID == "") {
		log.Fatalf("OIDC_ISSUER_URL and OIDC_CLIENT_ID must both be set or both be empty")
	}

	var validator auth.TokenValidator
	if authCfg.IssuerURL != "" {
		v, err := auth.NewValidator(context.Background(), authCfg)
		if err != nil {
			log.Fatalf("init auth: %v", err)
		}
		validator = v
		log.Printf("auth enabled (issuer: %s)", authCfg.IssuerURL)
	} else if isDevMode() {
		log.Println("WARNING: running in dev mode with authentication disabled")
	} else {
		log.Fatalf("OIDC_ISSUER_URL is required. Set DEV_MODE=true to run without authentication.")
	}

	// Seed default skills (idempotent - skips if version already exists)
	skillsctlUsage, err := skills.FS.ReadFile("skillsctl-usage.md")
	if err != nil {
		log.Fatalf("read embedded skill: %v", err)
	}
	var seedStatus server.SeedStatus
	seedVersion, err := resolveSeedVersion(buildVersion, os.Getenv("APP_VERSION"))
	if err != nil {
		log.Printf("seed: refusing to seed (%v)", err)
		seedStatus.Declined = err.Error()
	} else {
		results, seedErr := seed.Run(context.Background(), repo, seedVersion, seed.DefaultSkills(skillsctlUsage))
		if seedErr != nil {
			log.Fatalf("seed skills: %v", seedErr)
		}
		seedStatus.Version = seedVersion
		seedStatus.Skills = results
	}

	defaults := skillpkg.DefaultLimits()
	limits := skillpkg.Limits{
		MaxPackedBytes: envInt64("LIMITS_MAX_PACKED_BYTES", defaults.MaxPackedBytes),
		MaxTotalBytes:  envInt64("LIMITS_MAX_TOTAL_BYTES", defaults.MaxTotalBytes),
		MaxFiles:       envInt("LIMITS_MAX_FILES", defaults.MaxFiles),
		MaxFileBytes:   envInt64("LIMITS_MAX_FILE_BYTES", defaults.MaxFileBytes),
	}

	handler := server.New(repo, validator, authCfg, server.WithLimits(limits), server.WithSeedStatus(buildVersion, seedStatus))

	host := listenHost(os.Getenv("LISTEN_HOST"), validator != nil)
	srv := newHTTPServer(net.JoinHostPort(host, port), handler.Handler())

	maxConnections := envInt("MAX_CONNECTIONS", defaultMaxConnections)
	if maxConnections < 0 {
		log.Fatalf("MAX_CONNECTIONS must not be negative")
	}
	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	if healthPort := os.Getenv("HEALTH_PORT"); healthPort != "" {
		healthLn, err := net.Listen("tcp", healthAddr(healthPort))
		if err != nil {
			log.Fatalf("listen for health checks: %v", err)
		}
		go func() { log.Fatalf("health check server failed: %v", newHealthServer().Serve(healthLn)) }()
	}

	log.Printf("starting server on %s (db: %s)", ln.Addr(), dbCfg)
	if err := srv.Serve(limitConnections(ln, maxConnections)); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}

// maxHeaderBytes leaves room for a token that lists many groups. The token is
// parsed before its signature is checked, so anyone can make the server parse
// this much. Go's default is 1 MB.
const maxHeaderBytes = 32 << 10

func newHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		MaxHeaderBytes:    maxHeaderBytes,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
}

// healthAddr is only reachable from inside the container. The health port has no
// connection limit, because filling it up would make the checks fail.
func healthAddr(port string) string {
	return net.JoinHostPort("127.0.0.1", port)
}

// newHealthServer answers health checks on a port of its own. Clients that use
// up the connections of the main port would otherwise make the checks fail, and
// Kubernetes would restart the server.
func newHealthServer() *http.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(http.ResponseWriter, *http.Request) {})
	return &http.Server{Handler: mux, ReadTimeout: 5 * time.Second}
}

// checkHealth is what the "healthcheck" argument runs. The image has no shell or
// curl that a Kubernetes probe could use instead.
func checkHealth(port string) error {
	if port == "" {
		return errors.New("HEALTH_PORT is not set")
	}
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{}} // no proxy
	resp, err := client.Get("http://" + healthAddr(port) + "/healthz")              //nolint:gosec // G704: always 127.0.0.1, the port comes from our own configuration
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("got status %s", resp.Status)
	}
	return nil
}

func envInt64(key string, fallback int64) int64 {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		log.Fatalf("invalid integer in env var %s: %v", key, err)
	}
	return n
}

func envInt(key string, fallback int) int {
	return int(envInt64(key, int64(fallback)))
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// resolveSeedVersion decides which version the embedded skills are published
// under. Seeded content comes from this binary, so the version must identify
// this binary: publishing under a version built from different content makes
// that version permanently wrong, because published versions are immutable.
//
// A stamped binary therefore refuses to seed when APP_VERSION disagrees with
// its own build version. That disagreement happens whenever a pod from an
// older image reads a configmap that a newer release already updated, which is
// exactly the window a rolling update opens.
//
// Unstamped builds (local development, "dev") have no version to compare
// against and fall back to APP_VERSION.
func resolveSeedVersion(build, appVersion string) (string, error) {
	if build == "" || build == "dev" {
		if appVersion == "" {
			return "0.0.0", nil
		}
		return appVersion, nil
	}
	if appVersion != "" && appVersion != build {
		return "", fmt.Errorf("APP_VERSION %q does not match build version %q; this binary must not publish skills as %s", appVersion, build, appVersion)
	}
	return build, nil
}

// adminGroup returns the group whose members are admins. Unlike with envOr, a
// variable that is set but empty has a meaning: there are no admins.
func adminGroup() string {
	if group, ok := os.LookupEnv("OIDC_ADMIN_GROUP"); ok {
		return group
	}
	return "skillsctl-admins"
}

// listenHost returns the address to listen on. Without authentication that is
// only this machine, unless host is set. Empty means all interfaces.
func listenHost(host string, authEnabled bool) string {
	if host == "" && !authEnabled {
		return "127.0.0.1"
	}
	return host
}

func isDevMode() bool {
	v := strings.ToLower(os.Getenv("DEV_MODE"))
	return v == "1" || v == "true" || v == "yes"
}
