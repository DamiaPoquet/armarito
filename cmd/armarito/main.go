package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/DamiaPoquet/armarito/internal/api"
	"github.com/DamiaPoquet/armarito/internal/app"
	"github.com/DamiaPoquet/armarito/internal/config"
	"github.com/DamiaPoquet/armarito/internal/demo"
	"github.com/DamiaPoquet/armarito/internal/importer"
	"github.com/DamiaPoquet/armarito/internal/mcp"
	"github.com/DamiaPoquet/armarito/internal/web"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd := os.Args[1]
	args := os.Args[2:]

	var err error
	switch cmd {
	case "serve":
		err = runServe(args)
	case "mcp":
		err = runMCPStdio(args)
	case "import-grocy":
		err = runImportGrocy(args)
	case "migrate":
		err = runMigrate(args)
	case "healthcheck":
		err = runHealthcheck(args)
	case "version":
		fmt.Printf("armarito %s\n", api.Version)
		return
	default:
		usage()
		os.Exit(2)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "armarito %s error: %v\n", cmd, err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `Armarito — Self-hosted pantry, recipe, shopping list, and meal planner

Usage:
  armarito serve [--addr 127.0.0.1:8080] [--ingress-addr 0.0.0.0:8099] [--ha-options /data/options.json] [--db ./data/armarito.db] [--auth-mode local|disabled|reverse_proxy] [--demo]
  armarito mcp [--db ./data/armarito.db]
  armarito import-grocy --source /path/to/grocy.db [--target ./data/armarito.db] [--media-src /path/to/storage] [--dry-run]
  armarito migrate [--db ./data/armarito.db]
  armarito healthcheck [--url http://127.0.0.1:8080/api/v1/healthz] [--timeout 3s]
  armarito version
`)
}

func runServe(args []string) error {
	cfg := config.Default()

	// Pre-scan --ha-options so Home Assistant settings load before command-line overrides.
	haOptionsPath := cfg.HAOptionsPath
	for i := 0; i < len(args); i++ {
		if args[i] == "--ha-options" && i+1 < len(args) {
			haOptionsPath = args[i+1]
		} else if strings.HasPrefix(args[i], "--ha-options=") {
			haOptionsPath = strings.TrimPrefix(args[i], "--ha-options=")
		}
	}
	loadedHA, err := cfg.LoadHAOptions(haOptionsPath)
	if err != nil {
		return err
	}

	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	fs.StringVar(&cfg.Addr, "addr", cfg.Addr, "Address and port to listen on")
	fs.StringVar(&cfg.IngressAddr, "ingress-addr", cfg.IngressAddr, "Optional Home Assistant sidebar port (for example 0.0.0.0:8099)")
	fs.StringVar(&cfg.IngressProxyIP, "ingress-proxy-ip", cfg.IngressProxyIP, "Trusted Home Assistant proxy IP address for the sidebar port")
	fs.StringVar(&cfg.HAOptionsPath, "ha-options", haOptionsPath, "Optional path to Home Assistant's options.json settings file")
	fs.StringVar(&cfg.DBPath, "db", cfg.DBPath, "Path to the Armarito database file")
	fs.StringVar(&cfg.MediaDir, "media-dir", cfg.MediaDir, "Folder for uploaded photos")
	authMode := string(cfg.AuthMode)
	fs.StringVar(&authMode, "auth-mode", authMode, "Sign-in mode: local, disabled, or reverse_proxy")
	fs.BoolVar(&cfg.Demo, "demo", cfg.Demo, "Load sample kitchen data when starting with an empty database")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg.AuthMode = config.AuthMode(authMode)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	a, err := app.New(ctx, cfg)
	if err != nil {
		return err
	}
	defer a.Close()

	if cfg.Demo {
		res, err := demo.SeedIfEmpty(ctx, a)
		if err != nil {
			return fmt.Errorf("load sample data: %w", err)
		}
		if res.Seeded {
			slog.Info("loaded sample kitchen data", "username", res.Username, "password", res.Password, "api_key", res.APIKey)
		}
	}

	webHandler, err := web.NewHandler(a)
	if err != nil {
		return fmt.Errorf("start web interface: %w", err)
	}
	apiHandler := api.NewHandler(a)
	mcpHandler := mcp.NewHTTPHandler(mcp.NewServer(a))

	root := http.NewServeMux()
	root.Handle("/api/v1/", apiHandler)
	root.Handle("/mcp", mcpHandler)
	root.Handle("/", api.SecurityHeadersMiddleware(webHandler))

	servers := []*http.Server{
		{
			Addr:              cfg.Addr,
			Handler:           root,
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       120 * time.Second,
		},
	}
	if strings.TrimSpace(cfg.IngressAddr) != "" {
		servers = append(servers, &http.Server{
			Addr:              cfg.IngressAddr,
			Handler:           api.HomeAssistantIngressMiddleware(cfg.IngressProxyIP, root),
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       120 * time.Second,
		})
	}

	errCh := make(chan error, len(servers))
	slog.Info("armarito is running",
		"addr", cfg.Addr,
		"ingress_addr", cfg.IngressAddr,
		"ha_options_loaded", loadedHA,
		"db", cfg.DBPath,
		"auth_mode", cfg.AuthMode,
	)
	for _, srv := range servers {
		s := srv
		go func() {
			if err := s.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- err
			}
		}()
	}

	select {
	case <-ctx.Done():
		slog.Info("stopping armarito")
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var firstErr error
		for _, srv := range servers {
			if err := srv.Shutdown(shutCtx); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		return firstErr
	case err := <-errCh:
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for _, srv := range servers {
			_ = srv.Shutdown(shutCtx)
		}
		return err
	}
}

func runMCPStdio(args []string) error {
	cfg := config.Default()
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	fs.StringVar(&cfg.DBPath, "db", cfg.DBPath, "Path to the Armarito database file")
	fs.StringVar(&cfg.MediaDir, "media-dir", cfg.MediaDir, "Folder for uploaded photos")
	if err := fs.Parse(args); err != nil {
		return err
	}

	// Send logs to stderr so stdout only carries assistant messages.
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	a, err := app.New(ctx, cfg)
	if err != nil {
		return err
	}
	defer a.Close()

	srv := mcp.NewServer(a)
	return srv.ServeStdio(ctx, os.Stdin, os.Stdout)
}

func runImportGrocy(args []string) error {
	cfg := config.Default()
	var opts importer.Options
	opts.TargetDB = cfg.DBPath
	opts.MediaDst = cfg.MediaDir

	fs := flag.NewFlagSet("import-grocy", flag.ExitOnError)
	fs.StringVar(&opts.SourceDB, "source", "", "Path to your existing grocy.db file")
	fs.StringVar(&opts.TargetDB, "target", opts.TargetDB, "Path to the new Armarito database file")
	fs.StringVar(&opts.MediaSrc, "media-src", "", "Optional Grocy storage folder containing pictures")
	fs.StringVar(&opts.MediaDst, "media-dst", opts.MediaDst, "Optional Armarito photos folder")
	fs.BoolVar(&opts.DryRun, "dry-run", false, "Preview what will be imported without writing anything")
	if err := fs.Parse(args); err != nil {
		return err
	}

	rep, err := importer.ImportGrocy(context.Background(), opts)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(rep)
}

func runMigrate(args []string) error {
	cfg := config.Default()
	fs := flag.NewFlagSet("migrate", flag.ExitOnError)
	fs.StringVar(&cfg.DBPath, "db", cfg.DBPath, "Path to the Armarito database file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	a, err := app.New(context.Background(), cfg)
	if err != nil {
		return err
	}
	defer a.Close()
	fmt.Printf("database is up to date: %s\n", cfg.DBPath)
	return nil
}

func runHealthcheck(args []string) error {
	cfg := config.Default()
	defaultURL := healthURLFromAddr(cfg.Addr)
	var targetURL string
	var timeout time.Duration

	fs := flag.NewFlagSet("healthcheck", flag.ExitOnError)
	fs.StringVar(&targetURL, "url", defaultURL, "Health check URL")
	fs.DurationVar(&timeout, "timeout", 3*time.Second, "Maximum time to wait for a response")
	if err := fs.Parse(args); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("server returned status %s", resp.Status)
	}
	return nil
}

func healthURLFromAddr(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://127.0.0.1:8080/api/v1/healthz"
	}
	host = strings.TrimSpace(host)
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/api/v1/healthz"
}
