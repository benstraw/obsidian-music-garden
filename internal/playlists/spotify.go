package playlists

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/benstraw/music-garden/internal/client"
	"github.com/benstraw/music-garden/internal/models"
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

// UpdateDescription changes a playlist's description (PUT /playlists/{id}).
func (s SpotifyAPI) UpdateDescription(playlistID, description string) error {
	body, _ := json.Marshal(map[string]any{"description": description})
	_, err := s.C.Send(http.MethodPut, "/playlists/"+playlistID, body)
	return err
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

// PlaylistItems pages through a playlist the user owns and returns its
// tracks with when each was added. Since February 2026 each entry's object is
// `item`; `track` is a deprecated alias, used only as a fallback.
func (s SpotifyAPI) PlaylistItems(playlistID string) ([]PlaylistItem, error) {
	type apiTrack struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		Type         string `json:"type"`
		ExternalURLs struct {
			Spotify string `json:"spotify"`
		} `json:"external_urls"`
		Artists []Artist `json:"artists"`
		Album   struct {
			Name   string               `json:"name"`
			Images []models.ArtistImage `json:"images"`
		} `json:"album"`
	}
	var out []PlaylistItem
	const limit = 50
	for offset := 0; ; offset += limit {
		params := url.Values{}
		params.Set("limit", strconv.Itoa(limit))
		params.Set("offset", strconv.Itoa(offset))
		resp, err := s.C.Get("/playlists/"+playlistID+"/items", params)
		if err != nil {
			return nil, err
		}
		var page struct {
			Items []struct {
				AddedAt string    `json:"added_at"`
				Item    *apiTrack `json:"item"`
				Track   *apiTrack `json:"track"`
			} `json:"items"`
			Total int `json:"total"`
		}
		if err := json.Unmarshal(resp, &page); err != nil {
			return nil, fmt.Errorf("decode playlist items: %w", err)
		}
		for _, it := range page.Items {
			tr := it.Item
			if tr == nil {
				tr = it.Track
			}
			if tr == nil || tr.ID == "" || strings.TrimSpace(it.AddedAt) == "" {
				continue // removed or local track
			}
			if tr.Type != "" && tr.Type != "track" {
				continue
			}
			u := tr.ExternalURLs.Spotify
			if u == "" {
				u = "https://open.spotify.com/track/" + tr.ID
			}
			out = append(out, PlaylistItem{
				AddedAt: it.AddedAt,
				ID:      tr.ID,
				Name:    tr.Name,
				URL:     u,
				Artists: tr.Artists,
				Album:   tr.Album.Name,
				Images:  tr.Album.Images,
			})
		}
		if len(page.Items) < limit || offset+limit >= page.Total {
			return out, nil
		}
	}
}
