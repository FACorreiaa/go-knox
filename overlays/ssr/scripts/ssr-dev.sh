#!/usr/bin/env bash
# Run the Inertia SSR server locally against a production build (--ssr).
# `npm run dev` renders on the client only; use this to see server-side
# rendering before deploying. Set
#   INERTIA_SSR_URL=http://127.0.0.1:13714
# in .env and restart the Go server (npm run dev, or go run . serve). Stop
# this script with Ctrl-C; with INERTIA_SSR_URL still set, pages then fall
# back to client-side rendering. See docs/ssr.md.
set -euo pipefail

cd "$(dirname "$0")/.."

npx vp build && npx vp build --ssr && node build/ssr/ssr.js
