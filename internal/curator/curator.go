package curator

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jamtur01/curator/internal/config"
	"github.com/jamtur01/curator/internal/jellyfin"
	"go.uber.org/zap"
)

// Curator handles content curation and file management
type Curator struct {
	cfg      *config.CuratorConfig
	jellyfin *jellyfin.Client
	logger   *zap.Logger
	mu       sync.Mutex
}

// CuratedItem represents a curated media item with its source
type CuratedItem struct {
	Item     *jellyfin.MediaItem
	Source   string // "continue_watching", "next_up", "collection:Name", "recently_added"
	Priority int    // Lower = higher priority
}

// SyncStats holds statistics about a sync operation
type SyncStats struct {
	TotalItems    int
	NewItems      int
	RemovedItems  int
	SkippedItems  int
	TotalSizeBytes int64
	Errors        []string
}

// New creates a new Curator instance
func New(cfg *config.CuratorConfig, jellyfinClient *jellyfin.Client, logger *zap.Logger) *Curator {
	return &Curator{
		cfg:      cfg,
		jellyfin: jellyfinClient,
		logger:   logger,
	}
}

// Run executes the curation process
func (c *Curator) Run() (*SyncStats, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	stats := &SyncStats{}

	c.logger.Info("starting curation run",
		zap.String("library_path", c.cfg.LibraryPath),
		zap.String("priority_path", c.cfg.PriorityPath))

	// Gather all curated items
	items, err := c.gatherItems()
	if err != nil {
		return stats, fmt.Errorf("gathering items: %w", err)
	}

	c.logger.Info("gathered items for curation", zap.Int("count", len(items)))

	// Deduplicate items (same item might appear in multiple sources)
	items = c.deduplicateItems(items)
	c.logger.Info("deduplicated items", zap.Int("count", len(items)))

	// Filter by size constraints
	items, totalSize := c.filterBySize(items)
	stats.TotalSizeBytes = totalSize
	stats.TotalItems = len(items)

	c.logger.Info("filtered items by size",
		zap.Int("count", len(items)),
		zap.Int64("total_size_mb", totalSize/(1024*1024)))

	// Ensure priority directory exists
	if err := os.MkdirAll(c.cfg.PriorityPath, 0755); err != nil {
		return stats, fmt.Errorf("creating priority directory: %w", err)
	}

	// Get current files in priority folder
	existingFiles, err := c.getExistingFiles()
	if err != nil {
		return stats, fmt.Errorf("getting existing files: %w", err)
	}

	// Build set of desired files
	desiredFiles := make(map[string]bool)
	for _, item := range items {
		path := item.Item.GetFilePath()
		if path != "" {
			desiredFiles[c.getDestPath(path)] = true
		}
	}

	// Remove files that are no longer needed
	for existingPath := range existingFiles {
		if !desiredFiles[existingPath] {
			c.logger.Debug("removing unwanted file", zap.String("path", existingPath))
			if err := c.removeFile(existingPath); err != nil {
				stats.Errors = append(stats.Errors, fmt.Sprintf("removing %s: %v", existingPath, err))
				c.logger.Warn("failed to remove file", zap.String("path", existingPath), zap.Error(err))
			} else {
				stats.RemovedItems++
				c.logger.Info("removed file", zap.String("path", existingPath))
			}
		}
	}

	// Add new files
	for _, item := range items {
		srcPath := item.Item.GetFilePath()
		if srcPath == "" {
			stats.SkippedItems++
			continue
		}

		destPath := c.getDestPath(srcPath)
		if existingFiles[destPath] {
			// Already exists
			continue
		}

		if err := c.linkOrCopyFile(srcPath, destPath); err != nil {
			stats.Errors = append(stats.Errors, fmt.Sprintf("adding %s: %v", srcPath, err))
			stats.SkippedItems++
			c.logger.Warn("failed to link/copy file",
				zap.String("source", srcPath),
				zap.String("dest", destPath),
				zap.Error(err))
		} else {
			stats.NewItems++
			c.logger.Info("added file",
				zap.String("source", srcPath),
				zap.String("dest", destPath),
				zap.String("item_source", item.Source))
		}
	}

	c.logger.Info("curation complete",
		zap.Int("total", stats.TotalItems),
		zap.Int("new", stats.NewItems),
		zap.Int("removed", stats.RemovedItems),
		zap.Int("skipped", stats.SkippedItems),
		zap.Int("errors", len(stats.Errors)))

	return stats, nil
}

// gatherItems collects items from all configured sources
func (c *Curator) gatherItems() ([]*CuratedItem, error) {
	var items []*CuratedItem
	priority := 0

	// Continue Watching
	if c.cfg.Rules.IncludeContinueWatching {
		c.logger.Debug("fetching continue watching")
		continueWatching, err := c.jellyfin.GetContinueWatching(50)
		if err != nil {
			c.logger.Warn("failed to get continue watching", zap.Error(err))
		} else {
			for i := range continueWatching {
				items = append(items, &CuratedItem{
					Item:     &continueWatching[i],
					Source:   "continue_watching",
					Priority: priority,
				})
				priority++
			}
		}
	}

	// Next Up
	if c.cfg.Rules.IncludeNextUp {
		c.logger.Debug("fetching next up")
		nextUp, err := c.jellyfin.GetNextUp(50)
		if err != nil {
			c.logger.Warn("failed to get next up", zap.Error(err))
		} else {
			for i := range nextUp {
				items = append(items, &CuratedItem{
					Item:     &nextUp[i],
					Source:   "next_up",
					Priority: priority,
				})
				priority++
			}
		}
	}

	// Collections
	for _, collectionName := range c.cfg.Rules.Collections {
		c.logger.Debug("fetching collection", zap.String("name", collectionName))
		collection, err := c.jellyfin.GetCollectionByName(collectionName)
		if err != nil {
			c.logger.Warn("collection not found", zap.String("name", collectionName), zap.Error(err))
			continue
		}

		collectionItems, err := c.jellyfin.GetCollectionItems(collection.ID)
		if err != nil {
			c.logger.Warn("failed to get collection items", zap.String("name", collectionName), zap.Error(err))
			continue
		}

		for i := range collectionItems {
			items = append(items, &CuratedItem{
				Item:     &collectionItems[i],
				Source:   fmt.Sprintf("collection:%s", collectionName),
				Priority: priority,
			})
			priority++
		}
	}

	// Recently Added
	if c.cfg.Rules.IncludeRecentlyAdded {
		c.logger.Debug("fetching recently added")
		recentlyAdded, err := c.jellyfin.GetRecentlyAdded(
			c.cfg.Rules.RecentlyAddedDays,
			c.cfg.Rules.RecentlyAddedLimit,
		)
		if err != nil {
			c.logger.Warn("failed to get recently added", zap.Error(err))
		} else {
			for i := range recentlyAdded {
				items = append(items, &CuratedItem{
					Item:     &recentlyAdded[i],
					Source:   "recently_added",
					Priority: priority,
				})
				priority++
			}
		}
	}

	// Filter out watched items if configured
	if c.cfg.Rules.ExcludeWatched {
		filtered := make([]*CuratedItem, 0, len(items))
		for _, item := range items {
			if !item.Item.IsWatched() {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}

	return items, nil
}

// deduplicateItems removes duplicate items, keeping the highest priority version
func (c *Curator) deduplicateItems(items []*CuratedItem) []*CuratedItem {
	seen := make(map[string]*CuratedItem)
	for _, item := range items {
		path := item.Item.GetFilePath()
		if path == "" {
			continue
		}
		if existing, ok := seen[path]; ok {
			if item.Priority < existing.Priority {
				seen[path] = item
			}
		} else {
			seen[path] = item
		}
	}

	result := make([]*CuratedItem, 0, len(seen))
	for _, item := range seen {
		result = append(result, item)
	}
	return result
}

// filterBySize filters items to fit within the max size constraint
func (c *Curator) filterBySize(items []*CuratedItem) ([]*CuratedItem, int64) {
	maxBytes := int64(c.cfg.MaxSizeGB) * 1024 * 1024 * 1024
	var totalSize int64
	var result []*CuratedItem

	for _, item := range items {
		size := item.Item.GetFileSize()
		if size == 0 {
			// If we don't know the size, include it anyway
			result = append(result, item)
			continue
		}

		if totalSize+size <= maxBytes {
			result = append(result, item)
			totalSize += size
		} else {
			c.logger.Debug("skipping item due to size limit",
				zap.String("name", item.Item.Name),
				zap.Int64("size", size))
		}
	}

	return result, totalSize
}

// getDestPath returns the destination path for a source file
func (c *Curator) getDestPath(srcPath string) string {
	// Map library path to priority path
	// e.g., /data/library/movies/Movie.mkv -> /data/priority/movies/Movie.mkv
	relPath := strings.TrimPrefix(srcPath, c.cfg.LibraryPath)
	relPath = strings.TrimPrefix(relPath, "/")
	destPath := filepath.Join(c.cfg.PriorityPath, relPath)
	c.logger.Debug("path mapping",
		zap.String("source", srcPath),
		zap.String("library_path", c.cfg.LibraryPath),
		zap.String("rel_path", relPath),
		zap.String("dest", destPath))
	return destPath
}

// getExistingFiles returns a map of all files in the priority folder
func (c *Curator) getExistingFiles() (map[string]bool, error) {
	files := make(map[string]bool)

	err := filepath.Walk(c.cfg.PriorityPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			// Skip Syncthing marker files and hidden files
			name := filepath.Base(path)
			if name == ".stfolder" || name == ".stignore" || strings.HasPrefix(name, ".st") {
				return nil
			}
			files[path] = true
		}
		return nil
	})

	return files, err
}

// linkOrCopyFile creates a link or copy of the source file at the destination
func (c *Curator) linkOrCopyFile(src, dest string) error {
	// Ensure parent directory exists
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return fmt.Errorf("creating directory: %w", err)
	}

	// Check if source exists
	if _, err := os.Stat(src); os.IsNotExist(err) {
		return fmt.Errorf("source file not found: %s", src)
	}

	if c.cfg.CopyFiles {
		return c.copyFile(src, dest)
	}

	if c.cfg.UseSymlinks {
		return os.Symlink(src, dest)
	}

	// Try hardlink first
	if err := os.Link(src, dest); err != nil {
		// Fall back to symlink if hardlink fails (cross-device link)
		c.logger.Debug("hardlink failed, falling back to symlink", zap.Error(err))
		return os.Symlink(src, dest)
	}
	return nil
}

// copyFile copies a file from src to dest
func (c *Curator) copyFile(src, dest string) error {
	srcFile, err := os.Open(src)
	if err != nil {
		return err
	}
	defer srcFile.Close()

	destFile, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer destFile.Close()

	// Use a buffer for efficient copying
	buf := make([]byte, 1024*1024) // 1MB buffer
	for {
		n, err := srcFile.Read(buf)
		if n > 0 {
			if _, writeErr := destFile.Write(buf[:n]); writeErr != nil {
				return writeErr
			}
		}
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			return err
		}
	}

	return nil
}

// removeFile removes a file and cleans up empty parent directories
func (c *Curator) removeFile(path string) error {
	// Never delete Syncthing marker files
	name := filepath.Base(path)
	if name == ".stfolder" || name == ".stignore" || strings.HasPrefix(name, ".st") {
		c.logger.Debug("refusing to delete syncthing marker file", zap.String("path", path))
		return nil
	}

	if err := os.Remove(path); err != nil {
		return err
	}

	// Clean up empty parent directories
	dir := filepath.Dir(path)
	for dir != c.cfg.PriorityPath && dir != "/" {
		// Never remove directories that are Syncthing markers
		dirName := filepath.Base(dir)
		if dirName == ".stfolder" || strings.HasPrefix(dirName, ".st") {
			c.logger.Debug("refusing to delete syncthing marker directory", zap.String("dir", dir))
			break
		}

		entries, err := os.ReadDir(dir)
		if err != nil {
			break
		}

		// Check if directory only contains syncthing marker files
		hasNonMarkerFiles := false
		for _, entry := range entries {
			entryName := entry.Name()
			if entryName != ".stfolder" && entryName != ".stignore" && !strings.HasPrefix(entryName, ".st") {
				hasNonMarkerFiles = true
				break
			}
		}

		if len(entries) == 0 || !hasNonMarkerFiles {
			if len(entries) > 0 {
				// Directory only has syncthing markers, don't delete
				c.logger.Debug("preserving directory with syncthing markers", zap.String("dir", dir))
				break
			}
			os.Remove(dir)
			dir = filepath.Dir(dir)
		} else {
			break
		}
	}

	return nil
}

// GetStatus returns the current status of the priority folder
func (c *Curator) GetStatus() (*Status, error) {
	status := &Status{
		PriorityPath: c.cfg.PriorityPath,
		MaxSizeGB:    c.cfg.MaxSizeGB,
	}

	err := filepath.Walk(c.cfg.PriorityPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // Ignore errors
		}
		if !info.IsDir() {
			status.FileCount++
			status.TotalSizeBytes += info.Size()
		}
		return nil
	})

	if err != nil {
		return nil, err
	}

	status.UsedSizeGB = float64(status.TotalSizeBytes) / (1024 * 1024 * 1024)
	status.UsagePercent = (status.UsedSizeGB / float64(status.MaxSizeGB)) * 100

	return status, nil
}

// Status represents the current status of the priority folder
type Status struct {
	PriorityPath   string  `json:"priority_path"`
	FileCount      int     `json:"file_count"`
	TotalSizeBytes int64   `json:"total_size_bytes"`
	UsedSizeGB     float64 `json:"used_size_gb"`
	MaxSizeGB      int     `json:"max_size_gb"`
	UsagePercent   float64 `json:"usage_percent"`
}

// ListItems returns all items currently in the priority folder
func (c *Curator) ListItems() ([]string, error) {
	var items []string

	err := filepath.Walk(c.cfg.PriorityPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if !info.IsDir() {
			relPath := strings.TrimPrefix(path, c.cfg.PriorityPath)
			items = append(items, relPath)
		}
		return nil
	})

	return items, err
}

// CleanupWatched removes items that have been marked as watched in Jellyfin
func (c *Curator) CleanupWatched() (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.cfg.Rules.AutoCleanupWatched {
		return 0, nil
	}

	files, err := c.getExistingFiles()
	if err != nil {
		return 0, err
	}

	removed := 0
	for path := range files {
		// We'd need to map file path back to Jellyfin item
		// This is a simplified implementation - in reality, we'd need to
		// track the item IDs or query Jellyfin by path
		_ = path
	}

	return removed, nil
}
