#!/bin/bash
# Reload nginx (graceful - no dropped connections)
if systemctl is-active --quiet nginx; then
    if nginx -t 2>/dev/null; then
        systemctl reload nginx
    fi
fi
