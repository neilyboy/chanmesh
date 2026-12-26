# Same-game recovery

Optional and disabled by default. Set CHANMESH_GAME_ROUTES in the private
Compose environment to a comma-separated list of original:affiliate numeric
channel IDs. Never put real mappings or account data in the repository.
Duplicate origins, loops, chained routes and malformed lists disable all routes.

Use the offline command with the data directory mounted read-only and networking
disabled to check individual proposed pairs in order:

    chanmesh -data /data -check-game-routes 10:20,10:30

The output is one boolean per candidate, not a probe of availability. Select
only one destination per original channel in the actual configuration.

The original must have one native feed, have delivered packets and then timed
out. Source-pinned broadcasts keep their routing. The affiliate must have at
least two sources, the same supported US network and an unambiguous matching
sports listing with identical title, language, start and end. Local guide data
is not proof of what a provider is showing. Do not configure regional blackouts,
alternate commentary or feeds with unreliable guides as interchangeable.

ChanMesh closes the failed response and releases its slot before joining the
affiliate through the normal shared broadcast manager. No parallel test tune,
playlist edit or permanent channel merge occurs. The alternate feed is subject
to provider limits and normal health checks. It must be accessible to everyone
who can watch the original. A timed-out bridge, schedule change or programme end
returns routing to the original channel. A recovered packet gap alone does not
trigger a switch. The operations log records a matched game handoff.

Remove the setting and recreate the service when idle to turn this off.
