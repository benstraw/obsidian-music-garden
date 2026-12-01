package playlists

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/benstraw/music-garden/internal/client"
)

// SpotifyAPI implements API with the Web API paths in force since the
// February 2026 Development Mode changes: POST /me/playlists and
// /playlists/{id}/items (the old /users/{id}/playlists and /tracks paths are gone).
type SpotifyAPI struct {
	C *client.Client
}

func (s SpotifyAPI) CreatePlaylist(name, description string) (Ref, error) {
	body, _ := json.Marshal(map[string]any{
		"name":        name,
		"description": description,
		"public":      true,
	})
	resp, err := s.C.Send(http.MethodPost, "/me/playlists", body)
	if err != nil {
		return Ref{}, err
	}
	var out struct {
		ID           string `json:"id"`
		ExternalURLs struct {
			Spotify string `json:"spotify"`
		} `json:"external_urls"`
	}
	if err := json.Unmarshal(resp, &out); err != nil {
		return Ref{}, fmt.Errorf("decode created playlist: %w", err)
	}
	if out.ID == "" {
		return Ref{}, fmt.Errorf("created playlist has no id")
	}
	u := out.ExternalURLs.Spotify
	if u == "" {
		u = "https://open.spotify.com/playlist/" + out.ID
	}
	return Ref{ID: out.ID, URL: u}, nil
}

func (s SpotifyAPI) ReplaceItems(playlistID string, uris []string) error {
	body, _ := json.Marshal(map[string]any{"uris": uris})
	_, err := s.C.Send(http.MethodPut, "/playlists/"+playlistID+"/items", body)
	return err
}

func (s SpotifyAPI) AddItems(playlistID string, uris []string) error {
	body, _ := json.Marshal(map[string]any{"uris": uris})
	_, err := s.C.Send(http.MethodPost, "/playlists/"+playlistID+"/items", body)
	return err
}

// PlaylistAddedAt pages through a playlist the user owns and returns when
// each item was added.
func (s SpotifyAPI) PlaylistAddedAt(playlistID string) ([]time.Time, error) {
	var times []time.Time
	const limit = 50
	for offset := 0; ; offset += limit {
		params := url.Values{}
		params.Set("limit", strconv.Itoa(limit))
		params.Set("offset", strconv.Itoa(offset))
		params.Set("fields", "items(added_at),total")
		resp, err := s.C.Get("/playlists/"+playlistID+"/items", params)
		if err != nil {
			return nil, err
		}
		var page struct {
			Items []struct {
				AddedAt string `json:"added_at"`
			} `json:"items"`
			Total int `json:"total"`
		}
		if err := json.Unmarshal(resp, &page); err != nil {
			return nil, fmt.Errorf("decode playlist items: %w", err)
		}
		for _, it := range page.Items {
			if strings.TrimSpace(it.AddedAt) == "" {
				continue
			}
			t, err := time.Parse(time.RFC3339, it.AddedAt)
			if err != nil {
				continue
			}
			times = append(times, t)
		}
		if len(page.Items) < limit || offset+limit >= page.Total {
			return times, nil
		}
	}
}
