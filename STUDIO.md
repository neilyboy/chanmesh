# Guide Studio

## Station display versus schedules

My guide and Set aside can show one local station even when its provider
schedules disagree. Explicit matching call signs and the same network,
market and service are required. Sources that only imply a city, delayed
editions and uncertain subchannels do not qualify for this extra grouping.
Directory and original groups retain the underlying schedule rows.

Each provider gets one vote for the current program and one for the next.
Conflicting variants abstain. A title and both boundaries need a strict
majority of all represented providers, with at least two agreeing. Without
a current majority the display invites comparison instead of picking a feed.
Station-wide category edits apply to the underlying rows. Separate row
choices or group overrides disable the combined view. Neither the game
index nor guide inheritance nor player routing uses these display groups.

## Investigating withheld schedules

Directory → Guide checks → Withheld groups the current scope by primary
review clue. Open a row for source names and example listings. A comparison
may include a separate candidate from the same channel family. The count
is per grouped row, not per pair. A possible time shift requires at least
three distinct non-repeated shared titles and at least 80% agreement on a
nonzero half-hour increment up to four hours, within three minutes.

Guide mapping warnings require the same ID and at most 25% agreement on
four or more compared titles. Neither an offset nor a mapping warning
proves which feed is correct. These findings do not permit inheritance,
change grouping or promote a playback backup. For non-withheld groups,
source agreement counts other distinct providers matching three or more
native titles, not the number of resolutions or inherited slots.

## Directory guide checks

Directory → Guide checks compares grouped linear channels and affiliates.
Expand a row to see each source's own snapshot titles and any borrowed
listings starting within the next 24 hours or in progress. Times are relative
to the saved catalog. A fill is a Studio projection only, not an edit to XMLTV,
game evidence, stream routing or player output.

An empty slot requires another provider and either three matching distinct
scheduled titles or an exact guide ID with two independently agreeing donors
that also match on at least three distinct titles. Multiple resolutions from
one provider count once. Occupied slots, including placeholders, are never
overwritten. Ambiguous channel families and conflicting comparisons withhold
fills. The categories describe rows, not individual listings: Gaps filled
means at least one slot was filled, not that every source has a complete day.

## My Sports and Primetime

Expand a timed, non-review matchup to star either team or the competition.
My Sports combines those choices for the next 48 hours and active guide
windows. Choose a saved star to remove it. Team names match normalized
labels within a league, so alternate provider spellings can miss. Favorites
are saved per browser and sent to Studio as filters, not to providers.
Primetime covers the remaining local 6 PM to 11 PM window, including earlier
starts with guide coverage extending into that window. After 11 PM it is
empty until the next local date.

## Dynamic sports categories

In My guide, the Sports shortcuts count consolidated matchups, not feeds.
Live Now requires a current guide window. Starting Soon shows the next
60 minutes, even across midnight. Today’s Games includes ongoing games
and remaining starts before midnight in the browser time zone. The three
counts overlap. A label-only start can appear ahead of time but does not
establish live status. Expired feeds drop out individually.

The sidebar and open category recheck saved metadata every 30 seconds
while visible and on return. The categories always use the current clock,
even if Game Center was set to replay. Uncertain games stay in Needs review.
These are Studio views only: no playlist changes, stream probes or new
provider requests. Scheduled times cannot confirm actual playback.

## Sports filters

Sports, Sports extras and All sports combine feed type, schedule evidence,
league, service, group, provider, search and coverage. Core networks selects
recognized sports or regional network tags outside event feeds. Multiple
providers counts distinct providers, not just stream variants. Reset filters
restores the current section without editing the draft.

Game Center offers 3, 6, 12 and 24 hour windows including ongoing listings.
These omit undated and review-only cases; Needs review clears that window.
Provider and timing source must match the same feed, but the comparison
still shows other feeds. Times describe schedules, not live stream probes.

## What's new

After the first mirror import, open What's new to compare all provider
listings with the original Studio snapshot. This is a net comparison, not
an event log: reverted changes disappear. The baseline survives restarts
until the underlying snapshot is replaced. Search both old and current labels.
Group changes count separately from individual listings. A reused unique
provider ID indicates a changed label or group, not proof of station identity.
Missing or repeated IDs are compared by occurrence, without guessing moves.
Restricted groups are hidden by default. Schedule-only updates do not count.

## Optional read-only catalog mirror

Start with a working snapshot preview and its separate draft volume. Set
STUDIO_SOURCE_VOLUME to the existing production Docker volume name, never
the Studio volume. Keep your existing Studio bind address, ZIP, project name
and admin environment. Example from the Studio checkout:

    studio() { docker compose -p chanmesh-studio -f compose.studio.yaml -f compose.mirror.yaml "$@"; }
    studio up -d --build --wait mirror
    studio up -d --build --wait studio
    studio logs --tail 50 studio

The network-disabled helper opens SQLite read-only every five minutes. It
needs access to the production key and readable WAL and shared-memory files.
If checks fail, do not grant write access. Only catalog and schedule metadata
cross to Studio. Treat the compressed exchange volume as private plaintext.
Studio checks for changes every minute. The catalog time is the most recent
provider success, not the mirror heartbeat or a guarantee of EPG freshness.

Open Private draft for check time, import time and group deltas. An invalid
export, older timestamp, failed inventory reconciliation or drop of at least
half of an enabled provider's 20+ listings holds the previous in-memory index.
Check the production catalog before accepting a deliberate large change.
Restarting starts from the original Studio snapshot and rechecks the export.
Draft choices stay local. To revert, run `studio stop mirror` then recreate
Studio using only compose.studio.yaml and the same project and environment.
Keep the Studio volume. No player or provider configuration needs to change.

## Game Center

My guide → Game Center compares matchup listings in a rolling 48-hour window
using up to seven days of saved entries, plus undated labels for review. It is not a live
scoreboard. Use Multiple providers for timed candidates, Compare feeds for
all multi-feed rows (including review cases), and Needs review for uncertain
listings. The time shown uses the browser's time zone. Expand a row to read the
original provider, channel, program, and any edition or commentary labels.

Opponents are compared in either order, with NFL-only aliases. A timed
candidate requires matching competition, opponents, variant and UTC minute.
Conflicting guide and label evidence, missing zones on name-only feeds,
ambiguous regional daylight-saving timestamps and replays require review.
Undated comparison rows can encompass different occurrences of a matchup.
No comparison changes the source pool, ranking, failover or playlist. Channels
without parseable matchups remain accessible through All sports or inventory.

The current clock checks local data every minute while the tab is visible.
The Next hour filter includes starts up to 60 minutes ahead. In guide window
requires a current XMLTV entry, not just a name-based estimated duration.
Expired feeds drop out independently. Replay snapshot uses the original
catalog timestamp and is the default when it is over 24 hours old. Provider
guide coverage shows saved settings, not the current production configuration.
The last guide success may be unknown for snapshots from older builds.

## All sports

Open My guide → All sports. The default includes recognized event slots, networks,
off-season feeds, and listings with no EPG. Choose a league shortcut or use the
sport dropdown, then narrow to a service, original group, or provider. Sport
counts reflect the provider and schedule coverage filters, before filtering by
service, group or search text. Tags overlap and never authorize a backup match.
Other sports includes specialty sports and sports feeds without a specific tag.
Snapshot title matches are not proof that a game is live. Hide explicit
placeholders is optional and keeps feeds with unknown schedules.

## Coverage checks

Outside full guide lists only rows not already included in Full guide, excluding
adult, manually hidden and disabled rows. Use a reason, provider and original
group together to track down a missing station. Source totals count each input
listing, while the four guide buckets count grouped rows. The startup inventory
audit also reconciles every original group's input and indexed source counts.

Streaming, Sports extras and Events & PPV can be filtered by schedule evidence.
A current or next title takes priority over a dated name or matchup, then an
explicit placeholder, then unknown. None of those states verifies live playback.
For supported audio brands the same service, number and title can establish
a match without schedules. Conflicting guide IDs or compared programs veto it.

## Full guide and Everyday TV

My guide opens on Full guide. Everyday TV comes first, followed by additional
listings from Streaming, Sports extras, Music & radio, Events & PPV and 24/7
channels. Collections can overlap. ESPN+ can be found in two collections but
each station appears once in Full guide. A collection is not a fallback pool.
Numbered event slots are not assumed to be equivalent across providers.

Slim everyday TV and My picks only affect Everyday TV, not collection browsing.
Set aside means outside Everyday TV. Explicit hides and disabled providers are
respected. Open a collection and use the original group selector to inspect
provider categories. Audio stations only uses provider and station labels,
not a live codec check. Adult 18+ is separate from Full guide and requires a
confirmation to open the collection. This is not a parental control: the
private admin inventory still contains original provider labels and samples.
Studio uses a snapshot and does not publish these changes to players.

## Directory and match review

Studio ignores common XMLTV New badges and equivalent clock formats in program titles. Where a strict majority of at least two distinct providers agrees on a local listing, a competing row goes to Review rather than joining the backup pool. Ties stay visible. Directory → Check matches → Held sources shows both sides in the full catalog. A schedule resembling a different station is a guide-mapping warning, not proof about the video. Explicit channel and group choices take precedence.

The Directory tab is a preview of category paths, not a playlist change. Browse the non-hidden catalog or switch to My guide only. Choose Locals, network and state, or Streaming and service. Labels downloads the ordered flat paths for the scope and match filter, not stream addresses. Original source names and groups remain visible when a row is expanded.

Grouped shows stations with more than one listing, not necessarily more than one provider. Check matches shows rows sharing an identity but kept separate. Use Compare to see the source labels, group origins and schedule evidence together. A missing guide is not proof that two feeds are identical. A schedule mismatch can also be bad metadata.

The matcher distinguishes callsigns, network affiliations, digital subchannels, territorial and time variants. It compares incoming schedules against the whole candidate pool. National aliases need a matching guide ID or corroborating titles; local affiliates can also match by broadcast identity. Event slots, hidden streams and unknown affiliates are not automatically joined by name. Directory branches come from station metadata, service labels and category rules. A provider with many quality encodings does not receive extra votes for the same category. The guide and directory are separate: changing a channel's guide shelf does not rewrite its suggested directory path.

## Slim guide

Open My guide → Slim guide. Preview counts apply to the whole draft, not only the current search. Nothing changes until Save filters. The nine category toggles control built-in categories; individual assignments override filtering. Filters persist in the private draft. Use Set aside → Filtered to inspect reasons and move individual exceptions back. Clear filters keeps your edits. Undo reverses the last save until restart.

- US & English: remove likely overseas and non-English feeds, including language signals from schedule metadata. Unknowns remain. Already excluded groups remain under International.
- Everyday: also suppress likely events and replays, radio, shopping, and single-provider channels without a current program in the snapshot.
- Multiple providers: apply the same content rules and require more than one provider, not just two video encodings. This is not a playback test.
- With listings: apply the same content rules but require a current schedule entry instead of multiple providers.

Local TV bypasses schedule and provider-count rules. Rule counts can overlap. A missing snapshot entry does not mean a stream is broken. Use individual rules to keep English international channels or US Spanish programming. All filters are reversible and do not edit the upstream catalog.

## Deployment

This optional preview reads the provider streams and schedules saved in a separate ChanMesh snapshot. It does not reuse the assembled lineup, fetch provider updates, serve playlists, or play video. The program timestamp is the latest provider success in the snapshot, not the current time.

Use an independent Docker volume named chanmesh-studio-data containing a consistent offline copy of chanmesh.db and its key, accessible only to UID 10001. Never mount the production volume. Supply CHANMESH_ADMIN_PASSWORD and optionally STUDIO_ZIP, STUDIO_BIND (default loopback) and STUDIO_PORT (default 18081). Run docker compose -p chanmesh-studio -f compose.studio.yaml up -d --build. Keep this admin service private and use HTTPS for remote access.

My guide shows suggestions. My picks only excludes automatic selections but retains explicit choices. Provider groups shows original labels; group detail shows consolidated channels. Expand a row to inspect individual listings and matching evidence. Matching uses normalized names plus schedule agreement or a matching guide ID without a detected schedule conflict. Multiple sources do not guarantee working playback.

Individual choices override group choices. Conflicting groups go to Review. Set aside retains excluded channels. Changes persist in the preview database; one-step undo is in memory. Reset draft removes assignments and custom categories. No changes are published to players.
