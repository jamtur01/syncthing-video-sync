package sync

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"go.uber.org/zap"
)

// SyncthingClient handles communication with the Syncthing API
type SyncthingClient struct {
	apiURL     string
	apiKey     string
	httpClient *http.Client
	logger     *zap.Logger
}

// NewSyncthingClient creates a new Syncthing API client
func NewSyncthingClient(apiURL, apiKey string, logger *zap.Logger) *SyncthingClient {
	return &SyncthingClient{
		apiURL: apiURL,
		apiKey: apiKey,
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
		logger: logger,
	}
}

// SystemStatus represents the Syncthing system status
type SystemStatus struct {
	Alloc                   int64    `json:"alloc"`
	ConnectionServiceStatus map[string]interface{} `json:"connectionServiceStatus"`
	Goroutines              int      `json:"goroutines"`
	MyID                    string   `json:"myID"`
	Sys                     int64    `json:"sys"`
	Uptime                  int64    `json:"uptime"`
}

// FolderStatus represents the status of a Syncthing folder
type FolderStatus struct {
	GlobalBytes   int64  `json:"globalBytes"`
	GlobalDeleted int    `json:"globalDeleted"`
	GlobalFiles   int    `json:"globalFiles"`
	InSyncBytes   int64  `json:"inSyncBytes"`
	InSyncFiles   int    `json:"inSyncFiles"`
	LocalBytes    int64  `json:"localBytes"`
	LocalDeleted  int    `json:"localDeleted"`
	LocalFiles    int    `json:"localFiles"`
	NeedBytes     int64  `json:"needBytes"`
	NeedDeletes   int    `json:"needDeletes"`
	NeedFiles     int    `json:"needFiles"`
	State         string `json:"state"`
	StateChanged  string `json:"stateChanged"`
	Version       int64  `json:"version"`
}

// Connection represents a device connection
type Connection struct {
	At            string `json:"at"`
	InBytesTotal  int64  `json:"inBytesTotal"`
	OutBytesTotal int64  `json:"outBytesTotal"`
	StartedAt     string `json:"startedAt"`
	Connected     bool   `json:"connected"`
	Paused        bool   `json:"paused"`
	ClientVersion string `json:"clientVersion"`
	Address       string `json:"address"`
	Type          string `json:"type"`
}

// Connections represents all device connections
type Connections struct {
	Connections map[string]Connection `json:"connections"`
	Total       struct {
		At            string `json:"at"`
		InBytesTotal  int64  `json:"inBytesTotal"`
		OutBytesTotal int64  `json:"outBytesTotal"`
	} `json:"total"`
}

// doRequest performs an HTTP request to the Syncthing API
func (c *SyncthingClient) doRequest(method, endpoint string) ([]byte, error) {
	url := fmt.Sprintf("%s/rest%s", c.apiURL, endpoint)

	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}

	req.Header.Set("X-API-Key", c.apiKey)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("executing request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("API error (status %d): %s", resp.StatusCode, string(body))
	}

	return io.ReadAll(resp.Body)
}

// GetSystemStatus returns the Syncthing system status
func (c *SyncthingClient) GetSystemStatus() (*SystemStatus, error) {
	body, err := c.doRequest("GET", "/system/status")
	if err != nil {
		return nil, err
	}

	var status SystemStatus
	if err := json.Unmarshal(body, &status); err != nil {
		return nil, fmt.Errorf("parsing response: %w", err)
	}

	return &status, nil
}

// GetFolderStatus returns the status of a specific folder
func (c *SyncthingClient) GetFolderStatus(folderID string) (*FolderStatus, error) {
	body, err := c.doRequest("GET", fmt.Sprintf("/db/status?folder=%s", folderID))
	if err != nil {
		return nil, err
	}

	var status FolderStatus
	if err := json.Unmarshal(body, &status); err != nil {
		return nil, fmt.Errorf("parsing response: %w", err)
	}

	return &status, nil
}

// GetConnections returns all device connections
func (c *SyncthingClient) GetConnections() (*Connections, error) {
	body, err := c.doRequest("GET", "/system/connections")
	if err != nil {
		return nil, err
	}

	var conns Connections
	if err := json.Unmarshal(body, &conns); err != nil {
		return nil, fmt.Errorf("parsing response: %w", err)
	}

	return &conns, nil
}

// Ping checks if Syncthing is reachable
func (c *SyncthingClient) Ping() bool {
	_, err := c.GetSystemStatus()
	return err == nil
}

// RescanFolder triggers a rescan of a folder
func (c *SyncthingClient) RescanFolder(folderID string) error {
	url := fmt.Sprintf("%s/rest/db/scan?folder=%s", c.apiURL, folderID)

	req, err := http.NewRequest("POST", url, nil)
	if err != nil {
		return fmt.Errorf("creating request: %w", err)
	}

	req.Header.Set("X-API-Key", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("executing request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("API error (status %d): %s", resp.StatusCode, string(body))
	}

	return nil
}

// Status represents the overall sync status
type Status struct {
	SyncthingOnline  bool           `json:"syncthing_online"`
	DeviceID         string         `json:"device_id"`
	UptimeSeconds    int64          `json:"uptime_seconds"`
	FolderState      string         `json:"folder_state"`
	GlobalFiles      int            `json:"global_files"`
	LocalFiles       int            `json:"local_files"`
	NeedFiles        int            `json:"need_files"`
	NeedBytes        int64          `json:"need_bytes"`
	InSyncPercent    float64        `json:"in_sync_percent"`
	ConnectedDevices int            `json:"connected_devices"`
	Devices          []DeviceStatus `json:"devices"`
}

// DeviceStatus represents the status of a connected device
type DeviceStatus struct {
	DeviceID      string `json:"device_id"`
	Connected     bool   `json:"connected"`
	Address       string `json:"address"`
	ClientVersion string `json:"client_version"`
}

// GetStatus returns the overall sync status
func (c *SyncthingClient) GetStatus(folderID string) (*Status, error) {
	status := &Status{}

	// System status
	sysStatus, err := c.GetSystemStatus()
	if err != nil {
		status.SyncthingOnline = false
		return status, nil
	}
	status.SyncthingOnline = true
	status.DeviceID = sysStatus.MyID
	status.UptimeSeconds = sysStatus.Uptime

	// Folder status
	if folderID != "" {
		folderStatus, err := c.GetFolderStatus(folderID)
		if err == nil {
			status.FolderState = folderStatus.State
			status.GlobalFiles = folderStatus.GlobalFiles
			status.LocalFiles = folderStatus.LocalFiles
			status.NeedFiles = folderStatus.NeedFiles
			status.NeedBytes = folderStatus.NeedBytes

			if folderStatus.GlobalBytes > 0 {
				status.InSyncPercent = float64(folderStatus.InSyncBytes) / float64(folderStatus.GlobalBytes) * 100
			}
		}
	}

	// Connections
	conns, err := c.GetConnections()
	if err == nil {
		for deviceID, conn := range conns.Connections {
			if conn.Connected {
				status.ConnectedDevices++
			}
			status.Devices = append(status.Devices, DeviceStatus{
				DeviceID:      deviceID,
				Connected:     conn.Connected,
				Address:       conn.Address,
				ClientVersion: conn.ClientVersion,
			})
		}
	}

	return status, nil
}
