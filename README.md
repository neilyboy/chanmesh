# ChanMesh

**Self-hosted IPTV catalog control: many authorized sources in, one clean device-ready lineup out.**

ChanMesh combines permitted Xtream or M3U accounts into stable channel identities, retains backup sources, organizes categories/locals, publishes per-device M3U or Xtream credentials, proxies live playback, and keeps the whole system independent of any particular player or fleet manager. The web UI is embedded in a single Go binary.

[![CI](https://img.shields.io/badge/build-go%201.22%2B-green.svg)](#verify-locally)
[![License: MIT](https://img.shields.io/badge/license-MIT-green.svg)](LICENSE)

<details open>
<summary><strong>Control-plane overview</strong></summary>

![ChanMesh overview](docs/assets/chanmesh-overview.png)
</details>

## Contents

- [Feature tour](#feature-tour)
- [Architecture](#architecture)
- [Start](#start)
- [Workflow](#workflow)
- [Live playback](#live-playback)
- [Security boundaries](#security-boundaries)
- [Verify locally](#verify-locally)

## Feature tour

<details>
<summary><strong>Provider health and refresh policy</strong></summary>

![Providers](docs/assets/chanmesh-providers.png)

- Connect only sources you are authorized to use.
- Keep provider credentials out of browser reads after saving.
- Set priority, connection limits, and jittered refresh intervals per provider.
- Preserve the last good catalog when a metadata refresh fails.
</details>

<details>
<summary><strong>Canonical channels and source matching</strong></summary>

![Channels](docs/assets/chanmesh-channels.png)

- Deduplicate matching stations without throwing away fallback streams.
- Split mistaken matches or merge confirmed duplicates.
- Review ambiguous language groups once per provider group.
</details>

<details>
<summary><strong>Category and local-channel organization</strong></summary>

![Categories](docs/assets/chanmesh-categories.png)

- Preserve the curated upstream category model instead of forcing sports first.
- Organize recognizable US locals by market/state/network.
- Keep optional dynamic groups time-bounded so stale event clutter expires.
</details>

<details>
<summary><strong>Per-device credentials</strong></summary>

![Devices](docs/assets/chanmesh-devices.png)

- Create one revocable login per TV, or share one login when your household does not need separate policies.
- Publish Xtream, M3U, and XMLTV endpoints without exposing upstream provider credentials.
- Keep the admin interface separate from player/device routes when reverse-proxying.
</details>

## Architecture

```mermaid
flowchart LR
    Providers[Authorized Xtream/M3U providers] --> Ingest[Metadata ingest and matching]
    Ingest --> Catalog[(Encrypted local catalog)]
    Catalog --> Admin[ChanMesh admin UI]
    Catalog --> Devices[Per-device Xtream/M3U/XMLTV output]
    Devices --> Players[TumbleTV or any compatible player]
    Players -->|playback request| Tuner[ChanMesh live tuner]
    Tuner --> Providers
```

ChanMesh does not require Gander, TumbleTV, Dispatcharr, or a particular player. Gander can optionally automate device-credential creation and player configuration, but that integration is explicit and user-configured.

## Start

```sh
# Set a unique password (12+ characters) in your environment, then:
docker compose up -d --build
```

Open `http://localhost:8080` and sign in as `admin` using `CHANMESH_ADMIN_PASSWORD`. The default binding is loopback; use `CHANMESH_BIND` and `CHANMESH_PORT` to change it. Use TLS whenever the browser or a device is not on a trusted network. Keep the admin UI and API behind a VPN or LAN firewall when publishing only the device paths through nginx. Disable access logging or redact device credentials on Xtream and device feed routes; these protocols put passwords in URLs. ChanMesh does not read or modify Dispatcharr.

Without Docker, build with Go 1.22+, Node 22+, and npm:

```sh
npm --prefix web ci
npm --prefix web run build
CGO_ENABLED=0 go build -o chanmesh .
./chanmesh -listen 127.0.0.1:8080 -data ./data
```

The data directory is private. The SQLite WAL database uses an encrypted payload and the encryption key is stored beside it as a mode-0600 file. Back up the complete data directory while ChanMesh is stopped (or use a consistent SQLite backup plus the key). The key is required to restore the database; this is encryption at rest, not protection from someone with filesystem access to both files.

## Workflow

1. Add an account in **Providers**. Xtream uses a server origin and login; M3U uses the complete playlist URL and an optional explicit XMLTV URL. Credentials are never returned to the browser after saving, and a blank credential in the provider editor retains the old one. Configure metadata only for accounts you are permitted to use.
2. Check **Channels**, **Review queue**, and **Categories**. Language filtering decides once per provider group from country and language labels and aggregated channel signals. One review decision applies to that provider group and its future streams; clear non-English exceptions can be excluded from automatically kept groups. Catalog matching uses a shared schedule of consecutive programmes, guide IDs, callsigns and normalized names. Separate time shifts and known regions are guarded. Confirm mistaken matches via split/merge. Higher provider priority ranks first; matching doesn't measure streaming quality.
3. Optionally set a ZIP in **Locals**. The bundled ZIP-prefix to market and callsign table is a starter set, not a nationwide DMA database; an unmapped ZIP adds no shortcut. Other recognizable locals are browsable as `US Locals / State / Network`, with unknown states under Unassigned. Spanish-language stations are off by default. Sports is not promoted above general entertainment; optional subgroups use league/team labels found in provider metadata.
4. Use **Devices** to create one credential per player. Use the displayed Xtream server, username and password, or enter the provided M3U and XMLTV URLs manually. Set the **Public base URL** to the externally reachable HTTPS origin if behind a reverse proxy. Keep the admin endpoints private.

ChanMesh makes serial, jittered metadata requests (default 60 ±10 minutes, minimum 30), uses upstream HTTP validators when available, backs off on repeated errors, and refreshes guides less frequently. The UI reports upstream errors; a metadata failure does not discard a previously ingested catalog. Alerts stay in ChanMesh unless you configure an optional ntfy topic URL in Settings. Dynamic categories stay for 24 hours after the last observation. Guide output is buffered in memory, compressed for gzip-capable clients, and updated on catalog changes and 15-minute intervals. Device exports require authentication. Player compatibility can differ; this initial implementation targets the Xtream **live** catalog and guide APIs, not VOD, series or catch-up.

### Live playback

Playback is enabled by default; set `CHANMESH_DISABLE_PLAYBACK=1` for metadata-only operation. ChanMesh opens an upstream only when a channel is requested. MPEG-TS viewers of the same channel share one upstream across devices, subject to the stricter of the configured provider limit and the provider-reported account maximum. Keep this limit below the account maximum if you also use the account outside ChanMesh. Provider URLs are not sent to players.

ChanMesh probes quality from the live TS buffer when `ffprobe` is available. If a source drops or stalls, it is temporarily demoted and an eligible backup takes over on the same HTTP connection. The player may need a moment to recover if the streams use different timestamps or formats. The admin-only `/api/playback` endpoint shows live upstream counts and measured source health.

With `ffmpeg` installed (included in the container), add `output=m3u8` to the M3U download URL for HLS remuxing, or use the `.m3u8` extension instead of `.ts` on an individual stream. HLS and TS share the same channel upstream. HLS remux requires a codec supported by the player. For an optional 720p H.264 NVENC profile, pass `?profile=nvenc` on an individual `.m3u8` URL, set `CHANMESH_ENABLE_NVENC=1`, and expose a compatible NVIDIA GPU and its video driver libraries to ChanMesh (with NVIDIA Container Toolkit for Docker). ChanMesh checks the encoder at startup and uses remuxing if it is unavailable. The standard Compose configuration does not require or reserve a GPU.

## Security boundaries

- Use a unique `CHANMESH_ADMIN_PASSWORD` of at least 12 characters.
- Keep the admin UI/API private; publish only device/player endpoints through a reverse proxy when needed.
- Use HTTPS outside a trusted LAN. Device Xtream/M3U URLs carry credentials in the path/query because those protocols require it, so reverse-proxy logs must redact or disable access logging for those routes.
- Provider credentials are write-only to the browser after saving. Device passwords are generated once and stored only as hashes.
- The SQLite payload is encrypted at rest, but the key is stored beside it for unattended operation; back up both together and treat the data directory as private.
- Never commit exported household catalogs, provider credentials, device credentials, or private sample data.

## Verify locally

```sh
npm --prefix web ci
npm --prefix web run build
go test ./...
```

`go run ./cmd/fake-provider` starts a fictional Xtream metadata API with username `fixture-user` and password `fixture-pass`, and never serves media. Run a second copy with `-variant alternate -listen 127.0.0.1:19093` to try schedule-based deduplication. The playback tests run their own local HTTP fake providers and use `ffmpeg` with `libx264` to generate MPEG-TS. The optional private evaluation test accepts a local directory through `CHANMESH_PRIVATE_SAMPLE`; never store exported household data in this repository.
