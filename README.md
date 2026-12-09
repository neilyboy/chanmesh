# ChanMesh

ChanMesh is a self-hosted IPTV catalog and guide manager. It combines authorized Xtream or M3U accounts into stable channel identities, retains alternative sources, and publishes a single M3U or Xtream login per device. The web UI is embedded in a single Go binary.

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

### Playback is deliberately disabled by default

This phase validates metadata, matching and the guide without opening media streams. The device stream handler has a tuner interface for the shared-upstream engine. For a test environment only, setting `CHANMESH_ALLOW_STREAM_REDIRECT=1` enables a direct redirect. **That redirect discloses provider URLs (which may include credentials) to the player and makes no guarantees about connection limits.** Do not use it for remote playback or multiple boxes. Connection sharing, enforcing provider budgets, automatic failover, HLS, and optional NVIDIA transcoding belong to the next phase. This container needs no GPU.

## Verify locally

```sh
npm --prefix web ci
npm --prefix web run build
go test ./...
```

`go run ./cmd/fake-provider` starts a fictional Xtream metadata API with username `fixture-user` and password `fixture-pass`, and never serves media. Run a second copy with `-variant alternate -listen 127.0.0.1:19093` to try schedule-based deduplication. These are fictional local inputs, not provider accounts. The optional private evaluation test accepts a local directory through `CHANMESH_PRIVATE_SAMPLE`; never store exported household data in this repository.
