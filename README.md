# Curator - Offline Video Sync for Travel

Curator is a Docker Compose application that syncs curated video content from your Jellyfin media server to your laptop using Syncthing. It's designed for "offline travel" - sync content while at home on your local network, then watch it offline when traveling.

## Architecture

```
┌─────────────────────────────────────────────────────────┐
│                    HOMELAB (192.168.1.x)                │
│                                                         │
│  ┌─────────────┐      ┌──────────────────────────────┐  │
│  │   Curator   │ ───► │  /priority-media/            │  │
│  │   Daemon    │      │    ├── movies/               │  │
│  │             │      │    └── tvshows/              │  │
│  └─────────────┘      └──────────────────────────────┘  │
│        │                         │                      │
│        │ Queries                 │                      │
│        ▼                    Syncthing                   │
│  ┌─────────────┐           (Send Only)                  │
│  │  Jellyfin   │          192.168.1.x:22000             │
│  └─────────────┘                                        │
└─────────────────────────────────────────────────────────┘
                               │
                    Only works on LAN
                               │
┌─────────────────────────────────────────────────────────┐
│                      YOUR LAPTOP                        │
│                                                         │
│                       Syncthing                         │
│                    (Receive Only)                       │
│                           │                             │
│                  ~/Media/travel/                        │
│                    ├── movies/                          │
│                    └── tvshows/                         │
│                           │                             │
│                   VLC / IINA / Infuse                   │
└─────────────────────────────────────────────────────────┘
```

## How It Works

1. **Curator Daemon** runs on your homelab and periodically queries Jellyfin for:
   - **Continue Watching** - Movies/episodes you're in the middle of
   - **Next Up** - Next episodes for shows you're actively watching
   - **Collections** - Items from specific collections (like a "Travel" collection)
   - **Recently Added** - Content added in the last 7 days

2. **Priority Folder** - Curator creates symlinks (or copies) of the selected content into a priority folder

3. **Syncthing** syncs the priority folder to your laptop, but only when your laptop is on the local network (192.168.1.x)

4. **Network Restriction** - Configure laptop Syncthing to connect only to the NAS's LAN IP. When you're not home, the laptop can't reach that IP, so no sync happens.

## Quick Start

### 1. Clone and Configure

```bash
# Clone the repository
git clone https://github.com/jamtur01/curator.git
cd curator

# Copy and edit environment file
cp .env.example .env
vim .env
```

### 2. Get Jellyfin API Key

1. Open Jellyfin Dashboard
2. Go to **Administration** > **API Keys**
3. Create a new API key for Curator
4. Add it to your `.env` file

### 3. Get Jellyfin User ID

```bash
# Use the Jellyfin API to find your user ID
curl -H "X-Emby-Token: YOUR_API_KEY" http://your-jellyfin:8096/Users
```

### 4. Create Travel Collection (Optional)

1. In Jellyfin, go to a movie or show
2. Click the three dots menu > **Add to Collection**
3. Create a new collection called "Travel"
4. Add any content you specifically want synced

### 5. Start the Stack

```bash
docker-compose up -d
```

### 6. Configure Syncthing

1. Open Syncthing Web UI at http://localhost:8384
2. Add your laptop as a device
3. Share the priority-media folder with your laptop
4. Set folder type to "Send Only"

### 7. Configure Laptop Syncthing

On your laptop:

1. Install Syncthing
2. Add your homelab Syncthing device using its Device ID
3. **IMPORTANT**: In the device settings, set the address to your NAS's LAN IP only:
   ```
   tcp://192.168.1.100:22000
   ```
4. Accept the shared folder, set it to "Receive Only"
5. Set the folder path (e.g., `~/Media/travel`)

When your laptop is not on your home network, it won't be able to reach that IP, so no sync will occur.

## Configuration

### Environment Variables

| Variable | Description | Default |
|----------|-------------|---------|
| `JELLYFIN_URL` | Jellyfin server URL | `http://jellyfin:8096` |
| `JELLYFIN_API_KEY` | Jellyfin API key | (required) |
| `JELLYFIN_USER_ID` | Jellyfin user ID | (required) |
| `SYNCTHING_API_KEY` | Syncthing API key | (optional) |
| `LIBRARY_PATH` | Path to main media library | `/mnt/nas/Media` |
| `LOG_LEVEL` | Log level (debug, info, warn, error) | `info` |
| `TZ` | Timezone | `America/New_York` |

### Configuration File

See `config/curator.yaml` for full configuration options:

```yaml
jellyfin:
  url: "http://jellyfin:8096"
  api_key: "your-api-key"
  user_id: "your-user-id"

curator:
  library_path: "/data/library"
  priority_path: "/data/priority"
  schedule: "0 */4 * * *"  # Every 4 hours
  max_size_gb: 100
  rules:
    include_continue_watching: true
    include_next_up: true
    collections:
      - "Travel"
    include_recently_added: true
    recently_added_days: 7
    recently_added_limit: 5

network:
  allowed_networks:
    - "192.168.1.0/24"
```

## CLI Usage

The `curator` CLI can be used for manual operations:

```bash
# Run curation manually
curator run

# Check status
curator status

# List curated items
curator list

# Check network status
curator network

# Check Syncthing status
curator sync-status

# Trigger Syncthing rescan
curator rescan
```

## HTTP API

The daemon exposes an HTTP API on port 8080:

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/health` | GET | Health check |
| `/status` | GET | Full status (curator, network, sync) |
| `/run` | POST | Trigger curation run |
| `/network` | GET | Network status only |
| `/sync` | GET | Syncthing status only |

## Traefik Integration

For Traefik reverse proxy integration:

```bash
docker-compose -f docker-compose.yml -f docker-compose.traefik.yml up -d
```

## Building from Source

```bash
# Build binaries
make build

# Build Docker image
make build-docker

# Run tests
make test
```

## How Network Restriction Works

The key insight is that we don't need complex network detection on the homelab side. Instead:

1. Configure laptop Syncthing to connect **only** to the NAS's LAN IP (`192.168.1.x:22000`)
2. When your laptop is at home, it can reach that IP and syncing works
3. When you're traveling, the laptop can't reach that IP, so no sync attempt happens
4. No VPN, no special scripts, just simple IP restriction

This approach is:
- Simple and reliable
- Works with any OS
- No battery drain from failed connection attempts
- No data usage over mobile networks

## File Handling Options

Curator can link or copy files to the priority folder:

| Option | Pros | Cons |
|--------|------|------|
| **Symlinks** (default) | No extra space, instant | Syncthing needs "Follow Symlinks" enabled |
| **Hardlinks** | No extra space, works without config | Only works on same filesystem |
| **Copies** | Most reliable, works everywhere | Uses disk space |

Configure in `curator.yaml`:
```yaml
curator:
  use_symlinks: true   # Use symlinks (default)
  copy_files: false    # Set to true to copy instead
```

## Troubleshooting

### Curator can't connect to Jellyfin
- Check `JELLYFIN_URL` is accessible from the container
- Verify API key is correct
- Check Jellyfin logs for authentication errors

### Files not syncing
- Check Syncthing Web UI for errors
- Verify folder is shared and connected
- Check if laptop is on allowed network

### Symlinks not working
- Enable "Follow Symlinks" in Syncthing folder settings
- Or switch to `copy_files: true` in config

### Items not appearing
- Check Jellyfin for the content (Continue Watching, Next Up, etc.)
- Verify user ID is correct
- Check curator logs: `docker-compose logs curator`

## License

MIT
