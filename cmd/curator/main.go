package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/jamtur01/curator/internal/config"
	"github.com/jamtur01/curator/internal/curator"
	"github.com/jamtur01/curator/internal/jellyfin"
	"github.com/jamtur01/curator/internal/network"
	"github.com/jamtur01/curator/internal/sync"
	"github.com/spf13/cobra"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

var (
	cfgFile string
	verbose bool
)

func main() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

var rootCmd = &cobra.Command{
	Use:   "curator",
	Short: "Curator manages priority media content for offline sync",
	Long: `Curator is a CLI tool that curates priority media content from Jellyfin
and manages a sync folder for Syncthing to sync to your laptop.

It selects content based on:
- Continue Watching (movies/episodes you're in the middle of)
- Next Up (next episodes for shows you're watching)
- Collections (like a "Travel" collection you define in Jellyfin)
- Recently Added (last 7 days by default)

The curated content is linked to a priority folder that Syncthing
syncs to your laptop, but only when you're on the local network.`,
}

var runCmd = &cobra.Command{
	Use:   "run",
	Short: "Run the curator once",
	Long:  "Execute the curator to update the priority media folder based on current Jellyfin data.",
	RunE:  runCurator,
}

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show current status",
	Long:  "Display the current status of the priority folder, network, and sync state.",
	RunE:  showStatus,
}

var listCmd = &cobra.Command{
	Use:   "list",
	Short: "List curated items",
	Long:  "List all items currently in the priority folder.",
	RunE:  listItems,
}

var networkCmd = &cobra.Command{
	Use:   "network",
	Short: "Check network status",
	Long:  "Check if the current network allows syncing.",
	RunE:  checkNetwork,
}

var syncStatusCmd = &cobra.Command{
	Use:   "sync-status",
	Short: "Show Syncthing status",
	Long:  "Display the current Syncthing sync status.",
	RunE:  showSyncStatus,
}

var rescanCmd = &cobra.Command{
	Use:   "rescan",
	Short: "Trigger Syncthing rescan",
	Long:  "Trigger a rescan of the priority folder in Syncthing.",
	RunE:  triggerRescan,
}

func init() {
	rootCmd.PersistentFlags().StringVarP(&cfgFile, "config", "c", "", "config file (default: ./curator.yaml)")
	rootCmd.PersistentFlags().BoolVarP(&verbose, "verbose", "v", false, "verbose output")

	rootCmd.AddCommand(runCmd)
	rootCmd.AddCommand(statusCmd)
	rootCmd.AddCommand(listCmd)
	rootCmd.AddCommand(networkCmd)
	rootCmd.AddCommand(syncStatusCmd)
	rootCmd.AddCommand(rescanCmd)
}

func getLogger() *zap.Logger {
	level := zapcore.InfoLevel
	if verbose {
		level = zapcore.DebugLevel
	}

	config := zap.Config{
		Level:       zap.NewAtomicLevelAt(level),
		Development: false,
		Encoding:    "console",
		EncoderConfig: zapcore.EncoderConfig{
			TimeKey:        "time",
			LevelKey:       "level",
			NameKey:        "logger",
			CallerKey:      "caller",
			MessageKey:     "msg",
			StacktraceKey:  "stacktrace",
			LineEnding:     zapcore.DefaultLineEnding,
			EncodeLevel:    zapcore.CapitalColorLevelEncoder,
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

func loadConfig() (*config.Config, error) {
	cfg, err := config.Load(cfgFile)
	if err != nil {
		return nil, fmt.Errorf("loading config: %w", err)
	}
	return cfg, nil
}

func runCurator(cmd *cobra.Command, args []string) error {
	logger := getLogger()
	defer logger.Sync()

	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}

	// Create Jellyfin client
	jfClient := jellyfin.NewClient(cfg.Jellyfin.URL, cfg.Jellyfin.APIKey, cfg.Jellyfin.UserID, logger)

	// If no user ID, try to get it from username
	if cfg.Jellyfin.UserID == "" && cfg.Jellyfin.Username != "" {
		logger.Debug("resolving jellyfin user ID from username", zap.String("username", cfg.Jellyfin.Username))
		userID, err := jfClient.GetUserIDByName(cfg.Jellyfin.Username)
		if err != nil {
			return fmt.Errorf("getting user ID for username %q: %w", cfg.Jellyfin.Username, err)
		}
		jfClient.SetUserID(userID)
		logger.Info("resolved user ID", zap.String("username", cfg.Jellyfin.Username), zap.String("user_id", userID))
	}

	// Create curator
	cur := curator.New(&cfg.Curator, jfClient, logger)

	// Run curation
	stats, err := cur.Run()
	if err != nil {
		return fmt.Errorf("running curator: %w", err)
	}

	// Print results
	fmt.Printf("\nCuration complete:\n")
	fmt.Printf("  Total items: %d\n", stats.TotalItems)
	fmt.Printf("  New items: %d\n", stats.NewItems)
	fmt.Printf("  Removed items: %d\n", stats.RemovedItems)
	fmt.Printf("  Skipped: %d\n", stats.SkippedItems)
	fmt.Printf("  Total size: %.2f GB\n", float64(stats.TotalSizeBytes)/(1024*1024*1024))

	if len(stats.Errors) > 0 {
		fmt.Printf("  Errors: %d\n", len(stats.Errors))
		for _, e := range stats.Errors {
			fmt.Printf("    - %s\n", e)
		}
	}

	// Trigger Syncthing rescan if configured
	if cfg.Syncthing.APIURL != "" && cfg.Syncthing.APIKey != "" {
		stClient := sync.NewSyncthingClient(cfg.Syncthing.APIURL, cfg.Syncthing.APIKey, logger)
		if err := stClient.RescanFolder(cfg.Syncthing.FolderID); err != nil {
			logger.Warn("failed to trigger syncthing rescan", zap.Error(err))
		} else {
			logger.Info("triggered syncthing rescan", zap.String("folder", cfg.Syncthing.FolderID))
		}
	}

	return nil
}

func showStatus(cmd *cobra.Command, args []string) error {
	logger := getLogger()
	defer logger.Sync()

	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	// Create Jellyfin client (just for curator initialization)
	jfClient := jellyfin.NewClient(cfg.Jellyfin.URL, cfg.Jellyfin.APIKey, cfg.Jellyfin.UserID, logger)
	cur := curator.New(&cfg.Curator, jfClient, logger)

	status, err := cur.GetStatus()
	if err != nil {
		return fmt.Errorf("getting status: %w", err)
	}

	fmt.Println("Priority Folder Status:")
	fmt.Printf("  Path: %s\n", status.PriorityPath)
	fmt.Printf("  Files: %d\n", status.FileCount)
	fmt.Printf("  Size: %.2f GB / %d GB (%.1f%%)\n", status.UsedSizeGB, status.MaxSizeGB, status.UsagePercent)

	return nil
}

func listItems(cmd *cobra.Command, args []string) error {
	logger := getLogger()
	defer logger.Sync()

	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	jfClient := jellyfin.NewClient(cfg.Jellyfin.URL, cfg.Jellyfin.APIKey, cfg.Jellyfin.UserID, logger)
	cur := curator.New(&cfg.Curator, jfClient, logger)

	items, err := cur.ListItems()
	if err != nil {
		return fmt.Errorf("listing items: %w", err)
	}

	if len(items) == 0 {
		fmt.Println("No items in priority folder")
		return nil
	}

	fmt.Printf("Items in priority folder (%d):\n", len(items))
	for _, item := range items {
		fmt.Printf("  %s\n", item)
	}

	return nil
}

func checkNetwork(cmd *cobra.Command, args []string) error {
	logger := getLogger()
	defer logger.Sync()

	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	checker, err := network.NewChecker(cfg.Network.AllowedNetworks, cfg.Network.NASIP, logger)
	if err != nil {
		return fmt.Errorf("creating network checker: %w", err)
	}

	status, err := checker.GetStatus()
	if err != nil {
		return fmt.Errorf("getting network status: %w", err)
	}

	fmt.Println("Network Status:")
	fmt.Printf("  On allowed network: %v\n", status.OnAllowedNetwork)
	fmt.Printf("  NAS reachable: %v\n", status.NASReachable)
	fmt.Printf("  Local IPs: %v\n", status.LocalIPs)
	fmt.Printf("  Allowed networks: %v\n", status.AllowedNetworks)

	if status.OnAllowedNetwork {
		fmt.Println("\n✓ Sync is allowed on this network")
	} else {
		fmt.Println("\n✗ Sync is NOT allowed on this network")
	}

	return nil
}

func showSyncStatus(cmd *cobra.Command, args []string) error {
	logger := getLogger()
	defer logger.Sync()

	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	if cfg.Syncthing.APIURL == "" || cfg.Syncthing.APIKey == "" {
		return fmt.Errorf("syncthing API not configured")
	}

	stClient := sync.NewSyncthingClient(cfg.Syncthing.APIURL, cfg.Syncthing.APIKey, logger)
	status, err := stClient.GetStatus(cfg.Syncthing.FolderID)
	if err != nil {
		return fmt.Errorf("getting sync status: %w", err)
	}

	if !status.SyncthingOnline {
		fmt.Println("Syncthing Status: OFFLINE")
		return nil
	}

	fmt.Println("Syncthing Status: ONLINE")
	fmt.Printf("  Device ID: %s...\n", status.DeviceID[:8])
	fmt.Printf("  Uptime: %d seconds\n", status.UptimeSeconds)
	fmt.Printf("  Folder state: %s\n", status.FolderState)
	fmt.Printf("  Files: %d local / %d global\n", status.LocalFiles, status.GlobalFiles)
	fmt.Printf("  In sync: %.1f%%\n", status.InSyncPercent)
	fmt.Printf("  Need: %d files (%.2f MB)\n", status.NeedFiles, float64(status.NeedBytes)/(1024*1024))
	fmt.Printf("  Connected devices: %d\n", status.ConnectedDevices)

	// Output as JSON if verbose
	if verbose {
		fmt.Println("\nFull status (JSON):")
		data, _ := json.MarshalIndent(status, "", "  ")
		fmt.Println(string(data))
	}

	return nil
}

func triggerRescan(cmd *cobra.Command, args []string) error {
	logger := getLogger()
	defer logger.Sync()

	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	if cfg.Syncthing.APIURL == "" || cfg.Syncthing.APIKey == "" {
		return fmt.Errorf("syncthing API not configured")
	}

	stClient := sync.NewSyncthingClient(cfg.Syncthing.APIURL, cfg.Syncthing.APIKey, logger)
	if err := stClient.RescanFolder(cfg.Syncthing.FolderID); err != nil {
		return fmt.Errorf("triggering rescan: %w", err)
	}

	fmt.Printf("Triggered rescan for folder: %s\n", cfg.Syncthing.FolderID)
	return nil
}
