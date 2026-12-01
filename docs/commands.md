# Commands

All commands use this runtime path precedence:
1. CLI flags (where applicable)
2. Environment variables
3. `MUSIC_STATE_DIR` files (`.env`, `tokens.json`) unless `MUSIC_PLAYS_DIR` and/or `MUSIC_GENRES_PATH` override the data paths
4. Current working directory fallback (with warning)

OAuth tokens auto-refresh if they are expiring within 5 minutes.

---

## auth

```bash
./music-garden auth
```

Runs the full OAuth 2.0 authorization code flow:

1. Builds a Spotify authorization URL with the required scopes
2. Opens it in your default browser (macOS `open`)
3. For **localhost redirect URIs**: starts a local HTTP server on `:8888` to
   capture the callback automatically
4. For **external redirect URIs**: prompts you to paste the full redirect URL
   from your browser's address bar
5. Exchanges the authorization code for access and refresh tokens
6. Saves tokens to the effective `tokens.json` path (mode `0600`)

If the browser does not open automatically, the full auth URL is printed to
stdout — copy and paste it manually.

Tokens auto-refresh on subsequent commands. You should only need to run `auth`
once, unless `tokens.json` is deleted or the refresh token expires.

**Requires:** `SPOTIFY_CLIENT_ID`, `SPOTIFY_CLIENT_SECRET`, `SPOTIFY_REDIRECT_URI` in `.env` or environment.

---

## collect

```bash
./music-garden collect
```

Fetches the last 50 recently-played tracks from the Spotify API and merges
them into the weekly shard file for the current ISO week under the effective
plays directory.

**Behaviour:**
1. Calls `GET /me/player/recently-played?limit=50`
2. Filters out podcast episodes (items with no `track` key)
3. On first run after upgrade: migrates `data/plays.json` → sharded layout and renames the legacy file to `data/plays.json.bak`
4. Routes each new play to its ISO week file (`data/plays/YYYY/YYYY-WNN.json`), merging with the existing file
5. Deduplicates by `played_at` — existing plays are never duplicated
6. If `MUSIC_AUTO_DAILY_ON_COLLECT_SPOTIFY=1`, regenerates today's daily note
   (`spotify-YYYY-MM-DD.md`) so it stays up to date as new plays arrive

**Output:** `{playsDir}/YYYY/YYYY-WNN.json` (e.g. `data/plays/2026/2026-W11.json`)

Since Spotify only returns the last 50 plays, running `collect` 5× daily
ensures no plays are lost to the 50-track API cap.

---

## weekly

```bash
./music-garden weekly [--date YYYY-MM-DD]
```

Generates a weekly markdown note for the ISO week (Mon–Sun) containing the
given date (default: the current week).

**Flags:**

| Flag | Default | Description |
|------|---------|-------------|
| `--date` | today | Any date within the target week |

**What it does:**
1. Determines the ISO week (Monday 00:00 → Sunday 23:59 local time)
2. Filters the effective plays file for plays that fall within the week
3. Creates artist stubs for new artists (see below)
4. Writes the weekly note (always overwrites if it already exists)

**Output:** `{vault}/music/listening/spotify-YYYY-Www.md`

**Weekly note sections:**
- YAML frontmatter (`type: note`, `tags: [music, weekly-music]`, `created`, `week`)
- Stats block: play count, unique tracks/artists/albums, total listening time
- Repeated Tracks (≥2 plays in the week)
- Albums This Week (sorted by play count)
- Artists in Rotation (wikilinks, sorted alphabetically)
- New Artists (first appearance — no stub existed before this run)
- Notes (empty section)

**Artist stubs** — created at `{vault}/music/artists/{Name}.md` for every
artist in the week's plays. Never overwrites an existing stub. Each stub
includes frontmatter (`type: resource`, `tags: [music/artist]`, `spotify_url`,
`genres`) and a dataview query that lists all weekly notes linking to the artist.

---

## daily

```bash
./music-garden daily [--date YYYY-MM-DD]
```

Generates a daily markdown note for the given calendar date (default: today).

**Flags:**

| Flag | Default | Description |
|------|---------|-------------|
| `--date` | today | Date in `YYYY-MM-DD` (interpreted in local timezone) |

**Behaviour:**
1. Loads the effective plays file
2. Filters plays for the local calendar day
3. Creates missing artist stubs for artists heard that day
4. If no plays exist for that day, exits without writing a file
5. If a note already exists, skips (never overwrites)
6. Otherwise writes the daily note

**Output:** `{vault}/music/listening/spotify-YYYY-MM-DD.md`

**Daily note sections:**
- YAML frontmatter (`type: note`, `tags: [music, daily-music]`, `created`, `date`)
- Stats block: play count, unique tracks/artists/albums, total listening time
- Play Log with local times, track, artist wikilink, album
- Songs Played (all song+artist+album combinations with play counts)
- Artists Played (all artists with play counts)
- Albums Played (all album+artist combinations with play counts)
- Notes (empty section)

**Artist stubs:** `daily` also creates missing artist stubs at
`{vault}/music/artists/{Name}.md` for artists heard on that day.

---

## catch-up

```bash
./music-garden catch-up [--weeks N]
```

Scans the vault's listening directory for missing weekly and daily notes and
generates only what is missing. Existing notes are never overwritten.

**Flags:**

| Flag | Default | Description |
|------|---------|-------------|
| `--weeks` | 8 | Number of weeks back to scan |

**Behaviour:**
1. Checks for `spotify-YYYY-Www.md` in `{vault}/music/listening/` for each
   of the last N weeks
2. Generates missing weekly notes in chronological order (oldest first)
3. Loads the effective plays file once, then checks the last `N*7` days for missing
   `spotify-YYYY-MM-DD.md` files
4. Generates missing daily notes (skips days with no plays)

This is the preferred command for the scheduled Sunday run — it fills any
gaps from missed `collect` windows without overwriting notes you have already
edited.

---

## persona

```bash
./music-garden persona
```

Regenerates the Music Taste context pack at
`{vault}/01-ai-brain/context-packs/Music Taste.md` (always overwrites).

**What it fetches:**
- Top 50 artists for `short_term` (~4 weeks), `medium_term` (~6 months), `long_term` (all time)
- This week's plays from the effective plays file for the Recent Rotation section

**Context pack sections:**
- Current Top Artists (last ~4 weeks)
- Top Artists (last ~6 months)
- All-Time Top Artists
- Top Genres (derived from short_term artist genres, deduplicated, up to 15)
- Recent Rotation (unique artists heard this week, sorted)
- Notes (empty)

Intended to be read by AI assistants when creating playlists, recommending
music, or discussing musical taste.

---

## playlists

```bash
./music-garden playlists            # create/update playlists, count Shazams, save
./music-garden playlists --dry-run  # print what would change; saves nothing
./music-garden playlists --update-descriptions --only 2026-W48  # rewrite one playlist's description
./music-garden playlists --update-descriptions                  # rewrite every outdated description
```

Keeps one public Spotify playlist per **finished** ISO week (UTC) of plays and
records them in `data/playlists.json` (beside `data/plays/`, or
`MUSIC_PLAYLISTS_PATH`).

- Each playlist holds every track played that week, once, most played first;
  ties go to the track first played earliest. Name: `Benstraw's Week of Nov 16, 2026`.
  Description: `Every song I played on Spotify Nov 16–22, 2026, most played
  first. Benstraw’s Music Brain`.
- **No slashes or straight apostrophes in descriptions.** Spotify stores
  descriptions HTML-escaped, and some share previews show `/` as `&#x2F;` and
  `'` as `&#x27;`. Use the curly apostrophe (’). Names aren't escaped.
- Changing the wording only affects new playlists. `--update-descriptions`
  rewrites existing ones whose stored `description` differs (`--only` limits
  it to one week). It changes public playlists, so it never runs on a
  schedule: run it by hand, or from **Actions → Collect Spotify → Run
  workflow** with `update_descriptions` (and optionally `only_week`).
- A week that already has a playlist is skipped, unless its track count has
  changed (plays arrived late): then its items are replaced. Running it twice
  changes nothing.
- The week in progress never gets a playlist.
- It also reads the Shazam playlist (`MUSIC_SHAZAM_PLAYLIST_ID`, default
  `0MhebOaHBnLgtXQJnAk2Yz`) and stores, per week, how many songs were added to
  it (`shazam_added`). Shazam songs are not added to the weekly playlists.
- It also writes the Shazam playlist's full track list to `data/shazam.json`
  (beside `playlists.json`), most recently added first. Each track has
  `added_at`, `id`, `name`, `url`, `artists` (`id`, `name`), `album` and
  `images` (album art, Spotify's 640/300/64 sizes). benstrawbridge.com uses
  it for the Shazam section on `/listening/` and the full Shazam page.
- The file is saved even after an error, so a playlist that was created is
  never created again.

```json
{
  "shazam": { "id": "0MhebOaHBnLgtXQJnAk2Yz", "url": "https://open.spotify.com/playlist/0MhebOaHBnLgtXQJnAk2Yz" },
  "weeks": {
    "2026-W47": { "id": "…", "url": "https://open.spotify.com/playlist/…", "name": "Benstraw's Week of Nov 16, 2026",
                  "tracks": 187, "shazam_added": 3, "created_at": "2026-12-01T01:02:03Z" }
  }
}
```

Uses the Web API paths in force since Spotify's February 2026 Development Mode
changes: `POST /me/playlists`, `PUT`/`POST /playlists/{id}/items` (100 per
request) and `GET /playlists/{id}/items`. Needs the `playlist-read-private`,
`playlist-modify-public` and `playlist-modify-private` scopes, which `auth`
requests; a token made before 2026-12 lacks them, so re-run `auth`.

benstrawbridge.com copies `data/playlists.json` on its Monday sync to build
`/listening/playlists/` and the "Listen on Spotify" button on each weekly page.

**Requires:** `SPOTIFY_CLIENT_ID`, `SPOTIFY_CLIENT_SECRET`, tokens with the scopes above.

---

## genre-backfill

```bash
./music-garden genre-backfill
```

Backfills `data/genres.json` from existing play history.

**Behaviour:**
1. Loads all effective play shards
2. Loads the effective genre cache
3. Finds artist IDs present in play history but missing from the cache
4. Fetches artist details from Spotify in batches of 50
5. Writes genres and artist images into `data/genres.json`
6. Updates existing artist stubs in the vault with any newly cached genres

Use this after importing historical plays or if `collect` ran before the genre cache existed.

---

## image-backfill

```bash
./music-garden image-backfill
```

Fetches Spotify artist profile images for cached artists that currently have no
`images` entry in `data/genres.json`.

**Behaviour:**
1. Loads the effective genre cache
2. Finds cached artist IDs whose `images` array is missing or empty
3. Fetches artist details from Spotify in batches of 50
4. Updates only the `images` field for those cache entries

This command is metadata-only: it updates `data/genres.json` but does not modify
weekly notes, daily notes, or artist stubs.

---

## setlist

```bash
./music-garden setlist <artist> [--date YYYY-MM-DD]
```

Looks up a setlist on setlist.fm and prints it to stdout. No vault files are written.

**Flags:**

| Flag | Default | Description |
|------|---------|-------------|
| `--date` | today | Date of the concert in YYYY-MM-DD format |

**Requires:** `SETLISTFM_API_KEY` in `.env`.
Get a key at [setlist.fm/settings/apps](https://www.setlist.fm/settings/apps).

**Output format:**

```
Artist Name — Venue Name — City, ST
2026-02-21

Set 1:
1. Song Title
2. Song Title
...

Encore:
1. Song Title

Setlist.fm: https://www.setlist.fm/setlist/...
```

**Concert note workflow:**
1. During or after a show, open the Templater template `Concert Note` in Obsidian — it prompts for artist and venue, then renames the file to `YYYY-MM-DD - Artist - Venue.md` and places it in `music/concerts/`
2. Run `music-garden setlist "<Artist>" --date YYYY-MM-DD`, copy the output, and paste it into the Set List section of the note
3. The artist stub's Concerts Dataview block will automatically pick up the new note via the `music/live-artist/<Artist Name>` tag

---

## doctor

```bash
./music-garden doctor
```

Prints effective runtime configuration and diagnostics in one place:

1. Working directory and executable path
2. Effective `.env`, `tokens.json`, `data/plays/` (plays dir), `data/plays.json` (legacy, if present), templates, vault/listening paths
3. Effective `data/genres.json` path and any data-path overrides
4. State-dir fallback warnings
5. Launchd labels and expected log paths
6. Best-effort loaded/not-loaded launchd job status

Exit code is `0` when no issues are found and nonzero when warnings/errors are detected.
