# Syncthing Video Sync Service - Development Notes

## Task Overview
Design and spec a Docker Compose application that uses Syncthing to sync curated/priority videos to a laptop, but only when the laptop is on the local 192.168.1.0/24 network.

## Key Requirements
1. **Curator Service**: Populates priority-media folder with curated content
2. **Syncthing Transport**: Handles the actual sync between homelab and laptop
3. **Network Restriction**: Only sync when laptop is on local LAN (192.168.1.0/24)
4. **Offline Travel Use Case**: Sync at home, watch offline when traveling

## Architecture Decisions

### Language Choice: Go
- User specified Go as preferred (open to alternatives but Go fits well)
- Go is excellent for CLI tools and daemon services
- Good Docker support
- Syncthing itself is written in Go, so good ecosystem familiarity

### Components
1. **curator-daemon**: Background service that queries Jellyfin and curates content
2. **curator-cli**: Command line tool for manual operations and status
3. **Syncthing**: Handles actual file sync (existing Docker image)

### Network Restriction Strategy
The key insight from the user's notes: Configure laptop Syncthing to connect ONLY to NAS's LAN IP (192.168.1.x:22000). When not on home network, the laptop can't reach that IP, so no sync happens. No special scripting needed.

However, we can enhance this with:
- Curator daemon can check network before triggering sync operations
- Health checks that verify network connectivity
- Status reporting on sync eligibility

## Design Approach

### Curator Logic
Pulls from Jellyfin API:
1. Continue Watching - Movies/episodes in progress
2. Next Up - Next episodes for active shows
3. "Travel" collection - User-curated in Jellyfin
4. Recently added - Last 7 days, configurable limit

### File Operations
- Symlink or hardlink from main library to priority-media folder
- Syncthing then syncs the priority-media folder
- Cleanup of old/unwatched content

## Questions/Considerations
- Hardlinks vs symlinks vs actual copies for priority-media?
  - Hardlinks: Same inode, no extra space, but Syncthing might not handle well
  - Symlinks: Syncthing has "follow symlinks" option, cleaner
  - Copies: Uses space but most reliable
- How to handle watched content cleanup?
- Storage quota on laptop side?

## Implementation Plan
1. Define Go module structure
2. Create Jellyfin API client
3. Build curator logic
4. Create CLI interface
5. Build daemon with scheduler
6. Docker Compose configuration
7. Configuration file format

## What Was Built

### Project Structure
```
syncthing-video-sync/
├── cmd/
│   ├── curator/          # CLI application
│   │   └── main.go
│   └── curatord/         # Daemon application
│       └── main.go
├── internal/
│   ├── config/           # Configuration handling
│   │   └── config.go
│   ├── curator/          # Content curation logic
│   │   └── curator.go
│   ├── jellyfin/         # Jellyfin API client
│   │   └── client.go
│   ├── network/          # Network checking
│   │   └── network.go
│   └── sync/             # Syncthing integration
│       └── syncthing.go
├── config/
│   └── curator.yaml      # Example config
├── docker-compose.yml    # Main compose file
├── docker-compose.traefik.yml  # Traefik overlay
├── Dockerfile            # Multi-stage build
├── Makefile              # Build commands
├── go.mod
├── .env.example
├── .gitignore
└── README.md
```

### Key Features Implemented
1. **Jellyfin API Client**: Full API client for querying Continue Watching, Next Up, Collections, Recently Added
2. **Curator Logic**: Content selection with priority ordering, size limits, watched filtering
3. **File Management**: Supports symlinks, hardlinks, or file copies
4. **CLI Tool**: Commands for run, status, list, network, sync-status, rescan
5. **Daemon**: Cron-based scheduling with HTTP API for status/control
6. **Docker Integration**: Multi-stage Dockerfile, Compose with Syncthing
7. **Network Checker**: Validates allowed networks for status reporting

### Decisions Made
- **Symlinks as default**: Less space, Syncthing handles them well with "follow symlinks" option
- **Cron scheduling**: robfig/cron library for flexible scheduling
- **HTTP API**: Simple REST endpoints for monitoring/control (no authentication - relies on network/proxy)
- **Zap logging**: Structured logging in JSON for production

### Network Restriction Implementation
The elegantly simple approach: Configure laptop Syncthing to connect ONLY to the NAS's LAN IP address. When not on the home network, connection simply fails. No complex network detection needed on either side.
