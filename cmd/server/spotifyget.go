package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
)

var errNoToken = errors.New("no valid token available")

func spotifyAlbumURL(id string) string {
	return "https://api.spotify.com/v1/albums/" + id
}

// spotifyGet GETs a Spotify API URL with the server token. Successful album
// responses are served from albumCache while they are fresh, so opening an
// album, battling it and rendering its image share one request. The caller
// handles error statuses.
func spotifyGet(ctx context.Context, apiURL string) (status int, body []byte, err error) {
	cacheable := isSpotifyAlbumURL(apiURL)
	if cacheable {
		if body, ok := albumCache.get(apiURL); ok {
			return http.StatusOK, body, nil
		}
	}
	token, err := getValidToken()
	if err != nil {
		return 0, nil, errNoToken
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if cacheable {
		albumCache.countRequest()
	} else {
		otherSpotifyRequests.Add(1)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err = io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return 0, nil, err
	}
	if cacheable && resp.StatusCode == http.StatusOK && json.Valid(body) {
		albumCache.put(apiURL, body)
	}
	return resp.StatusCode, body, nil
}

// isSpotifyAlbumURL reports whether raw is an album or a page of its tracks.
// Only these are cached: they are the same for every visitor.
func isSpotifyAlbumURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && isSpotifyAPIURL(raw) && strings.HasPrefix(u.EscapedPath(), "/v1/albums/")
}
