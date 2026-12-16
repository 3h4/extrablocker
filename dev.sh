#!/bin/sh
# Opens the app build.sh made for this Mac in development mode, where nothing is blocked.
# It starts over with the default list every time: what was changed last time is gone.
set -e
cd "$(dirname "$0")"
APP="$PWD/dist/apps.noindex/Extra Blocker.app"
[ -d "$APP" ] || { echo "run ./build.sh first" >&2; exit 1; }
pkill -f "^$APP/Contents/MacOS/ExtraBlocker" && sleep 1 || true # one left open. Never the installed app
dist/extrablocker demo --yes
open -n --env EXTRABLOCKER_POLICY="$HOME/.extrablocker-demo/policy.json" "$APP"
