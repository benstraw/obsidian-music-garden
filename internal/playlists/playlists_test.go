package playlists

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/benstraw/music-garden/internal/models"
)

func TestOrderedTrackURIs_mostPlayedFirstThenEarliest(t *testing.T) {
	ps := []models.Play{
		{TrackID: "b", PlayedAt: "2026-11-17T10:00:00Z"},
		{TrackID: "a", PlayedAt: "2026-11-18T10:00:00Z"},
		{TrackID: "a", PlayedAt: "2026-11-19T10:00:00Z"},
		{TrackID: "c", PlayedAt: "2026-11-16T10:00:00Z"},
		{TrackID: "", PlayedAt: "2026-11-16T09:00:00Z"},
	}
	got := OrderedTrackURIs(ps)
	want := []string{"spotify:track:a", "spotify:track:c", "spotify:track:b"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestWeekStart(t *testing.T) {
	cases := map[string]string{
		"2026-W47": "2026-11-16",
		"2026-W01": "2025-12-29",
		"2027-W01": "2027-01-04",
		"2026-W53": "2026-12-28",
	}
	for key, want := range cases {
		got, err := WeekStart(key)
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if got.Format("2006-01-02") != want {
			t.Errorf("%s: got %s, want %s", key, got.Format("2006-01-02"), want)
		}
	}
	if _, err := WeekStart("2026-47"); err == nil {
		t.Error("expected error for bad key")
	}
}

func TestNameAndDescription(t *testing.T) {
	name, desc, err := NameAndDescription("2026-W47")
	if err != nil {
		t.Fatal(err)
	}
	if name != "Benstraw's Week of Nov 16, 2026" {
		t.Errorf("name = %q", name)
	}
	want := "Every song I played on Spotify Nov 16–22, 2026, most played first. Benstraw\u2019s Music Brain"
	if desc != want {
		t.Errorf("desc = %q", desc)
	}
	if strings.ContainsAny(desc, "/'<>&\"") {
		t.Errorf("desc has a character Spotify escapes: %q", desc)
	}
	_, desc, _ = NameAndDescription("2026-W53")
	if want := "Every song I played on Spotify Dec 28, 2026–Jan 3, 2027, most played first. Benstraw\u2019s Music Brain"; desc != want {
		t.Errorf("year-spanning desc = %q", desc)
	}
}

func TestDecide(t *testing.T) {
	if Decide(nil, 10) != Create {
		t.Error("no record should create")
	}
	if Decide(&Week{ShazamAdded: 2}, 10) != Create {
		t.Error("Shazam-only record should create")
	}
	if Decide(&Week{ID: "x", Tracks: 10}, 10) != Skip {
		t.Error("same count should skip")
	}
	if Decide(&Week{ID: "x", Tracks: 9}, 10) != Replace {
		t.Error("different count should replace")
	}
	if Decide(nil, 0) != Skip {
		t.Error("no tracks should skip")
	}
}

func TestCountByWeek(t *testing.T) {
	got := CountByWeek([]time.Time{
		time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 11, 22, 23, 59, 0, 0, time.UTC),
		time.Date(2026, 11, 23, 0, 0, 1, 0, time.UTC),
	})
	want := map[string]int{"2026-W47": 2, "2026-W48": 1}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

type fakeAPI struct {
	created  int
	replaced map[string][]string
	added    map[string][]string
	shazam   []PlaylistItem
	descs    map[string]string
}

func (f *fakeAPI) CreatePlaylist(name, desc string) (Ref, error) {
	f.created++
	id := fmt.Sprintf("pl%d", f.created)
	return Ref{ID: id, URL: "https://open.spotify.com/playlist/" + id}, nil
}
func (f *fakeAPI) ReplaceItems(id string, uris []string) error {
	f.replaced[id] = append([]string{}, uris...)
	return nil
}
func (f *fakeAPI) AddItems(id string, uris []string) error {
	f.added[id] = append(f.added[id], uris...)
	return nil
}
func (f *fakeAPI) UpdateDescription(id, d string) error {
	if f.descs == nil {
		f.descs = map[string]string{}
	}
	f.descs[id] = d
	return nil
}
func (f *fakeAPI) PlaylistItems(string) ([]PlaylistItem, error) { return f.shazam, nil }

func writeShard(t *testing.T, dir, key string, ps []models.Play) {
	t.Helper()
	p := filepath.Join(dir, key[:4], key+".json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(ps)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSync_createsFinishedWeeksOnceAndBatches(t *testing.T) {
	dir := t.TempDir()
	var big []models.Play
	for i := 0; i < 150; i++ {
		big = append(big, models.Play{TrackID: fmt.Sprintf("t%03d", i), PlayedAt: fmt.Sprintf("2026-11-17T10:%02d:%02dZ", i/60, i%60)})
	}
	writeShard(t, dir, "2026-W47", big)
	writeShard(t, dir, "2026-W48", []models.Play{{TrackID: "now", PlayedAt: "2026-11-24T10:00:00Z"}})

	api := &fakeAPI{replaced: map[string][]string{}, added: map[string][]string{},
		shazam: []PlaylistItem{{ID: "old", AddedAt: "2026-11-10T00:00:00Z"}, {ID: "new", AddedAt: "2026-11-18T00:00:00Z"}}}
	f := &File{Weeks: map[string]*Week{}}
	now := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC) // in W48, so W48 is not finished
	opt := Options{PlaysDir: dir, ShazamPlaylistID: "shz", Now: now}

	sh, err := Sync(api, f, opt)
	if err != nil {
		t.Fatal(err)
	}
	if sh == nil || len(sh.Tracks) != 2 || sh.Tracks[0].ID != "new" || sh.Playlist.ID != "shz" {
		t.Fatalf("shazam file = %+v", sh)
	}
	if api.created != 1 {
		t.Fatalf("created %d playlists, want 1", api.created)
	}
	w := f.Weeks["2026-W47"]
	if w == nil || w.ID != "pl1" || w.Tracks != 150 || w.ShazamAdded != 1 {
		t.Fatalf("W47 record = %+v", w)
	}
	if len(api.replaced["pl1"]) != 100 || len(api.added["pl1"]) != 50 {
		t.Errorf("batches: replaced %d, added %d", len(api.replaced["pl1"]), len(api.added["pl1"]))
	}
	if _, ok := f.Weeks["2026-W48"]; ok {
		t.Error("week in progress should not get a record")
	}
	if f.Weeks["2026-W46"] == nil || f.Weeks["2026-W46"].ShazamAdded != 1 || f.Weeks["2026-W46"].ID != "" {
		t.Errorf("Shazam-only week = %+v", f.Weeks["2026-W46"])
	}

	// Second run changes nothing.
	if _, err := Sync(api, f, opt); err != nil {
		t.Fatal(err)
	}
	if api.created != 1 {
		t.Errorf("second run created more playlists: %d", api.created)
	}
}

func TestLoadSaveRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "data", "playlists.json")
	f, err := Load(p)
	if err != nil || len(f.Weeks) != 0 {
		t.Fatalf("missing file: %v %+v", err, f)
	}
	f.Weeks["2026-W47"] = &Week{ID: "x", URL: "u", Tracks: 3, ShazamAdded: 1}
	if err := Save(p, f); err != nil {
		t.Fatal(err)
	}
	g, err := Load(p)
	if err != nil || g.Weeks["2026-W47"].Tracks != 3 {
		t.Fatalf("round trip: %v %+v", err, g)
	}
}

func TestSync_updateDescriptionsOnlyWhenAsked(t *testing.T) {
	dir := t.TempDir()
	writeShard(t, dir, "2026-W46", []models.Play{{TrackID: "a", PlayedAt: "2026-11-10T10:00:00Z"}})
	writeShard(t, dir, "2026-W47", []models.Play{{TrackID: "b", PlayedAt: "2026-11-17T10:00:00Z"}})
	f := &File{Weeks: map[string]*Week{
		"2026-W46": {ID: "p46", Tracks: 1},
		"2026-W47": {ID: "p47", Tracks: 1},
	}}
	api := &fakeAPI{replaced: map[string][]string{}, added: map[string][]string{}}
	opt := Options{PlaysDir: dir, Now: time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)}

	if _, err := Sync(api, f, opt); err != nil {
		t.Fatal(err)
	}
	if len(api.descs) != 0 {
		t.Fatalf("descriptions changed without the flag: %v", api.descs)
	}

	opt.UpdateDescriptions, opt.Only = true, "2026-W47"
	if _, err := Sync(api, f, opt); err != nil {
		t.Fatal(err)
	}
	if len(api.descs) != 1 || api.descs["p47"] == "" || f.Weeks["2026-W47"].Description == "" {
		t.Fatalf("--only update: %v", api.descs)
	}

	opt.Only = ""
	if _, err := Sync(api, f, opt); err != nil {
		t.Fatal(err)
	}
	if len(api.descs) != 2 {
		t.Fatalf("full update: %v", api.descs)
	}
	before := len(api.descs)
	api.descs = nil
	if _, err := Sync(api, f, opt); err != nil {
		t.Fatal(err)
	}
	if len(api.descs) != 0 || before != 2 {
		t.Errorf("second full update rewrote again: %v", api.descs)
	}
}
