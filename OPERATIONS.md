# ChanMesh operations edition

## Compact guide and reliability

**Decoder recovery:** A managed TS viewer may retry with `cm_join=fresh` after a parser error. Only that response skips packets cached before the request and waits for the next program table and complete track starts. This may add startup delay. Normal joins keep the burst buffer. This hint never reserves another provider, clears the shared ring or changes a pin. It does not repair corrupt input.

**Bursty live feeds:** With an eligible backup the relay can normally shorten a ten-second packet timeout to seven or five seconds. If the same open response recovered twice from pauses of at least four seconds in the past minute, the relay allows the longer of those two pauses plus 1.5 seconds of margin, without exceeding the configured ceiling. This is evaluated on a gap and at periodic budget checks. A different response starts fresh. No probe or extra connection is opened to learn this pattern. A genuinely stalled feed can consequently take longer to switch. Recovered gaps still count in source health.

In Guide Studio, choose Review & publish, select the account that owns the current compact local edition, then choose Compact guide · Playback reliability. Review the folder counts and channel-ID check before publishing. Reload the playlist and guide in the TV app. Restore previous returns to the preceding edition and its account scope; reload again after restoring.

The compact view combines service subfolders, everyday genres and related leagues. It keeps home stations, national affiliate lists, radio and numbered event slots separate. Existing access rules run first. Folder changes do not edit routes or remove channels. Use Combine folders and rank channels for the less compact layout without playback-based ranking.

On playlist and live-list requests, manual ordering takes precedence. For eligible linear listings, a current guide entry adds four points and distinct source providers add up to three. The strongest available feed contributes a bounded adjustment: +1 or +2 after five or thirty weighted relay minutes, or −2 or −4 at 0.5 or 1.5 weighted recent failures. Stalls are counted once as failures. An unobserved feed scores zero. Minutes and failures have a 24-hour half-life. Ranking ignores observations aged 14 days or more and ignores replaced feeds. The encrypted relay checkpoint holds up to 4,096 recent feed records and no viewer identifiers. No extra playback probes are made. These observations describe the server relay, not client-side buffering or picture quality.

This is a source build for Docker Compose, based on [ChanMesh revision 7ae03ad](https://github.com/neilyboy/chanmesh/tree/7ae03addbafbe6cb0efcbae10be0f0c03b219689). The existing Go service, embedded web UI and encrypted SQLite storage are retained. No cloud service or new database is required. Use only accounts and sharing arrangements your providers permit.

## Provider pacing

New providers default to a 180-minute catalog interval plus 0–10 minutes.
Existing intervals are preserved. A normal XMLTV check becomes eligible after
eight hours and waits for a successful catalog refresh. A manual catalog
refresh does not override the guide timer. The Providers screen distinguishes
catalog success from guide success. A cached validation counts as success.
An empty parsed guide cannot replace an existing nonempty guide.

Ordinary guide errors increase the minimum retry delay from 2 to 4, 8, 16,
then 24 hours. HTTP 429 pauses the provider's scheduled metadata for at least
eight hours. HTTP 401, 403 or rejected Xtream logins pause it for at least
24 hours. Longer Retry-After instructions take precedence. Background live,
guide and VOD catalog imports run serially within one instance and share the
saved pause per provider record. This does not coordinate independent installs,
duplicate accounts, on-demand detail requests, playback or artwork. Check
provider terms before enabling an import. Preview mode does not run imports.

## Try it separately

From the extracted chanmesh directory, choose an unused port and an isolated Compose project. The following Bash commands keep the password out of shell history. Keep the password available through a private environment for later Compose commands.

```bash
read -rsp 'Choose an admin password (12+ characters): ' CHANMESH_ADMIN_PASSWORD
echo
export CHANMESH_ADMIN_PASSWORD
export CHANMESH_PORT=18080 CHANMESH_BIND=127.0.0.1
docker compose -p chanmesh-trial up -d --build
docker compose -p chanmesh-trial ps
curl -fsS http://127.0.0.1:18080/healthz
```

Open http://127.0.0.1:18080 on the host or through an SSH tunnel. Log in as admin. The trial uses its own volume. Do not point a second instance at a live database or duplicate active accounts across instances without accounting for their limits. Stop the trial with `docker compose -p chanmesh-trial down` and unset the trial port and bind variables before upgrading production.

## Upgrade and roll back

Before stopping anything, run the candidate image with the current data volume mounted read-only and networking disabled. Substitute the actual volume and candidate image names:

```bash
docker run --rm --network none --read-only --mount type=volume,src=EXISTING_VOLUME,dst=/data,readonly CANDIDATE_IMAGE -rehearse
```

This opens the encrypted SQLite catalog and device settings in one read transaction, then performs an in-memory rebuild. It does not start a provider scheduler or tune a stream. Only counts are printed. Entry changes are summed across device profiles. Investigate removals, changed identities, missing guide coverage, lost backups, duplicate IDs, restricted entries and malformed or empty playlists before proceeding. Studio figures count underlying rows before station presentation and refer to default sorting, not a private draft. A row without a channel is a discovery item, not proof that an upstream feed is playable. A successful command alone does not authorize a cutover.

1. Record your original Compose project name, volume mounts, image, environment and exact code revision. Keep the old source and image. Check for custom paths before assuming the default volume name.
2. From the original project, with its normal environment loaded, stop playback and take a cold backup of the entire data directory including the key. Example for the standard service and volume, from a private directory:

   ```bash
   umask 077
   backup="$(mktemp -d "$HOME/chanmesh-backup.XXXXXXXX")"
   docker compose stop chanmesh
   docker compose cp chanmesh:/data/. "$backup/"
   ls -la "$backup"
   ```

3. Verify the backup contains both database and key. Use the new code with the **same production Compose project and data volume**, preserving environment overrides and file ownership. Run `docker compose up -d --build`. The first startup rebuilds the catalog from retained metadata for catalog version 18. Review channel IDs, conflicts, access profiles and device output before resuming use.
4. For rollback, stop the new instance. Restore the entire cold backup into an empty replacement data volume with the original permissions and ownership, then run the original code with that restored volume. Do not mix database, WAL or key files from different snapshots. Do not use `down -v` on production.

Keep the admin UI, /api/ and /debug/ private. Use TLS and limit remote access to the player routes documented in [README](README.md). Never log credential-bearing URLs.

## Build one guide from five providers

1. **Providers:** add one source first. Verify expiry, guide and connection limits. Add the other providers in succession. The effective cap is the lower of your configured limit and the reported maximum, with one as the unknown fallback. Leave headroom for clients outside ChanMesh.
2. **Categories:** create your own small set, for example Local, News, Entertainment, Movies, Sports, Kids and Documentary. Use the small, empty, hidden and merged filters. Overlap suggestions require at least three shared, visible, movable stations and at least 80% overlap in the smaller group. They are suggestions only. Review access changes, then merge. Use the Merged filter to unmerge.
3. **Guide inbox:** all enabled live groups are initially unreviewed, including filtered groups. Filter by provider, open a group and inspect its full list. Select related groups across providers and choose a destination, or just mark them reviewed. Select all applies across matching pages. Routing applies to eligible kept sources, including future additions, without disabling language filters, source overrides or event/adult handling. A manually moved channel can take precedence. Restore automatic placement to remove a route.
4. **Subsequent refreshes:** new groups and changed source IDs or names return to the inbox. Opening a changed group shows new or renamed rows first and counts removals since review. A rename can appear as both a removal and an addition. These are current snapshots, not permanent archives of groups that disappeared entirely. Acknowledging a group does not resolve separate language decisions in Review queue. Check Hidden for excluded content.
5. **Channels:** filter for missing guides, single sources or backups. Inspect Now/Next and expand the channel to see match reasons and schedule evidence against the first source. A reference is not necessarily the active upstream. Split a wrong backup. Use explicit merges only after checking regional, time-shift and language variants.
6. **Users & devices:** issue separate credentials, set a stream cap and end date, and choose the exported categories. Copying a lineup copies category selection, idle visibility and VOD exclusions once. It does not copy passwords, adult access, expiry, notes, quality or limits. Choose those independently. Check the actual M3U/XMLTV or Xtream output in a player.

## What the automation decides

- **Schedule checks:** existing ID, station, name, region, time-shift and programme matching still runs. For automatic linear matches a second check compares representative guides from two hours before through 24 hours ahead, using up to 12 distinct title pairs starting within five minutes. Four or more comparisons with zero agreement block an automatic match. The inbox lists up to 500 recorded conflicts per rebuild. A manual merge overrides the check. Three or more matches and at least 75% agreement are labeled corroborated. Missing listings are not a veto. Programme metadata cannot prove identical video. Special events retain their event-window logic.
- **Partial imports:** when a successful live fetch would reduce a catalog of 20 or more sources by at least half, the existing catalog stays active. Inspect Review shrink in Providers. Accept the versioned snapshot if intentional, or wait for a normal refresh. The preview shows up to 50 missing examples. This is not a guard against replacing credentials, changing endpoints or deliberately deleting a provider.
- **Provider maintenance:** use Drain, check Removal impact, wait for reservations to reach zero, then remove. Existing relays can keep serving viewers while draining. New live and VOD reservations skip that provider. Impact counts catalog alternatives, not availability, event eligibility, client-specific access or playability. An already disabled provider may no longer have channels in the current catalog.

## Read the operations console

- **Stability first** retains the original selection policy. **Balanced** favors sources without a failure in the last ten minutes, then lower occupied fraction, then priority. **Priority first** prefers higher priorities. Retry cooldowns, explicit pins and slot limits still apply. Policy changes affect future reservations, not current sessions. Sharing is per canonical live channel per running instance, not one connection across different channels or VOD. Failover, reconnects, guide downloads and account refreshes can create additional upstream requests.
- **Traffic** refreshes every five seconds and keeps one hour of ten-second samples in process memory. Live counts include TS viewer connections and current HLS leases, not unique people. HLS counts can briefly linger. Slots reflect local use, not all provider-side traffic.
- **Relay interruptions** lists the last 100 events in memory, including recovered gaps of at least three seconds, HTTP errors, failed startup, ended streams and ten-second packet timeouts. The same events go to container logs without usernames or URLs. Use `docker compose logs --since 24h chanmesh | grep 'relay channel='` for longer review, subject to Docker log retention. Dashboard history resets at restart.
- **Interpretation:** recovered gaps are observational, not new failover triggers. Compare repeated failures by channel and provider before changing priorities. If multiple providers pause together check host and network load. If a single player buffers while other viewers stay steady, check that player and network. The proxy does not measure actual player buffer depth.

## Local verification

```bash
npm --prefix web ci
npm --prefix web run build
npm --prefix web test  # Node 22+
go test ./...
go test -race ./...
go vet ./...
```

For repeatable testing, use the fictional metadata server in [README](README.md) and the generated-media tests. No private provider exports are included.
## Workspace shortcuts

Open Workspace or press Ctrl/Cmd + K to find a page. Guide Studio opens destinations in another tab to preserve unsaved changes. Gander shortcuts use the configured CHANMESH_FLEET_PORT on this host; no account or device identifiers are sent in links. Use a matching Gander build for #family, #fleet, #plans/history and #plans/sync.

To list other self-hosted apps in the switcher, set `SUITE_LINKS` to comma-separated `Name=URL` pairs, for example `SUITE_LINKS=Dashboard=http://server.lan/,Renewals=http://server.lan:8010/`. Only `http` and `https` addresses without embedded credentials are shown. The switcher is unchanged when the variable is unset.
