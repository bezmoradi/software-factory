#!/bin/sh
exec /usr/lib/chromium/chromium.bin --no-sandbox --disable-dev-shm-usage --disable-background-networking --component-updater=url-source=http://127.0.0.1:9/ --gaia-url=http://127.0.0.1:9/ --no-first-run --no-default-browser-check "$@"
