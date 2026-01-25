package jellyfin

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.uber.org/zap"
)

// Client handles communication with the Jellyfin API
type Client struct {
	baseURL    string
	apiKey     string
	userID     string
	httpClient *http.Client
	logger     *zap.Logger
}

// NewClient creates a new Jellyfin API client
func NewClient(baseURL, apiKey, userID string, logger *zap.Logger) *Client {
	if logger == nil {
		logger = zap.NewNop()
	}
	return &Client{
		baseURL: strings.TrimSuffix(baseURL, "/"),
		apiKey:  apiKey,
		userID:  userID,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		logger: logger,
	}
}

// MediaItem represents a media item from Jellyfin
type MediaItem struct {
	ID                  string       `json:"Id"`
	Name                string       `json:"Name"`
	Type                string       `json:"Type"`
	Path                string       `json:"Path"`
	SeriesName          string       `json:"SeriesName,omitempty"`
	SeasonName          string       `json:"SeasonName,omitempty"`
	IndexNumber         int          `json:"IndexNumber,omitempty"`
	ParentIndexNumber   int          `json:"ParentIndexNumber,omitempty"`
	PremiereDate        time.Time    `json:"PremiereDate,omitempty"`
	DateCreated         time.Time    `json:"DateCreated,omitempty"`
	RunTimeTicks        int64        `json:"RunTimeTicks,omitempty"`
	PlaybackPositionTicks int64      `json:"PlaybackPositionTicks,omitempty"`
	UserData            *UserData    `json:"UserData,omitempty"`
	MediaSources        []MediaSource `json:"MediaSources,omitempty"`
}

// UserData contains user-specific data for an item
type UserData struct {
	PlaybackPositionTicks int64  `json:"PlaybackPositionTicks"`
	PlayCount             int    `json:"PlayCount"`
	IsFavorite            bool   `json:"IsFavorite"`
	Played                bool   `json:"Played"`
	UnplayedItemCount     int    `json:"UnplayedItemCount,omitempty"`
}

// MediaSource contains information about the media file
type MediaSource struct {
	ID       string `json:"Id"`
	Path     string `json:"Path"`
	Size     int64  `json:"Size"`
	Bitrate  int64  `json:"Bitrate,omitempty"`
	Container string `json:"Container"`
}

// ItemsResponse represents a paginated response from Jellyfin
type ItemsResponse struct {
	Items            []MediaItem `json:"Items"`
	TotalRecordCount int         `json:"TotalRecordCount"`
	StartIndex       int         `json:"StartIndex"`
}

// Collection represents a Jellyfin collection
type Collection struct {
	ID   string `json:"Id"`
	Name string `json:"Name"`
	Type string `json:"Type"`
}

// doRequest performs an HTTP request to the Jellyfin API
func (c *Client) doRequest(method, endpoint string, params url.Values) ([]byte, error) {
	reqURL := fmt.Sprintf("%s%s", c.baseURL, endpoint)
	if params != nil {
		reqURL = fmt.Sprintf("%s?%s", reqURL, params.Encode())
	}

	c.logger.Debug("jellyfin API request",
		zap.String("method", method),
		zap.String("endpoint", endpoint))

	req, err := http.NewRequest(method, reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}

	req.Header.Set("X-Emby-Token", c.apiKey)
	req.Header.Set("Accept", "application/json")

	start := time.Now()
	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.logger.Error("jellyfin API request failed",
			zap.String("endpoint", endpoint),
			zap.Error(err))
		return nil, fmt.Errorf("executing request: %w", err)
	}
	defer resp.Body.Close()

	duration := time.Since(start)

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		c.logger.Error("jellyfin API error",
			zap.String("endpoint", endpoint),
			zap.Int("status", resp.StatusCode),
			zap.String("body", string(body)))
		return nil, fmt.Errorf("API error (status %d): %s", resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading response: %w", err)
	}

	c.logger.Debug("jellyfin API response",
		zap.String("endpoint", endpoint),
		zap.Int("status", resp.StatusCode),
		zap.Duration("duration", duration),
		zap.Int("bytes", len(body)))

	return body, nil
}

// GetContinueWatching returns items the user is currently watching
func (c *Client) GetContinueWatching(limit int) ([]MediaItem, error) {
	params := url.Values{}
	params.Set("Limit", fmt.Sprintf("%d", limit))
	params.Set("Recursive", "true")
	params.Set("Fields", "Path,MediaSources,UserData")
	params.Set("EnableImages", "false")
	params.Set("MediaTypes", "Video")

	endpoint := fmt.Sprintf("/Users/%s/Items/Resume", c.userID)
	body, err := c.doRequest("GET", endpoint, params)
	if err != nil {
		return nil, fmt.Errorf("getting continue watching: %w", err)
	}

	var resp ItemsResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("parsing response: %w", err)
	}

	return resp.Items, nil
}

// GetNextUp returns the next episodes to watch for in-progress series
func (c *Client) GetNextUp(limit int) ([]MediaItem, error) {
	params := url.Values{}
	params.Set("UserId", c.userID)
	params.Set("Limit", fmt.Sprintf("%d", limit))
	params.Set("Fields", "Path,MediaSources,UserData")
	params.Set("EnableImages", "false")

	endpoint := "/Shows/NextUp"
	body, err := c.doRequest("GET", endpoint, params)
	if err != nil {
		return nil, fmt.Errorf("getting next up: %w", err)
	}

	var resp ItemsResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("parsing response: %w", err)
	}

	return resp.Items, nil
}

// GetCollections returns all collections
func (c *Client) GetCollections() ([]Collection, error) {
	params := url.Values{}
	params.Set("Recursive", "true")
	params.Set("IncludeItemTypes", "BoxSet")
	params.Set("Fields", "Path")

	endpoint := fmt.Sprintf("/Users/%s/Items", c.userID)
	body, err := c.doRequest("GET", endpoint, params)
	if err != nil {
		return nil, fmt.Errorf("getting collections: %w", err)
	}

	var resp struct {
		Items []Collection `json:"Items"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("parsing response: %w", err)
	}

	return resp.Items, nil
}

// GetCollectionItems returns items in a specific collection
func (c *Client) GetCollectionItems(collectionID string) ([]MediaItem, error) {
	params := url.Values{}
	params.Set("ParentId", collectionID)
	params.Set("Recursive", "true")
	params.Set("IncludeItemTypes", "Movie,Episode")
	params.Set("Fields", "Path,MediaSources,UserData")
	params.Set("EnableImages", "false")

	endpoint := fmt.Sprintf("/Users/%s/Items", c.userID)
	body, err := c.doRequest("GET", endpoint, params)
	if err != nil {
		return nil, fmt.Errorf("getting collection items: %w", err)
	}

	var resp ItemsResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("parsing response: %w", err)
	}

	return resp.Items, nil
}

// GetCollectionByName finds a collection by name
func (c *Client) GetCollectionByName(name string) (*Collection, error) {
	collections, err := c.GetCollections()
	if err != nil {
		return nil, err
	}

	for _, col := range collections {
		if strings.EqualFold(col.Name, name) {
			return &col, nil
		}
	}

	return nil, fmt.Errorf("collection not found: %s", name)
}

// GetRecentlyAdded returns recently added items
func (c *Client) GetRecentlyAdded(days, limit int) ([]MediaItem, error) {
	params := url.Values{}
	params.Set("UserId", c.userID)
	params.Set("Limit", fmt.Sprintf("%d", limit))
	params.Set("Recursive", "true")
	params.Set("IncludeItemTypes", "Movie,Episode")
	params.Set("Fields", "Path,MediaSources,UserData,DateCreated")
	params.Set("EnableImages", "false")
	params.Set("SortBy", "DateCreated")
	params.Set("SortOrder", "Descending")

	// Filter by date
	minDate := time.Now().AddDate(0, 0, -days).Format("2006-01-02")
	params.Set("MinDateCreated", minDate)

	endpoint := fmt.Sprintf("/Users/%s/Items", c.userID)
	body, err := c.doRequest("GET", endpoint, params)
	if err != nil {
		return nil, fmt.Errorf("getting recently added: %w", err)
	}

	var resp ItemsResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("parsing response: %w", err)
	}

	return resp.Items, nil
}

// GetItem returns a single item by ID
func (c *Client) GetItem(itemID string) (*MediaItem, error) {
	params := url.Values{}
	params.Set("Fields", "Path,MediaSources,UserData")

	endpoint := fmt.Sprintf("/Users/%s/Items/%s", c.userID, itemID)
	body, err := c.doRequest("GET", endpoint, params)
	if err != nil {
		return nil, fmt.Errorf("getting item: %w", err)
	}

	var item MediaItem
	if err := json.Unmarshal(body, &item); err != nil {
		return nil, fmt.Errorf("parsing response: %w", err)
	}

	return &item, nil
}

// GetUsers returns all users (used to find user ID from username)
func (c *Client) GetUsers() ([]User, error) {
	body, err := c.doRequest("GET", "/Users", nil)
	if err != nil {
		return nil, fmt.Errorf("getting users: %w", err)
	}

	var users []User
	if err := json.Unmarshal(body, &users); err != nil {
		return nil, fmt.Errorf("parsing response: %w", err)
	}

	return users, nil
}

// User represents a Jellyfin user
type User struct {
	ID   string `json:"Id"`
	Name string `json:"Name"`
}

// GetUserIDByName finds a user ID by username
func (c *Client) GetUserIDByName(username string) (string, error) {
	users, err := c.GetUsers()
	if err != nil {
		return "", err
	}

	for _, user := range users {
		if strings.EqualFold(user.Name, username) {
			return user.ID, nil
		}
	}

	return "", fmt.Errorf("user not found: %s", username)
}

// SetUserID sets the user ID for the client
func (c *Client) SetUserID(userID string) {
	c.userID = userID
}

// GetFilePath returns the actual file path for a media item
func (item *MediaItem) GetFilePath() string {
	// Prefer path from MediaSources if available
	if len(item.MediaSources) > 0 && item.MediaSources[0].Path != "" {
		return item.MediaSources[0].Path
	}
	return item.Path
}

// GetFileSize returns the file size in bytes
func (item *MediaItem) GetFileSize() int64 {
	if len(item.MediaSources) > 0 {
		return item.MediaSources[0].Size
	}
	return 0
}

// IsWatched returns true if the item has been fully watched
func (item *MediaItem) IsWatched() bool {
	if item.UserData == nil {
		return false
	}
	return item.UserData.Played
}

// GetProgress returns the playback progress as a percentage
func (item *MediaItem) GetProgress() float64 {
	if item.RunTimeTicks == 0 || item.UserData == nil {
		return 0
	}
	return float64(item.UserData.PlaybackPositionTicks) / float64(item.RunTimeTicks) * 100
}
