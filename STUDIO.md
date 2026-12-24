# Guide Studio

This optional preview reads the provider streams and schedules saved in a separate ChanMesh snapshot. It does not reuse the assembled lineup, fetch provider updates, serve playlists, or play video. The program timestamp is the latest provider success in the snapshot, not the current time.

Use an independent Docker volume named chanmesh-studio-data containing a consistent offline copy of chanmesh.db and its key, accessible only to UID 10001. Never mount the production volume. Supply CHANMESH_ADMIN_PASSWORD and optionally STUDIO_ZIP, STUDIO_BIND (default loopback) and STUDIO_PORT (default 18081). Run docker compose -p chanmesh-studio -f compose.studio.yaml up -d --build. Keep this admin service private and use HTTPS for remote access.

My guide shows suggestions. My picks only excludes automatic selections but retains explicit choices. Provider groups shows original labels; group detail shows consolidated channels. Expand a row to inspect individual listings and matching evidence. Matching uses normalized names plus schedule agreement or a matching guide ID without a detected schedule conflict. Multiple sources do not guarantee working playback.

Individual choices override group choices. Conflicting groups go to Review. Set aside retains excluded channels. Changes persist in the preview database; one-step undo is in memory. Reset draft removes assignments and custom categories. No changes are published to players.
