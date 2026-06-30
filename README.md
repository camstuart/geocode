# geocode-reverse

A local Docker stack providing two self-hosted APIs:

| Service | What it does | Host URL |
|---------|--------------|----------|
| **Nominatim** | Reverse & forward geocoding (OpenStreetMap data, **Australia**) | `http://localhost:9080` |
| **Elevation** | Elevation lookups (local Skadi/SRTM tiles) | `http://localhost:9000` |
| **API** | Go/Gin service: one call returns address **and** elevation | `http://localhost:9900` |

The **API** is the front door for most use: a single request fans out to both
Nominatim and the elevation service concurrently and merges the results.
Nominatim and Elevation are still exposed directly if you need them raw.

Everything runs via Docker Compose and is driven by a [`justfile`](https://github.com/casey/just).

## Prerequisites

- Docker + Docker Compose
- [`just`](https://github.com/casey/just) (command runner)
- `jq` (only for the smoke-test recipes; optional)
- **Disk space — this stack is data-heavy.** The first run downloads several GB
  and the Nominatim import expands to ~25 GB on disk. Read
  [Data sizes & disk usage](#data-sizes--disk-usage) **before you start**, and
  make sure Docker Desktop's virtual disk is big enough (see the note there) —
  otherwise the import fails partway with "No space left on device".

## Data sizes & disk usage

These are the approximate amounts consumed for the **Australia** datasets (your
mileage varies slightly as the upstream data grows). There are two distinct
costs: one-time **network download**, and ongoing **on-disk** storage.

| Item | Network download | On disk (persisted) | Notes |
|------|------------------|---------------------|-------|
| Nominatim — Australia PBF | ~0.9 GB | — | Transient; consumed during import. |
| Nominatim — imported DB (`nominatim-data` volume) | — | **~25 GB** | The PostgreSQL database; the bulk of the footprint. |
| Elevation — Australia Skadi tiles (`elevation-data` volume) | ~7.3 GB | **~7.3 GB** | 1800 `.hgt.gz` tiles. |
| Docker images (nominatim, elevation, api) | ~2 GB | ~2 GB | Pulled/built once. |
| `amazon/aws-cli` image (tile downloader) | ~0.45 GB | ~0.45 GB | One-off; safe to remove after `just tiles`. |
| **Total** | **~10–11 GB** | **~35 GB** | Plus temporary import working space (below). |

- **Peak during import is higher than the final ~35 GB.** osm2pgsql needs scratch
  space while building the database, so the Docker disk should have **meaningful
  headroom above 35 GB** during the first import — budget **~50 GB free**.
- Check the live footprint any time: `just tiles-size` (elevation tiles) and
  `docker system df` (overall Docker usage).

> [!IMPORTANT]
> **Docker Desktop: raise the virtual disk limit first.**
> All of this data lives inside Docker Desktop's single virtual disk (a fixed-
> size disk image, **separate from your Mac/Windows host disk**), and its default
> is often too small for this stack — that's what causes a mid-import
> "No space left on device" failure even when your real disk has plenty free.
>
> Before the first `just init`, set the disk image size to **at least 64 GB**
> (recommended **80–100 GB** for comfortable headroom):
>
> **Docker Desktop → Settings → Resources → "Virtual disk limit" / "Disk image
> size"** → drag the slider up → **Apply & restart**.
>
> (On Docker Engine / Linux without Docker Desktop there's no fixed virtual
> disk — data uses the host filesystem directly — so just ensure the partition
> backing `/var/lib/docker` has ~50 GB free.)

## Run order

### 1. First time — download & import

```bash
just init
```

This pulls the pinned images, starts the stack, and begins downloading +
importing the Australia OSM data into Nominatim. It then tails Nominatim's logs
so you can watch progress.

- This step takes a while (download + DB import).
- `Ctrl-C` only detaches from the logs — **the import keeps running** in the
  background.
- The elevation service starts immediately, but can't answer lookups until its
  tiles are downloaded (step 3). Only Nominatim needs the long import.

### 2. Wait until the import finishes

```bash
just wait      # blocks until Nominatim's healthcheck reports "healthy"
```

or check on demand:

```bash
just ps        # look for nominatim "(healthy)"
just health    # checks all services (nominatim, elevation, api)
```

Nominatim returns errors on its API until the import completes — that's
expected.

### 3. Download the elevation tiles (one-time)

```bash
just tiles        # syncs the Australia Skadi/SRTM tiles into a Docker volume
```

The elevation service serves tiles from this local volume rather than streaming
them from S3, so lookups are fast and survive restarts. This pulls only
Australia's bounding box (~7 GB), not the full ~200 GB global set. Check the
footprint any time with `just tiles-size`.

After it finishes, recreate the elevation service so it picks up the tiles:

```bash
just up           # (or: docker compose up -d elevation)
```

### 4. Verify both APIs

```bash
just geocode                 # combined: address + elevation (the main endpoint)
just test-points             # combined endpoint across a spread of AU locations
just reverse                 # raw reverse geocode (defaults to Sydney Opera House)
just search "Sydney Opera House"
just elevation               # raw elevation for the same point
```

`just test-points` is the quickest end-to-end check — it hits `/geocode` for a
point in every state/territory (plus Uluru and Mt Kosciuszko) and prints a
table of address + elevation, so you can confirm both upstreams and the local
tiles resolve across the continent:

```
POINT                             ELEV(m)  ADDRESS
Sydney Opera House (NSW)               21  2, Macquarie Street, Quay Quarter, Sydney, New South Wales, 2000
Melbourne, Flinders St (VIC)           16  Degraves Street Subway, Melbourne, Victoria, 3000
...
Mt Kosciuszko summit (NSW)           2220  Kosciuszko Walk, New South Wales
```

### Day-to-day (after the first import)

The imported DB is persisted in a Docker volume, so you never re-download unless
you explicitly wipe it.

```bash
just up        # start the stack in the background
just down      # stop it (keeps the imported data)
just restart   # restart services
just logs      # follow all logs (or: just logs nominatim)
```

## Endpoints

### Combined API (port 9900)

The primary endpoint. Give it a coordinate; it calls Nominatim and the
elevation service **concurrently** (one goroutine each) and returns a single
merged payload — the fully formatted address, the elevation, and the
broken-out address constituents.

```
GET /geocode?lat=<latitude>&lon=<longitude>
```

```bash
curl "http://localhost:9900/geocode?lat=-33.8568&lon=151.2153"
```

From another machine on the network, swap `localhost` for the Docker host's
LAN IP or hostname (the compose `ports:` mapping already binds `9900` on all
host interfaces, so no extra config is needed):

```bash
# e.g. this host is 192.168.86.57 — replace with yours (`ipconfig getifaddr en0`)
curl "http://192.168.86.57:9900/geocode?lat=-33.8568&lon=151.2153"
```

If the call times out from another machine, it's almost always the host
firewall blocking inbound `9900`, not the service — confirm it works locally
first, then allow the port.

```json
{
  "latitude": -33.8568,
  "longitude": 151.2153,
  "formatted_address": "2, Macquarie Street, Quay Quarter, Sydney, Sydney CBD, Sydney, New South Wales, 2000, Australia",
  "elevation": 21,
  "address": {
    "house_number": "2",
    "road": "Macquarie Street",
    "neighbourhood": "Quay Quarter",
    "suburb": "Sydney",
    "borough": "Sydney CBD",
    "city": "Sydney",
    "state": "New South Wales",
    "postcode": "2000",
    "country": "Australia",
    "country_code": "au"
  }
}
```

| Field | Description |
|-------|-------------|
| `latitude` / `longitude` | The coordinates you queried, echoed back. |
| `formatted_address` | Clean, de-duplicated address string composed from the constituents (see [Address formatting](#address-formatting) below) — **not** Nominatim's raw `display_name`. |
| `elevation` | Elevation in **metres** at the point. |
| `address` | Individual constituents. Keys are `omitempty` — only those present for the given place appear (e.g. `village`/`town`/`county` show up for rural points instead of `city`). |

Query parameters — both required:

| Param | Notes |
|-------|-------|
| `lat` | Latitude, `-90`..`90`. |
| `lon` | Longitude, `-180`..`180`. |

Responses:

- `200` — merged result above.
- `400` — missing/invalid/out-of-range `lat` or `lon` (e.g. `{"error":"both 'lat' and 'lon' query parameters are required"}`).
- `502` — an upstream failed; the message names which one (e.g. `geocoding failed: ...` or `elevation lookup failed: ...`), including Nominatim returning no address for the point.

There's also a `GET /health` returning `{"status":"ok"}` for liveness checks.

**Configuration** (environment variables, with defaults):

| Var | Default | Purpose |
|-----|---------|---------|
| `PORT` | `9900` | Listen port. |
| `NOMINATIM_URL` | `http://localhost:9080` | Geocoding upstream. In compose this is set to `http://nominatim:8080` (internal network). |
| `ELEVATION_URL` | `http://localhost:9000` | Elevation upstream. In compose this is set to `http://elevation:3000` (internal network). |

#### Address formatting

`formatted_address` is **not** Nominatim's raw `display_name`. That field simply
concatenates every administrative level, so overlapping ones repeat — for the
example above it would read:

```
2, Macquarie Street, Quay Quarter, Sydney, Sydney CBD, Sydney, New South Wales, 2000, Australia
```

Instead, the API composes the string from the individual constituents
([`api/format.go`](api/format.go)), producing:

```
2, Macquarie Street, Quay Quarter, Sydney, New South Wales, 2000
```

The rules:

- **One value per tier**, ordered most- to least-specific: house number →
  road → neighbourhood → suburb → settlement → state → postcode.
- **Settlement synonyms collapse to one**: the first non-empty of
  `city` / `town` / `village` / `municipality` is used, so a point never prints
  two city-level names.
- **Case-insensitive de-duplication** across the whole string — the second
  `Sydney` (the `city`, identical to the `suburb`) is dropped.
- **`borough` / `city_district` is excluded** (e.g. `Sydney CBD`) — it's an
  administrative subdivision, not part of a postal address.
- **`country` is omitted** from the string by design; it remains available in
  the structured `address` object as `country` / `country_code`.
- If the constituents are too sparse to compose anything, the API falls back to
  Nominatim's raw `display_name`.

The full set of constituents is always returned in `address` regardless of what
appears in `formatted_address`, so nothing is lost. The behaviour is covered by
table tests in [`api/format_test.go`](api/format_test.go) (`go test ./...` in
`api/`).

The source lives in [`api/`](api/) and is built into the stack via its
[`Dockerfile`](api/Dockerfile). After changing the Go code, rebuild with
`just api-build` (or `docker compose up -d --build api`). To run it outside
Docker against the running stack, use `just api-run`.

### Geocoding (Nominatim, port 9080)

```bash
# Reverse: coordinates -> address
curl "http://localhost:9080/reverse?lat=-33.8568&lon=151.2153&format=jsonv2"

# Forward: text -> coordinates
curl "http://localhost:9080/search?q=Sydney+Opera+House&format=jsonv2"

# Readiness
curl "http://localhost:9080/status"
```

### Elevation (port 9000)

```bash
# POST an array of [lat, lon] pairs
curl -X POST "http://localhost:9000/" \
  -H "Content-Type: application/json" \
  -d '[[-33.8568, 151.2153]]'
```

## Maintenance

```bash
just psql      # open a psql shell in the Nominatim DB (user/db: nominatim, password: password)
just pull      # refresh the pinned images
just clean     # DESTRUCTIVE: stop and DELETE the DB volume (next `init` re-imports)
```

Run `just` with no arguments to list every recipe.

## Notes

- **Ports** are in the 9000 range (`9080` Nominatim, `9000` elevation) to avoid
  clashing with the common `8080`/`3000` defaults. Container-internal ports are
  unchanged.
- **`NOMINATIM_PASSWORD`** is hardcoded to `password` — it's the internal
  PostgreSQL password only and is **not** needed to query the geocoding API
  (the API has no auth). Set it once before the first import; don't change it
  afterwards or the running DB and the env var will disagree.
- **Persistence**: the import lives in the `nominatim-data` volume. `just down`
  keeps it; only `just clean` removes it.
- **No flatnode file**: deliberately not used. Its size is driven by the global
  max OSM node id (tens of GB), not the extract size, so for a regional import
  like Australia it just wastes disk. Only enable it for planet/continent-scale
  imports.
- **Updates**: `UPDATE_MODE` is left at the default (`none`). The
  `REPLICATION_URL` is configured, so you can enable auto-updates later if you
  want OSM changes pulled in.
- **Elevation tiles** are served from a local Docker volume
  (`elevation-data`), populated once by `just tiles`, which syncs Australia's
  Skadi/SRTM tiles from the public `s3://elevation-tiles-prod/skadi` bucket (no
  AWS credentials needed). This avoids a slow per-region cold fetch on every
  fresh restart that S3 streaming would incur. Only Australia's bounding box
  (latitudes S09–S44, longitudes E110–E159) is downloaded — ~7 GB, not the
  ~200 GB global set. Points outside that box won't resolve an elevation; widen
  the range in the `tile-downloader` service in `docker-compose.yaml` (e.g. to
  include external territories) and re-run `just tiles`. To revert to on-demand
  S3 streaming instead, set the elevation service's `TILE_SET_PATH` back to
  `s3://elevation-tiles-prod/skadi` and drop its volume mount.
- **API timeouts**: `/geocode` uses per-upstream deadlines —
  `NOMINATIM_TIMEOUT` (default `10s`) and `ELEVATION_TIMEOUT` (default `60s`),
  both Go duration strings. With local tiles, elevation lookups are quick; the
  generous default is just headroom.
