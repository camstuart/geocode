# Geocoding (Nominatim) + Elevation stack
# Run `just` with no args to list available recipes.

set shell := ["bash", "-uc"]

# Show all recipes
default:
    @just --list

# FIRST-TIME SETUP: pull images, start the stack, download + import the Australia PBF (the long one — run once)
init: pull
    docker compose up -d
    @echo ""
    @echo "Stack starting. Nominatim is now downloading + importing the PBF."
    @echo "This is a one-time, long-running step. Following logs (Ctrl-C to detach;"
    @echo "the import keeps running in the background). Use 'just wait' to block"
    @echo "until it's ready, or 'just health' to check."
    @echo ""
    docker compose logs -f nominatim

# Pull/refresh the pinned images
pull:
    docker compose pull

# Start the whole stack in the background (after init has imported once)
up:
    docker compose up -d

# Stop the stack, keeping the imported DB volume
down:
    docker compose down

# Restart services
restart:
    docker compose restart

# Show container status (look for nominatim "(healthy)")
ps:
    docker compose ps

# Block until Nominatim reports healthy (import finished). Polls every 15s.
wait:
    @echo "Waiting for Nominatim to become healthy (import to finish)..."
    @until [ "$(docker inspect -f '{{{{.State.Health.Status}}}}' nominatim 2>/dev/null)" = "healthy" ]; do \
        echo "  ...$(docker inspect -f '{{{{.State.Health.Status}}}}' nominatim 2>/dev/null || echo not-running)"; \
        sleep 15; \
    done
    @echo "Nominatim is healthy and ready."

# Health check all services: nominatim, elevation, and the combined API
health:
    #!/usr/bin/env bash
    set -uo pipefail
    rc=0

    # Nominatim: /status returns "OK" once the import has finished.
    if curl -fsS --max-time 5 "http://localhost:9080/status" >/dev/null 2>&1; then
        echo "  ✓ nominatim   ready (http://localhost:9080)"
    else
        echo "  ✗ nominatim   NOT ready (still importing, or down)"; rc=1
    fi

    # Elevation: POST a known point and expect a numeric elevation back.
    elev=$(curl -fsS --max-time 65 -X POST "http://localhost:9000/" \
        -H "Content-Type: application/json" -d '[[-33.8568,151.2153]]' 2>/dev/null)
    if echo "$elev" | grep -Eq '^\[-?[0-9]'; then
        echo "  ✓ elevation   ready (http://localhost:9000) -> $elev"
    else
        echo "  ✗ elevation   NOT ready (tiles missing, or down)"; rc=1
    fi

    # Combined API: /health liveness endpoint.
    if curl -fsS --max-time 5 "http://localhost:9900/health" >/dev/null 2>&1; then
        echo "  ✓ api         ready (http://localhost:9900)"
    else
        echo "  ✗ api         NOT ready (down, or waiting on nominatim)"; rc=1
    fi

    exit $rc

# Follow logs for all services (or pass a service: `just logs nominatim`)
logs service="":
    docker compose logs -f {{service}}

# --- Combined Go API -----------------------------------------------------

# Build the Go API image (rebuild after changing code in ./api)
api-build:
    docker compose build api

# Run the combined API locally (outside Docker) against the running stack
api-run:
    cd api && PORT=9900 go run .

# Combined reverse-geocode + elevation lookup (defaults to the Sydney Opera House)
geocode lat="-33.8568" lon="151.2153":
    curl -s "http://localhost:9900/geocode?lat={{lat}}&lon={{lon}}" | jq .

# --- Elevation tiles -----------------------------------------------------

# Download the Australia Skadi elevation tiles into the local volume (one-time; ~7 GB)
tiles:
    docker compose run --rm tile-downloader

# Show how much the downloaded elevation tiles occupy on disk
tiles-size:
    docker run --rm -v geocode-reverse_elevation-data:/data alpine sh -c "find /data -name '*.hgt.gz' | wc -l; du -sh /data"

# --- Smoke tests ---------------------------------------------------------

# Hit /geocode for a spread of well-known points around Australia (address + elevation)
test-points:
    #!/usr/bin/env bash
    set -uo pipefail
    points=(
        "Sydney Opera House (NSW)|-33.8568|151.2153"
        "Melbourne, Flinders St (VIC)|-37.8183|144.9671"
        "Brisbane CBD (QLD)|-27.4698|153.0251"
        "Perth CBD (WA)|-31.9523|115.8613"
        "Adelaide CBD (SA)|-34.9285|138.6007"
        "Hobart (TAS)|-42.8821|147.3272"
        "Darwin (NT)|-12.4634|130.8456"
        "Canberra, Parliament (ACT)|-35.3081|149.1245"
        "Uluru (NT)|-25.3444|131.0369"
        "Mt Kosciuszko summit (NSW)|-36.4559|148.2632"
        "Willaura (VIC)|-37.427745|142.723169"
    )
    printf '%-32s %8s  %s\n' "POINT" "ELEV(m)" "ADDRESS"
    for p in "${points[@]}"; do
        IFS='|' read -r name lat lon <<< "$p"
        resp=$(curl -s --max-time 65 "http://localhost:9900/geocode?lat=${lat}&lon=${lon}")
        if echo "$resp" | jq -e '.formatted_address' >/dev/null 2>&1; then
            addr=$(echo "$resp" | jq -r '.formatted_address')
            elev=$(echo "$resp" | jq -r '.elevation')
            printf '%-32s %8s  %s\n' "$name" "$elev" "$addr"
        else
            err=$(echo "$resp" | jq -r '.error // "no response"' 2>/dev/null)
            printf '%-32s %8s  %s\n' "$name" "ERR" "$err"
        fi
    done

# Reverse geocode a lat/lon (defaults to the Sydney Opera House)
reverse lat="-33.8568" lon="151.2153":
    curl -s "http://localhost:9080/reverse?lat={{lat}}&lon={{lon}}&format=jsonv2" | jq .

# Forward geocode a free-text query
search query="Sydney Opera House":
    curl -s "http://localhost:9080/search?q={{query}}&format=jsonv2" | jq .

# Get elevation for a lat/lon (defaults to the Sydney Opera House)
elevation lat="-33.8568" lon="151.2153":
    curl -s -X POST "http://localhost:9000/" \
        -H "Content-Type: application/json" \
        -d '[[{{lat}}, {{lon}}]]' | jq .

# --- Maintenance ---------------------------------------------------------

# Open a psql shell inside the Nominatim DB (password: password)
psql:
    docker exec -it nominatim psql -U nominatim -d nominatim

# DESTRUCTIVE: stop the stack and DELETE the imported DB volume (next `init` re-imports from scratch)
clean:
    docker compose down -v
