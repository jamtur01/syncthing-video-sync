package config

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/viper"
)

// Config holds all configuration for the curator service
type Config struct {
	Jellyfin  JellyfinConfig  `mapstructure:"jellyfin"`
	Curator   CuratorConfig   `mapstructure:"curator"`
	Syncthing SyncthingConfig `mapstructure:"syncthing"`
	Network   NetworkConfig   `mapstructure:"network"`
	Logging   LoggingConfig   `mapstructure:"logging"`
}

// JellyfinConfig holds Jellyfin API configuration
type JellyfinConfig struct {
	URL      string `mapstructure:"url"`
	APIKey   string `mapstructure:"api_key"`
	UserID   string `mapstructure:"user_id"`
	Username string `mapstructure:"username"`
}

// CuratorConfig holds curator-specific settings
type CuratorConfig struct {
	// Source library path (read-only mount of main media library)
	LibraryPath string `mapstructure:"library_path"`
	// Priority media output path (what Syncthing syncs)
	PriorityPath string `mapstructure:"priority_path"`
	// How often to run the curator (cron expression or duration)
	Schedule string `mapstructure:"schedule"`
	// Maximum total size in GB for priority folder
	MaxSizeGB int `mapstructure:"max_size_gb"`
	// Content selection rules
	Rules CuratorRules `mapstructure:"rules"`
	// Use symlinks instead of hardlinks (symlinks require Syncthing "follow symlinks")
	UseSymlinks bool `mapstructure:"use_symlinks"`
	// Actually copy files instead of linking (uses more space but most reliable)
	CopyFiles bool `mapstructure:"copy_files"`
}

// CuratorRules defines what content to include
type CuratorRules struct {
	// Include items from Continue Watching
	IncludeContinueWatching bool `mapstructure:"include_continue_watching"`
	// Include Next Up episodes
	IncludeNextUp bool `mapstructure:"include_next_up"`
	// Include items from specific collections (by name)
	Collections []string `mapstructure:"collections"`
	// Include recently added items
	IncludeRecentlyAdded bool `mapstructure:"include_recently_added"`
	// How many days back for recently added
	RecentlyAddedDays int `mapstructure:"recently_added_days"`
	// Max items for recently added
	RecentlyAddedLimit int `mapstructure:"recently_added_limit"`
	// Exclude items already fully watched
	ExcludeWatched bool `mapstructure:"exclude_watched"`
	// Auto-remove items after they're watched
	AutoCleanupWatched bool `mapstructure:"auto_cleanup_watched"`
}

// SyncthingConfig holds Syncthing integration settings
type SyncthingConfig struct {
	// Syncthing API URL (for status checks)
	APIURL string `mapstructure:"api_url"`
	// Syncthing API key
	APIKey string `mapstructure:"api_key"`
	// Folder ID for the priority sync folder
	FolderID string `mapstructure:"folder_id"`
}

// NetworkConfig holds network restriction settings
type NetworkConfig struct {
	// Only allow sync when on these networks (CIDR notation)
	AllowedNetworks []string `mapstructure:"allowed_networks"`
	// Check interval for network status
	CheckInterval time.Duration `mapstructure:"check_interval"`
	// NAS IP address (for laptop-side network check)
	NASIP string `mapstructure:"nas_ip"`
}

// LoggingConfig holds logging settings
type LoggingConfig struct {
	Level  string `mapstructure:"level"`
	Format string `mapstructure:"format"` // "json" or "console"
}

// Load loads configuration from file and environment
func Load(configPath string) (*Config, error) {
	v := viper.New()

	// Set defaults
	setDefaults(v)

	// Config file
	if configPath != "" {
		v.SetConfigFile(configPath)
	} else {
		v.SetConfigName("curator")
		v.SetConfigType("yaml")
		v.AddConfigPath("/etc/curator/")
		v.AddConfigPath("$HOME/.curator/")
		v.AddConfigPath(".")
	}

	// Environment variables
	v.SetEnvPrefix("CURATOR")
	v.AutomaticEnv()

	// Read config file
	if err := v.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return nil, fmt.Errorf("error reading config file: %w", err)
		}
		// Config file not found is OK, we'll use defaults and env vars
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("error unmarshaling config: %w", err)
	}

	// Override with environment variables for sensitive values
	if apiKey := os.Getenv("CURATOR_JELLYFIN_API_KEY"); apiKey != "" {
		cfg.Jellyfin.APIKey = apiKey
	}
	if url := os.Getenv("CURATOR_JELLYFIN_URL"); url != "" {
		cfg.Jellyfin.URL = url
	}
	if userID := os.Getenv("CURATOR_JELLYFIN_USER_ID"); userID != "" {
		cfg.Jellyfin.UserID = userID
	}
	if username := os.Getenv("CURATOR_JELLYFIN_USERNAME"); username != "" {
		cfg.Jellyfin.Username = username
	}
	if apiKey := os.Getenv("CURATOR_SYNCTHING_API_KEY"); apiKey != "" {
		cfg.Syncthing.APIKey = apiKey
	}
	if apiURL := os.Getenv("CURATOR_SYNCTHING_API_URL"); apiURL != "" {
		cfg.Syncthing.APIURL = apiURL
	}
	if folderID := os.Getenv("CURATOR_SYNCTHING_FOLDER_ID"); folderID != "" {
		cfg.Syncthing.FolderID = folderID
	}
	if libraryPath := os.Getenv("CURATOR_LIBRARY_PATH"); libraryPath != "" {
		cfg.Curator.LibraryPath = libraryPath
	}
	if priorityPath := os.Getenv("CURATOR_PRIORITY_PATH"); priorityPath != "" {
		cfg.Curator.PriorityPath = priorityPath
	}
	if useSymlinks := os.Getenv("CURATOR_USE_SYMLINKS"); useSymlinks != "" {
		cfg.Curator.UseSymlinks = useSymlinks == "true" || useSymlinks == "1"
	}
	if copyFiles := os.Getenv("CURATOR_COPY_FILES"); copyFiles != "" {
		cfg.Curator.CopyFiles = copyFiles == "true" || copyFiles == "1"
	}

	return &cfg, nil
}

func setDefaults(v *viper.Viper) {
	// Jellyfin defaults
	v.SetDefault("jellyfin.url", "http://localhost:8096")

	// Curator defaults
	v.SetDefault("curator.library_path", "/data/library")
	v.SetDefault("curator.priority_path", "/data/priority")
	v.SetDefault("curator.schedule", "0 */4 * * *") // Every 4 hours
	v.SetDefault("curator.max_size_gb", 100)
	v.SetDefault("curator.use_symlinks", true)
	v.SetDefault("curator.copy_files", false)

	// Curator rules defaults
	v.SetDefault("curator.rules.include_continue_watching", true)
	v.SetDefault("curator.rules.include_next_up", true)
	v.SetDefault("curator.rules.collections", []string{"Travel"})
	v.SetDefault("curator.rules.include_recently_added", true)
	v.SetDefault("curator.rules.recently_added_days", 7)
	v.SetDefault("curator.rules.recently_added_limit", 5)
	v.SetDefault("curator.rules.exclude_watched", true)
	v.SetDefault("curator.rules.auto_cleanup_watched", true)

	// Syncthing defaults
	v.SetDefault("syncthing.api_url", "http://localhost:8384")
	v.SetDefault("syncthing.folder_id", "priority-media")

	// Network defaults
	v.SetDefault("network.allowed_networks", []string{"192.168.1.0/24"})
	v.SetDefault("network.check_interval", "1m")

	// Logging defaults
	v.SetDefault("logging.level", "info")
	v.SetDefault("logging.format", "json")
}

// Validate validates the configuration
func (c *Config) Validate() error {
	if c.Jellyfin.URL == "" {
		return fmt.Errorf("jellyfin.url is required")
	}
	if c.Jellyfin.APIKey == "" {
		return fmt.Errorf("jellyfin.api_key is required")
	}
	if c.Jellyfin.UserID == "" && c.Jellyfin.Username == "" {
		return fmt.Errorf("jellyfin.user_id or jellyfin.username is required")
	}
	if c.Curator.LibraryPath == "" {
		return fmt.Errorf("curator.library_path is required")
	}
	if c.Curator.PriorityPath == "" {
		return fmt.Errorf("curator.priority_path is required")
	}
	return nil
}
