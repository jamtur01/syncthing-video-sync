#!/bin/sh
set -e

# Handle PUID/PGID
PUID=${PUID:-1000}
PGID=${PGID:-1000}

if [ "$(id -u)" = "0" ]; then
    # Running as root, adjust user/group and drop privileges
    if [ "$PUID" != "1000" ] || [ "$PGID" != "1000" ]; then
        echo "Adjusting curator user to PUID=$PUID PGID=$PGID"
        deluser curator 2>/dev/null || true
        delgroup curator 2>/dev/null || true
        addgroup -g "$PGID" curator
        adduser -D -u "$PUID" -G curator curator
        chown -R curator:curator /data/priority 2>/dev/null || true
    fi
    exec su-exec curator:curator "$@"
else
    # Not running as root, just exec
    exec "$@"
fi
