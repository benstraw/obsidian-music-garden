// Package playlists keeps one public Spotify playlist per finished ISO week of
// plays, and counts the songs added to the Shazam playlist each week.
//
// Its record is data/playlists.json, which benstrawbridge.com copies on its
// weekly sync to build /listening/playlists/.
package playlists

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"time"

	"github.com/benstraw/music-garden/internal/models"
	"github.com/benstraw/music-garden/internal/plays"
)

// DefaultShazamPlaylistID is Ben's "My Shazam Tracks" playlist.
const DefaultShazamPlaylistID = "0MhebOaHBnLgtXQJnAk2Yz"

// maxItemsPerRequest is Spotify's limit for adding or replacing playlist items.
const maxItemsPerRequest = 100

// Ref points at a Spotify playlist.
type Ref struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// Week is one ISO week's playlist and Shazam count. A week can have Shazams
// and no playlist (no plays that week), so the playlist fields are optional.
type Week struct {
	ID          string `json:"id,omitempty"`
	URL         string `json:"url,omitempty"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Tracks      int    `json:"tracks,omitempty"`
	ShazamAdded int    `json:"shazam_added"`
	CreatedAt   string `json:"created_at,omitempty"`
}

// File is the whole of data/playlists.json.
type File struct {
	Shazam *Ref             `json:"shazam,omitempty"`
	Weeks  map[string]*Week `json:"weeks"`
}

// Load reads path. A missing file gives an empty File, not an error.
func Load(path string) (*File, error) {
	f := &File{Weeks: map[string]*Week{}}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return f, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, f); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if f.Weeks == nil {
		f.Weeks = map[string]*Week{}
	}
	return f, nil
}

// Save writes f to path as indented JSON (map keys come out sorted).
func Save(path string, f *File) error {
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// OrderedTrackURIs returns one spotify:track URI per track played, most
// played first; ties go to the track first played earliest in the week.
func OrderedTrackURIs(ps []models.Play) []string {
	type stat struct {
		id    string
		count int
		first string
	}
	stats := map[string]*stat{}
	for _, p := range ps {
		if p.TrackID == "" {
			continue
		}
		s, ok := stats[p.TrackID]
		if !ok {
			s = &stat{id: p.TrackID, first: p.PlayedAt}
			stats[p.TrackID] = s
		}
		s.count++
		if p.PlayedAt < s.first {
			s.first = p.PlayedAt
		}
	}
	list := make([]*stat, 0, len(stats))
	for _, s := range stats {
		list = append(list, s)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].count != list[j].count {
			return list[i].count > list[j].count
		}
		if list[i].first != list[j].first {
			return list[i].first < list[j].first
		}
		return list[i].id < list[j].id
	})
	uris := make([]string, len(list))
	for i, s := range list {
		uris[i] = "spotify:track:" + s.id
	}
	return uris
}

var weekFileRe = regexp.MustCompile(`^(\d{4})-W(\d{2})\.json$`)

// FinishedWeeks lists the week keys of shards under playsDir that are before
// the ISO week containing now, oldest first.
func FinishedWeeks(playsDir string, now time.Time) ([]string, error) {
	current := plays.WeekKey(now)
	var weeks []string
	err := filepath.WalkDir(playsDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		m := weekFileRe.FindStringSubmatch(d.Name())
		if m == nil {
			return nil
		}
		key := m[1] + "-W" + m[2]
		if key < current {
			weeks = append(weeks, key)
		}
		return nil
	})
	if os.IsNotExist(err) {
		return nil, nil
	}
	sort.Strings(weeks)
	return weeks, err
}

// WeekStart returns the Monday (UTC) that starts an ISO week key like "2026-W47".
func WeekStart(key string) (time.Time, error) {
	if len(key) != 8 || key[4:6] != "-W" {
		return time.Time{}, fmt.Errorf("bad week key %q", key)
	}
	year, err1 := strconv.Atoi(key[:4])
	week, err2 := strconv.Atoi(key[6:])
	if err1 != nil || err2 != nil || week < 1 || week > 53 {
		return time.Time{}, fmt.Errorf("bad week key %q", key)
	}
	// January 4 is always in ISO week 1.
	jan4 := time.Date(year, time.January, 4, 0, 0, 0, 0, time.UTC)
	offset := (int(jan4.Weekday()) + 6) % 7 // days since Monday
	return jan4.AddDate(0, 0, -offset+(week-1)*7), nil
}

// NameAndDescription returns the playlist name and description for a week.
func NameAndDescription(key string) (string, string, error) {
	start, err := WeekStart(key)
	if err != nil {
		return "", "", err
	}
	end := start.AddDate(0, 0, 6)
	name := "Benstraw's Week of " + start.Format("Jan 2, 2006")
	var span string
	switch {
	case start.Year() != end.Year():
		span = start.Format("Jan 2, 2006") + "–" + end.Format("Jan 2, 2006")
	case start.Month() != end.Month():
		span = start.Format("Jan 2") + "–" + end.Format("Jan 2, 2006")
	default:
		span = start.Format("Jan 2") + "–" + end.Format("2, 2006")
	}
	// No slashes or straight apostrophes: Spotify stores descriptions
	// HTML-escaped, and some previews show "/" as "&#x2F;" and "'" as "&#x27;".
	// The curly apostrophe is not escaped.
	desc := fmt.Sprintf("Every song I played on Spotify %s, most played first. Benstraw\u2019s Music Brain", span)
	return name, desc, nil
}

// Action is what Sync does with one week's playlist.
type Action int

const (
	Skip Action = iota
	Create
	Replace
)

func (a Action) String() string {
	return [...]string{"skip", "create", "replace"}[a]
}

// Decide picks the action for a week given its record (nil if none) and its
// current number of tracks. Finished weeks rarely change; a different count
// means plays arrived late, so the items are replaced.
func Decide(w *Week, tracks int) Action {
	if tracks == 0 {
		return Skip
	}
	if w == nil || w.ID == "" {
		return Create
	}
	if w.Tracks != tracks {
		return Replace
	}
	return Skip
}

// CountByWeek buckets timestamps into ISO week keys (UTC).
func CountByWeek(times []time.Time) map[string]int {
	counts := map[string]int{}
	for _, t := range times {
		counts[plays.WeekKey(t)]++
	}
	return counts
}

// Artist is a track's artist.
type Artist struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// PlaylistItem is one track in a playlist, with when it was added.
type PlaylistItem struct {
	AddedAt string               `json:"added_at"`
	ID      string               `json:"id"`
	Name    string               `json:"name"`
	URL     string               `json:"url"`
	Artists []Artist             `json:"artists"`
	Album   string               `json:"album"`
	Images  []models.ArtistImage `json:"images"`
}

// ShazamFile is the whole of data/shazam.json: every track on the Shazam
// playlist, most recently added first.
type ShazamFile struct {
	Playlist Ref            `json:"playlist"`
	Tracks   []PlaylistItem `json:"tracks"`
}

// SaveShazam writes s to path as indented JSON.
func SaveShazam(path string, s *ShazamFile) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// API is the slice of the Spotify Web API that Sync needs.
type API interface {
	CreatePlaylist(name, description string) (Ref, error)
	ReplaceItems(playlistID string, uris []string) error
	AddItems(playlistID string, uris []string) error
	PlaylistItems(playlistID string) ([]PlaylistItem, error)
	UpdateDescription(playlistID, description string) error
}

// SetItems makes a playlist hold exactly uris, 100 at a time: the first batch
// replaces whatever is there, the rest are appended.
func SetItems(api API, playlistID string, uris []string) error {
	for i := 0; i < len(uris); i += maxItemsPerRequest {
		end := i + maxItemsPerRequest
		if end > len(uris) {
			end = len(uris)
		}
		var err error
		if i == 0 {
			err = api.ReplaceItems(playlistID, uris[i:end])
		} else {
			err = api.AddItems(playlistID, uris[i:end])
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Options controls Sync.
type Options struct {
	PlaysDir         string
	ShazamPlaylistID string
	Now              time.Time
	DryRun           bool
	// UpdateDescriptions rewrites the description of existing playlists whose
	// stored description differs from the current wording. Off by default:
	// it changes public playlists, so it runs only when asked. Only limits
	// it to one week key when set.
	UpdateDescriptions bool
	Only               string
	Log                func(format string, args ...any)
}

// Sync brings f up to date: a playlist for every finished week with plays,
// and Shazam counts for every week. It changes f in place; the caller saves
// it, even after an error, so playlists already created are not made twice.
// It also returns the Shazam playlist's tracks (nil when not read).
func Sync(api API, f *File, opt Options) (*ShazamFile, error) {
	logf := opt.Log
	if logf == nil {
		logf = func(string, ...any) {}
	}

	weeks, err := FinishedWeeks(opt.PlaysDir, opt.Now)
	if err != nil {
		return nil, fmt.Errorf("list weeks: %w", err)
	}
	for _, key := range weeks {
		start, err := WeekStart(key)
		if err != nil {
			return nil, err
		}
		ps, err := plays.LoadShardedRange(opt.PlaysDir, start, start)
		if err != nil {
			return nil, err
		}
		uris := OrderedTrackURIs(ps)
		w := f.Weeks[key]
		action := Decide(w, len(uris))
		if action == Skip {
			continue
		}
		logf("%s: %s playlist (%d tracks)\n", key, action, len(uris))
		if opt.DryRun {
			continue
		}
		if w == nil {
			w = &Week{}
			f.Weeks[key] = w
		}
		if action == Create {
			name, desc, err := NameAndDescription(key)
			if err != nil {
				return nil, err
			}
			ref, err := api.CreatePlaylist(name, desc)
			if err != nil {
				return nil, fmt.Errorf("%s: create playlist: %w", key, err)
			}
			w.ID, w.URL, w.Name, w.Description = ref.ID, ref.URL, name, desc
			w.CreatedAt = opt.Now.UTC().Format(time.RFC3339)
		}
		if err := SetItems(api, w.ID, uris); err != nil {
			return nil, fmt.Errorf("%s: set items: %w", key, err)
		}
		w.Tracks = len(uris)
	}

	if opt.UpdateDescriptions {
		for _, key := range weeks {
			w := f.Weeks[key]
			if w == nil || w.ID == "" || (opt.Only != "" && key != opt.Only) {
				continue
			}
			_, desc, err := NameAndDescription(key)
			if err != nil {
				return nil, err
			}
			if w.Description == desc {
				continue
			}
			logf("%s: update description\n", key)
			if opt.DryRun {
				continue
			}
			if err := api.UpdateDescription(w.ID, desc); err != nil {
				return nil, fmt.Errorf("%s: update description: %w", key, err)
			}
			w.Description = desc
		}
	}

	if opt.ShazamPlaylistID == "" {
		return nil, nil
	}
	items, err := api.PlaylistItems(opt.ShazamPlaylistID)
	if err != nil {
		return nil, fmt.Errorf("read Shazam playlist: %w", err)
	}
	ref := Ref{ID: opt.ShazamPlaylistID, URL: "https://open.spotify.com/playlist/" + opt.ShazamPlaylistID}
	f.Shazam = &ref
	var added []time.Time
	for _, it := range items {
		if t, err := time.Parse(time.RFC3339, it.AddedAt); err == nil {
			added = append(added, t)
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].AddedAt > items[j].AddedAt })
	counts := CountByWeek(added)
	for _, w := range f.Weeks {
		w.ShazamAdded = 0
	}
	for key, n := range counts {
		w := f.Weeks[key]
		if w == nil {
			w = &Week{}
			f.Weeks[key] = w
		}
		w.ShazamAdded = n
	}
	return &ShazamFile{Playlist: ref, Tracks: items}, nil
}
