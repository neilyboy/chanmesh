# ChanMesh catalog audit

## Single-account clock pilot

Optional release pin: set CHANMESH_CLOCK_PIN_FILE to a new private file on persistent storage alongside CHANMESH_CLOCK_EDITION. Run -pin-clock-pilot offline with the exact verified edition number and permission to create that file. It runs the comparison first and never replaces an existing file. Keep both variables for the service. The pin allows later automatic extensions only while the original account and publication timestamp still match. A missing or invalid pin, a new publication or an account change disables the overlay. Without a pin, the exact-number rules below apply.

Run the read-only -check-clock-pilot comparison on a private offline snapshot first. CHANMESH_CLOCK_EDITION must equal a nonzero edition number scoped to exactly one existing account. The overlay is derived in memory. A changed edition disarms it, including an automatic edition increment. Check /api/clock-status after refresh. Remove the variable and recreate the service to disable the pilot. Do not rearm without confirming the intended account and comparing the remaining playlists. This pilot does not authorize a global catalog rebuild or automatic favorite redirects.

This source edition contains changes to automatic matching. Building it does not migrate the database. Do not replace a running server until you have compared the rebuilt guide and retained the previous image and a verified private backup.

## Inspect the saved catalog

Run the compiled binary with the service UID, read-only access to the data directory (including SQLite WAL files), and networking disabled. The audit reads a single saved snapshot, not a new provider download. Keep output outside the source tree.

```sh
umask 077
chanmesh -data /data -audit-catalog > /private/review.json
chanmesh -data /data -rehearse > /private/impact.json
chanmesh -data /data -check-favorites > /private/continuity.json
```

The first command examines existing groups. The second rebuilds in memory using the new rules and compares the device lineups. Stop if there are unexplained removals, identity changes, missing backups, unexpected device changes or restricted listings. A corrected event time can legitimately move an event into or out of a time-filtered guide. Never substitute a rehearsal for checking the actual device preview.

The third command requires an existing single-account edition. It compares visible linear channels with retired IDs against the candidate by provider and source identity. It emits counts only, does not read client favorites, and never creates redirects. Split pools require a human choice. A shared endpoint or shared event name does not prove identical video.

## Scope and release gate

- Initial and Guarded compare the earlier time-and-guide rebuild with the additional ID, station and scheduled-slot safeguards against the same saved snapshot. Missing counter keys mean zero when the section is present. Live window means scheduled time only.
- Isolation is an offline simulation: the projection selects the candidate state for the scoped account and the original state for every other account. Other playlists are compared byte for byte with fixed placeholder credentials. This is not a per-account streaming backend. ChangedDevices describes a global replacement, not a pilot release.
- Do not install this build on the shared server for a single-account trial. A live rollout requires separate catalog selection for playlist, guide, channel lookup and playback with a common stream broker. Never start a second provider-connected instance to preview it.
- StudioReasons groups everyday rows that lack a channel by decision. Audio, streaming and scheduledOrSlot are overlapping tags. Review the held rows in Studio; never bypass saved exclusions or alter a forced match based on this report.
- Before publishing, require zero unexplained feed losses and station swaps, a resolution for retired regular favorites, and no unintended changes to other devices. Audit again after a provider refresh.

## Interpret evidence

- Raw records and channel memberships are different units. One slot may represent several events. Unmapped records may have been excluded or held for review. Investigate kept-but-unmapped records first.
- Visible counts refer to the saved edition account when available, otherwise the default lineup. Findings can overlap. Restricted entries are omitted from the detailed queue. Internal channel numbers are private.
- A schedule conflict means at least four distinct aligned programme comparisons with no title matches. It is a review signal, not proof about video. Missing schedules do not count as conflicts. Matching metadata is not playback confirmation.
- Automatic joins check all comparable guide pairs across groups. Explicit joins remain operator decisions. Marked camera, commentary and language variants are separated during automatic event grouping. Unmarked variants can still require review.
- Dated ET, CT, MT and PT listings use the offset on the event date. Skipped or repeated local hours require stronger evidence. A clock mismatch may reflect a real guide correction, delay, or stale name.

## Optional private fixture comparison

No fixture collection service is required. For one provider at a time, supply a private JSON array with Day (YYYY-MM-DD), Clock (24-hour America/Chicago), Title and Links (pairs of exact source name and source group). Bind CHANMESH_FIXTURE_PROVIDER to the internal provider ID in the private process environment. Pass -fixtures /private/window.json alongside -audit-catalog. Without a binding, results are cross-catalog similarities only.

The ESPN+ diagnostic compares a numbered listing, participants, time and stored event. Even a matching listing does not authorize routing. Generic broadcaster hints are not event assignments. Fixture input never changes channel grouping, guide publication, streaming or failover. Do not commit fixture files, reports, credentials or provider exports.
