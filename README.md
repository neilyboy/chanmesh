# ChanMesh

![ChanMesh: Build the lineup](docs/assets/suite.svg)

[Gander](https://github.com/neilyboy/gander/tree/feat/unified-fleet)  /  **ChanMesh**  /  [TumbleTV](https://github.com/neilyboy/tumbletv/tree/feat/gander-look)

Turn permitted sources into one browsable guide. Route new groups, review uncertain matches and share a live feed among viewers of the same channel.

For a fresh Ubuntu 24.04 mini server, use the [Home TV installer and recovery guide](https://github.com/neilyboy/gander/blob/feat/unified-fleet/UBUNTU.md). It connects the relay to Gander and the TV suite. Do not run the separate Compose example alongside it.

**[Complete setup: server to first TV](https://github.com/neilyboy/gander/blob/feat/unified-fleet/HOUSEHOLD.md)** · [Build your first guide](#from-one-provider-to-a-shared-guide) · [Operations](OPERATIONS.md) · [Guide Studio](STUDIO.md) · [Game routes](GAME-ROUTES.md)

Each app can run independently. Use the v1.0.0 source tag for the stable relay. The default branch or a previously built Docker image may differ.

## From one provider to a shared guide

1. **Start locally.** Follow [Start](#start) on a new host. For an existing server follow [Upgrade and roll back](OPERATIONS.md#upgrade-and-roll-back) instead. Default loopback access works on the host only. Give TVs a reachable LAN address and keep the administrative interface private.
2. **Add the first source.** In Providers enter an authorized Xtream origin or complete M3U URL and optional XMLTV feed. Set the connection limit and priorities. Verify the catalog and the guide separately. Guide data can lag behind a successful channel import.
3. **Make categories.** Start with a few destinations in Categories. In Guide inbox inspect each provider group, route related groups together and leave uncertain ones in review. Check the separate language Review queue and Hidden filters. Do not delete a group just to shorten the TV guide.
4. **Resolve duplicates.** Compare schedule, station, region, language, time shift and channel IDs. Split bad matches. Set the home market in Locals. Do not merge different affiliates merely to gain a backup. See the [catalog audit](CATALOG-AUDIT.md).
5. **Create a player login.** In Users & devices select exported categories, VOD permissions, stream cap, expiry and quality. Configure adult access separately. Give Gander a managed mapping or put the device login directly into TumbleTV. Never give a TV the admin login.
6. **Edit a draft.** Open Guide Studio from Operations. Directory retains the broad inventory. Use My guide for everyday choices, Set aside for filtered channels, Guide checks for uncertain schedules and Game Center for sports. Review [Studio behavior](STUDIO.md) before using an optional mirror. A standalone draft is not the production draft.
7. **Publish narrowly.** Use Review & publish for one login. If several TVs use it they share the edition. Reload the playlist, verify actual categories, Now/Next and access restrictions on a TV, then publish to All accounts if appropriate. Restore previous reverses the edition change, not provider deletion.
8. **Watch for new content.** Inspect changed groups in Guide inbox and What's new after refresh. Acknowledge known changes. Follow trusted groups only when new entries have a clear destination. Check a removed or renamed source against its alternatives before disabling the old provider.

### Choose the routing policy

| Goal | Choose | Verify |
|---|---|---|
| Prefer reliable sources | Stability first | Compare past failures and watched time; no need to play every channel. |
| Spread work across providers | Balanced | Inspect occupied slots and headroom for clients outside this server. |
| Favor one subscription | Priority first | Check priorities and keep a compatible backup. |
| Choose a specific source | Select it while the channel is idle | A later valid choice joins the existing session. An explicit pin can limit fallback. |
| Support a slower device | Review Devices → Playback and compatible HLS profiles | Confirm encoder support and CPU/GPU load before enabling transcoding. |

**One feed means one active upstream per canonical live channel on one running instance.** Two viewers of that same channel can share even across TS and HLS. Separate channels, VOD, independent servers, metadata refreshes and reconnects are different requests. A provider slot limit does not guarantee a provider will never throttle an account.

### Diagnose without tuning another stream

1. In Operations compare active viewers, provider slots, relay interruptions and Traffic. HLS leases can linger. Check [routing history and limits](OPERATIONS.md#read-the-operations-console).
2. Compare Gander's frame movement with ChanMesh packet times. Several streams under a shared login make attribution ambiguous. A missing measurement is not proof of failure.
3. For authentication or rate-limit failures, honor the cooldown. Do not repeatedly refresh, test logins or rotate providers. Check the saved account and provider policy privately.
4. Before changing a plan, try the [local verification commands](#verify-locally). The generated-source tests exercise sharing, pins and failover without real account data.

<details>
<summary>Publishing rules, source selection and privacy notes</summary>

**TV lineup editions:** In integrated Studio choose Review & publish. Check the differences for one login, publish, reload the player and check its request history. Use All accounts to replace the pilot. Restore previous toggles the last two editions. Only exact source matches receive new labels and folders. Profile restrictions and stream IDs are unchanged. Optional follow applies to new channel IDs in explicitly routed groups with unanimous folders. New groups, ambiguous matches, dynamic events, exclusions and suggested merges are not automatically published. The authenticated edition-status endpoint shows requests since restart, not screen-level acknowledgment.

**Shared live TV:** The first viewer can select a source for an idle channel. While that channel is open, a later viewer selecting another valid source joins the existing feed instead of changing it for everyone or using another provider slot. This applies across TS and HLS. The source marked “Playing now” is the feed being measured, not necessarily the last option clicked. Stop all viewers and let HLS expire before comparing a different source. Distinct channel IDs (including different affiliates) still have separate feeds.

Optional local release guard: install Gitleaks and, if you have no other Git hooks configured, run `git config --local core.hooksPath .githooks`. Push from the branch you have checked out. Check new branches against an already reviewed main branch. This hook is not server-side enforcement.

Open **Guide Studio** from Operations to explore the saved provider inventory, including entries outside the everyday lineup. It runs under the same admin login, reads the local catalog without upstream probes and stores edits in a separate encrypted draft. The draft does not publish to devices. Standalone Studio has a separate draft; do not overwrite a production database to move one.

**Before publishing a fork:** use a private data directory outside the checkout. Never attach real playlists, database volumes, encryption keys, screenshots of live accounts, guide exports or support logs. With Gitleaks installed, run `bash check-release.sh origin/main` against your outgoing commits, review the diff and commit metadata manually, then package only the checked commit with `git archive`. The script runs locally, not automatically on GitHub. It cannot recognize every secret or personal detail, or remove earlier history.

**Passive routing history:** completed playback attempts contribute to a local encrypted checkpoint every two minutes and at orderly exit. Up to 4,096 recently observed feeds are restored, excluding observations inactive for 14 days. Watch credit is capped at two hours and decays with a 24-hour half-life, as do failure penalties. Provider capacity, scheduled windows, explicit pins and priority mode still apply. Changing a stream address or name starts new evidence. No synthetic playback is scheduled.

**Operations edition:** Start with the [five-provider setup, migration and rollback guide](OPERATIONS.md). The home screen is now a live operations console. Use Guide inbox to review provider changes, Categories to consolidate the guide, and Users & devices to provision viewers. Older screenshots below illustrate the original workflows.

</details>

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

Open `http://localhost:8080` and sign in on the ChanMesh sign-in page with `CHANMESH_ADMIN_PASSWORD`. The browser stays signed in for about six months, until you choose Sign out, or until the password changes. Scripts and other services can keep calling the admin API with HTTP Basic as `admin` and the same password. Browsers are only admitted by the sign-in page, so a password an older version left in a browser's memory cannot bypass Sign out. ChanMesh does not generate an initial admin password. After you change it in **Settings**, the password saved in the encrypted data volume takes precedence over the environment variable, including after restart. The default binding is loopback; use `CHANMESH_BIND` and `CHANMESH_PORT` to change it. Use TLS whenever the browser or a device is not on a trusted network. Keep the admin UI and API behind a VPN or LAN firewall when publishing only the device paths through nginx. Disable access logging or redact device credentials on Xtream and device feed routes; these protocols put passwords in URLs. ChanMesh does not read or modify Dispatcharr.

Without Docker, build with Go 1.22+, Node 22+, and npm:

```sh
npm --prefix web ci
npm --prefix web run build
CGO_ENABLED=0 go build -o chanmesh .
./chanmesh -listen 127.0.0.1:8080 -data ./data
```

The data directory is private. The SQLite WAL database uses an encrypted payload and the encryption key is stored beside it as a mode-0600 file. Back up the complete data directory while ChanMesh is stopped (or use a consistent SQLite backup plus the key). The key is required to restore the database; this is encryption at rest, not protection from someone with filesystem access to both files.

## Workflow

### Operate the control center

1. Open **Operations** to compare live viewers with upstream feeds and free slots. Choose a lineup count to browse channels with missing listings or multiple providers. Multiple feeds from one provider are not provider redundancy.
2. In **Providers**, expand **Source coverage and refresh history**. This reads saved data only. Intake counts refer to feeds; event slots can create multiple channel rows. The first source is a catalog reference, not a playback guarantee. Capacity, health, pins and game safeguards affect live routing.
3. Open **Channels** and choose a provider and coverage filter. **Guide conflict** compares the first feed with the first feed from each other provider, or the first other provider for a selected primary. Four or more distinct aligned listings with no matching titles flag a conflict. Inspect the evidence before splitting or merging. Select up to 50 regular channels on the current page to hide or unhide together. A stale selection is rejected, and unhiding does not override device filters.
4. Filter **Guide inbox** by provider, then by new, changed, partially filtered or reviewed groups. Open a group to inspect its membership. Reviewing a version acknowledges it without approving held feeds. Use **Review queue** for inclusion decisions. A changed version returns to the inbox.
5. In **Users & devices**, check live and VOD use, limits and permissions. Open an account to edit it or expand **Add a device** to provision a new one.
6. Search **Activity** by provider or filter by event type. The encrypted store retains the latest 300 settings and refresh events and 100 device changes. History begins after upgrade. Relay incidents are in memory. This operational timeline is not a complete security audit.
7. In **Settings**, save guide and notification changes separately from the home market. Wait for the saved time. Changing the admin password requires signing in again.

### Confirm a provider change

In **Providers**, choose **Edit**. Leave the server URL blank to keep it. Changing the connection or guide can clear the cached lineup until the next successful catalog refresh. Choose **Save provider** once and wait for the hostname confirmation. If the status reload fails, use **Reload status** instead of submitting again.

Saving and fetching are separate. **Wait** counts down to manual refresh eligibility, not the next automatic check. The minimum interval is 30 minutes between attempts; failed checks and metadata pauses can extend it. Check **Last catalog success** and expand **Connection, guide and maintenance** for guide timing and the last recorded settings save. Older configurations may show **Not recorded** until edited.

### Live game failover

On ordinary stations with a current named matchup, ChanMesh checks each feed's cached provider guide before reserving capacity. Both teams in listing order, broadcast variant, Spanish-language classification and start time (within 15 minutes) must agree. Quality and provider priority rank the remaining feeds. A pin cannot override this filter. This requires no extra provider requests. The player-facing source list (`/channel-sources/<id>`) marks each source `Verified` by the same check and adds `Recent`, a failure count that fades over a day, so a player can open the broadcast most likely to start. Both come from data ChanMesh already holds; reading them opens no stream.

If no feed matches, only the original primary with no current source listing can remain eligible. Overlapping channel listings with a recognized game disable backup rotation. Generic sports titles, scheduled event slots and unlabeled “A at B” titles without sports context are outside this rule. A matching listing cannot verify the actual picture.

1. Add an account in **Providers**. Xtream uses a server origin and login; M3U uses the complete playlist URL and an optional explicit XMLTV URL. Credentials are never returned to the browser after saving, and a blank credential in the provider editor retains the old one. Configure metadata only for accounts you are permitted to use.
2. Check **Channels**, **Review queue**, and **Categories**. Language filtering decides once per provider group from country and language labels and aggregated channel signals. One review decision applies to that provider group and its future streams; clear non-English exceptions can be excluded from automatically kept groups. Catalog matching uses a shared schedule of consecutive programmes, guide IDs, callsigns and normalized names. Separate time shifts and known regions are guarded. Confirm mistaken matches via split/merge. Higher provider priority ranks first; matching doesn't measure streaming quality.
3. Optionally set a home ZIP in **Locals** or **Settings**. If the ZIP is outside the bundled offline table or the suggested market is wrong, find your market by city, town, or market name and select it as an override. Home-market stations appear in **Locals**; other affiliates appear in **National ABC**, **National NBC**, **National CBS**, **National FOX**, **National PBS**, **National CW**, or **National Other**. Without a home market, all affiliates use those National categories. Spanish-language stations are off by default. Sports is not promoted above general entertainment; optional subgroups use league/team labels found in provider metadata.

   The offline lookup combines the FCC's [2016 STELAR report, Appendix A](https://docs.fcc.gov/public/attachments/DA-16-613A2.pdf) (county markets and licensed stations) with the Census Bureau's [2020 ZIP Code Tabulation Area/county relationship file](https://www.census.gov/programs-surveys/geography/technical-documentation/records-layout/2020-zcta-record-layout.html). Where a ZCTA crosses market lines, the market with the largest land overlap wins. [GeoNames postal data](https://download.geonames.org/export/zip/) ([CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)) adds town aliases and ZIPs with a known county but no ZCTA, with a same-state fallback when all known ZIPs sharing a prefix point to one market. This is an offline approximation, not a current Nielsen ZIP-by-DMA product; some PO Box, new ZIPs, and remote areas may need a manual override.
4. Use **Devices** to create one credential per player. Use the displayed Xtream server, username and password, or enter the provided M3U and XMLTV URLs manually. Set the **Public base URL** to the externally reachable HTTPS origin if behind a reverse proxy. Keep the admin endpoints private.

The default device lineup lists each channel once. It includes identified events that are live or start within 24 hours; ChanMesh creates a guide listing from the event title and start time when there is no provider listing. A start time parsed from a stream name without a time zone is interpreted as UTC, and an unknown duration is estimated at three hours. Settings can include unidentified numbered event slots and 24/7 channels, both off by default. Unclassified provider groups and 24/7 channels remain browsable in the admin catalog. In **Devices**, give a player a custom category selection to include those groups or limit the channels it receives. The same lineup applies to its M3U, XMLTV, and Xtream outputs.

ChanMesh makes serial, jittered live metadata requests (new providers default to 180 minutes plus 0–10 minutes, minimum 30), uses upstream HTTP validators when available, backs off on repeated errors, and refreshes guides less frequently. The UI reports upstream errors; a metadata failure does not discard a previously ingested live catalog. Alerts stay in ChanMesh unless you configure an optional ntfy topic URL in Settings. Dynamic categories stay for 24 hours after the last observation. Guide output is buffered in memory, compressed for gzip-capable clients, and updated on catalog changes and 15-minute intervals. Device exports require authentication. Catch-up is not supported. See [provider pacing](OPERATIONS.md#provider-pacing) for guide timing and shared cooldowns.

### Movies & Series

Open **Movies & series** in Operations for a searchable, combined title list or filter it by provider. Multiple encodes at one provider count once. Series coverage is separate from episode coverage: only already cached season details are counted. Numbering gaps are hints between known episodes, not proof of a missing episode. Reading this page never requests playback, artwork or additional metadata. Preview mode intentionally leaves the library empty.

Use the device's **Xtream login** (not the M3U link) to browse movies and series from enabled Xtream providers. In **Devices → Movies & Series profile**, choose which genres the device can access without changing its live lineup. ChanMesh saves normalized VOD lists in encrypted SQLite pages and preserves each provider’s original 6–12 hour refresh deadline across restarts. A first install or upgrade without a usable snapshot still needs a normal catalog refresh. Disabling, deleting or changing an account clears its saved list. Treat database backups and keys as private. Individual item and episode details are fetched on demand. It filters explicit non-English and adult content, holds titles with uncertain language cues in **Review queue**, deduplicates by TMDB ID or title and release year, and groups titles by genre. A VOD review decision applies only to uncertain titles in the indicated provider group, not to live TV or confidently classified titles. ChanMesh prefers public TMDB artwork and serves other provider artwork through its authenticated `/img/` route.

Movie and episode playback is proxied with byte-range support and shares the per-provider budget with live playback. ChanMesh tries a backup if the first source cannot start. If a file stalls after the response has started, the player must reconnect; ChanMesh does not splice different encodes into the same response. When publishing behind a reverse proxy, allow the device-authenticated `/movie/` and `/series/` paths and keep their credentials out of access logs.

### Live playback

In **Devices → Playback**, set a concurrent live/VOD stream limit or leave it unlimited. **Auto** starts clients on the original stream. The Live TV app can request a lower quality after repeated buffering or reconnects if the same source is still delivering to another device; other players stay on passthrough unless a fixed quality is configured. The app retries the original stream after ten minutes of uninterrupted playback. **Original** disables automatic transcoding. **Normalize timestamps** optionally remuxes original-quality streams to HLS with codec copy; it does not re-encode audio or video or guarantee repair of upstream timestamp jumps. HLS sessions stop after polling goes idle. If using a reverse proxy, include the device-authenticated `/channel-sources/`, `/adaptive-quality/`, `/img/`, and `/hls/` routes and exclude device credentials from access logs.

Playback is enabled by default; set `CHANMESH_DISABLE_PLAYBACK=1` for metadata-only operation. ChanMesh opens an upstream only when a channel is requested. MPEG-TS viewers of the same channel share one upstream across devices, subject to the stricter of the configured provider limit and the provider-reported account maximum. Keep this limit below the account maximum if you also use the account outside ChanMesh. Provider URLs are not sent to players.

ChanMesh probes quality from the live TS buffer when `ffprobe` is available. If a source drops or stalls, it is temporarily demoted and an eligible backup takes over on the same HTTP connection. The player may need a moment to recover if the streams use different timestamps or formats. The admin-only `/api/playback` endpoint shows live upstream counts and measured source health.

With `ffmpeg` installed (included in the container), add `output=m3u8` to the M3U download URL for HLS remuxing, or use the `.m3u8` extension instead of `.ts` on an individual stream. HLS and TS share the same channel upstream. HLS remux requires a codec supported by the player. For an optional 720p H.264 NVENC profile, pass `?profile=nvenc` on an individual `.m3u8` URL, set `CHANMESH_ENABLE_NVENC=1`, and expose a compatible NVIDIA GPU and its video driver libraries to ChanMesh (with NVIDIA Container Toolkit for Docker). ChanMesh checks the encoder at startup and uses remuxing if it is unavailable. The standard Compose configuration does not require or reserve a GPU.

## Memory diagnostics

Compose defaults to `GOMEMLIMIT=1536MiB`. This is a soft limit on Go-managed memory, not a container RSS cap; override it in the Compose environment if needed.

To download a heap profile from the host (curl prompts for the admin password):

```sh
curl -fsS -u admin 'http://127.0.0.1:8080/debug/pprof/heap?gc=1' -o chanmesh.heap
go tool pprof -top -inuse_space chanmesh.heap
```

`/debug/pprof/` requires admin Basic authentication. Keep it off public reverse-proxy routes and treat downloaded profiles as private.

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
