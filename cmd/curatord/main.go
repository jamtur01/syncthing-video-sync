package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jamtur01/curator/internal/config"
	"github.com/jamtur01/curator/internal/curator"
	"github.com/jamtur01/curator/internal/jellyfin"
	"github.com/jamtur01/curator/internal/network"
	"github.com/jamtur01/curator/internal/sync"
	"github.com/robfig/cron/v3"
	"github.com/spf13/cobra"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

var (
	cfgFile    string
	httpAddr   string
	runOnStart bool
	verbose    bool
)

func main() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

var rootCmd = &cobra.Command{
	Use:   "curatord",
	Short: "Curator daemon for scheduled content curation",
	Long: `Curatord is a background daemon that runs the curator on a schedule.

It periodically checks Jellyfin for content updates and manages the
priority folder that Syncthing syncs to your laptop.

The daemon also provides an HTTP API for status checks and manual triggers.`,
	RunE: runDaemon,
}

func init() {
	rootCmd.Flags().StringVarP(&cfgFile, "config", "c", "", "config file (default: ./curator.yaml)")
	rootCmd.Flags().StringVarP(&httpAddr, "http", "H", ":8080", "HTTP API listen address")
	rootCmd.Flags().BoolVar(&runOnStart, "run-on-start", true, "run curator immediately on start")
	rootCmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "enable verbose/debug logging")
}

type daemon struct {
	cfg            *config.Config
	logger         *zap.Logger
	curator        *curator.Curator
	jellyfin       *jellyfin.Client
	syncthing      *sync.SyncthingClient
	networkChecker *network.Checker
	cron           *cron.Cron
	lastRun        time.Time
	lastStats      *curator.SyncStats
	runCount       int
}

func runDaemon(cmd *cobra.Command, args []string) error {
	// Setup logger
	logger := getLogger()
	defer logger.Sync()

	logger.Info("starting curatord")

	// Load config
	cfg, err := config.Load(cfgFile)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}

	// Create Jellyfin client
	jfClient := jellyfin.NewClient(cfg.Jellyfin.URL, cfg.Jellyfin.APIKey, cfg.Jellyfin.UserID, logger)

	// If no user ID, try to get it from username
	if cfg.Jellyfin.UserID == "" && cfg.Jellyfin.Username != "" {
		logger.Info("resolving jellyfin user ID from username", zap.String("username", cfg.Jellyfin.Username))
		userID, err := jfClient.GetUserIDByName(cfg.Jellyfin.Username)
		if err != nil {
			return fmt.Errorf("getting user ID for username %q: %w", cfg.Jellyfin.Username, err)
		}
		jfClient.SetUserID(userID)
		logger.Info("resolved user ID", zap.String("username", cfg.Jellyfin.Username), zap.String("user_id", userID))
	} else if cfg.Jellyfin.UserID != "" {
		logger.Info("using configured jellyfin user ID", zap.String("user_id", cfg.Jellyfin.UserID))
	}

	// Create network checker
	netChecker, err := network.NewChecker(cfg.Network.AllowedNetworks, cfg.Network.NASIP, logger)
	if err != nil {
		return fmt.Errorf("creating network checker: %w", err)
	}

	// Create Syncthing client if configured
	var stClient *sync.SyncthingClient
	if cfg.Syncthing.APIURL != "" && cfg.Syncthing.APIKey != "" {
		stClient = sync.NewSyncthingClient(cfg.Syncthing.APIURL, cfg.Syncthing.APIKey, logger)
	}

	// Create daemon
	d := &daemon{
		cfg:            cfg,
		logger:         logger,
		curator:        curator.New(&cfg.Curator, jfClient, logger),
		jellyfin:       jfClient,
		syncthing:      stClient,
		networkChecker: netChecker,
		cron:           cron.New(),
	}

	// Setup cron job
	schedule := cfg.Curator.Schedule
	if schedule == "" {
		schedule = "0 */4 * * *" // Default: every 4 hours
	}

	_, err = d.cron.AddFunc(schedule, func() {
		d.runCuration()
	})
	if err != nil {
		return fmt.Errorf("invalid cron schedule: %w", err)
	}

	logger.Info("scheduled curation", zap.String("schedule", schedule))

	// Start cron
	d.cron.Start()

	// Run immediately if configured
	if runOnStart {
		go d.runCuration()
	}

	// Setup HTTP server
	mux := http.NewServeMux()
	mux.HandleFunc("/health", d.handleHealth)
	mux.HandleFunc("/status", d.handleStatus)
	mux.HandleFunc("/run", d.handleRun)
	mux.HandleFunc("/network", d.handleNetwork)
	mux.HandleFunc("/sync", d.handleSync)

	server := &http.Server{
		Addr:    httpAddr,
		Handler: mux,
	}

	// Start HTTP server
	go func() {
		logger.Info("starting HTTP server", zap.String("addr", httpAddr))
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("HTTP server error", zap.Error(err))
		}
	}()

	// Wait for shutdown signal
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	<-sigChan

	logger.Info("shutting down")

	// Stop cron
	ctx := d.cron.Stop()
	<-ctx.Done()

	// Shutdown HTTP server
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	server.Shutdown(shutdownCtx)

	return nil
}

func (d *daemon) runCuration() {
	d.logger.Info("starting curation run", zap.Int("run_count", d.runCount+1))

	stats, err := d.curator.Run()
	if err != nil {
		d.logger.Error("curation failed", zap.Error(err))
		return
	}

	d.lastRun = time.Now()
	d.lastStats = stats
	d.runCount++

	d.logger.Info("curation complete",
		zap.Int("total", stats.TotalItems),
		zap.Int("new", stats.NewItems),
		zap.Int("removed", stats.RemovedItems),
		zap.Int("errors", len(stats.Errors)))

	// Trigger Syncthing rescan
	if d.syncthing != nil {
		if err := d.syncthing.RescanFolder(d.cfg.Syncthing.FolderID); err != nil {
			d.logger.Warn("failed to trigger syncthing rescan", zap.Error(err))
		} else {
			d.logger.Info("triggered syncthing rescan")
		}
	}
}

func (d *daemon) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status": "ok",
		"uptime": time.Since(d.lastRun).String(),
	})
}

func (d *daemon) handleStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	// Get curator status
	curatorStatus, err := d.curator.GetStatus()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Get network status
	netStatus, _ := d.networkChecker.GetStatus()

	status := map[string]interface{}{
		"daemon": map[string]interface{}{
			"run_count":  d.runCount,
			"last_run":   d.lastRun,
			"last_stats": d.lastStats,
		},
		"curator": curatorStatus,
		"network": netStatus,
	}

	// Add sync status if available
	if d.syncthing != nil {
		syncStatus, err := d.syncthing.GetStatus(d.cfg.Syncthing.FolderID)
		if err == nil {
			status["syncthing"] = syncStatus
		}
	}

	json.NewEncoder(w).Encode(status)
}

func (d *daemon) handleRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	go d.runCuration()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "started",
		"message": "curation run triggered",
	})
}

func (d *daemon) handleNetwork(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	status, err := d.networkChecker.GetStatus()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	json.NewEncoder(w).Encode(status)
}

func (d *daemon) handleSync(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if d.syncthing == nil {
		http.Error(w, "syncthing not configured", http.StatusServiceUnavailable)
		return
	}

	status, err := d.syncthing.GetStatus(d.cfg.Syncthing.FolderID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	json.NewEncoder(w).Encode(status)
}

func getLogger() *zap.Logger {
	// Check for LOG_LEVEL environment variable or verbose flag
	level := zapcore.InfoLevel
	if verbose {
		level = zapcore.DebugLevel
	} else if lvl := os.Getenv("LOG_LEVEL"); lvl != "" {
		switch lvl {
		case "debug":
			level = zapcore.DebugLevel
		case "warn":
			level = zapcore.WarnLevel
		case "error":
			level = zapcore.ErrorLevel
		}
	}

	// Check for LOG_FORMAT environment variable (default to console for readability)
	encoding := "console"
	if fmt := os.Getenv("LOG_FORMAT"); fmt == "json" {
		encoding = "json"
	}

	config := zap.Config{
		Level:       zap.NewAtomicLevelAt(level),
		Development: false,
		Encoding:    encoding,
		EncoderConfig: zapcore.EncoderConfig{
			TimeKey:        "time",
			LevelKey:       "level",
			NameKey:        "logger",
			CallerKey:      "caller",
			MessageKey:     "msg",
			StacktraceKey:  "stacktrace",
			LineEnding:     zapcore.DefaultLineEnding,
			EncodeLevel:    zapcore.LowercaseLevelEncoder,
			EncodeTime:     zapcore.ISO8601TimeEncoder,
			EncodeDuration: zapcore.StringDurationEncoder,
			EncodeCaller:   zapcore.ShortCallerEncoder,
		},
		OutputPaths:      []string{"stdout"},
		ErrorOutputPaths: []string{"stderr"},
	}

	logger, _ := config.Build()
	return logger
}
