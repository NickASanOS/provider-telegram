// The host owns the configuration, credentials and playback engine.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/cliamp/provider-telegram/config"
	"github.com/cliamp/provider-telegram/playlist"
	"github.com/cliamp/provider-telegram/provider"
	cliamp "github.com/cliamp/provider-telegram/sdk"
	"runtime"
)

type settings map[string]string

func (c settings) number(name string, fallback int) int {
	n, err := strconv.Atoi(c[name])
	if err != nil {
		return fallback
	}
	return n
}
func (c settings) list(name string) []string {
	var out []string
	for v := range strings.SplitSeq(c[name], ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}
func (c settings) require(keys ...string) error {
	for _, k := range keys {
		if c[k] == "" {
			return fmt.Errorf("missing %s. Run `cliamp plugins setup telegram`", k)
		}
	}
	return nil
}

func connect() (playlist.Provider, error) {
	c := settings{}
	if err := cliamp.Call("config", nil, &c); err != nil {
		return nil, err
	}
	if c == nil {
		c = settings{}
	}
	for _, k := range []string{"api_hash", "password"} {
		var v string
		if err := cliamp.Call("credentials.get", map[string]string{"key": k}, &v); err != nil {
			return nil, err
		}
		if v != "" {
			c[k] = v
		}
	}
	if err := c.require("api_id", "api_hash", "phone"); err != nil {
		return nil, err
	}
	if c.number("api_id", 0) < 1 {
		return nil, errors.New("invalid api_id")
	}
	chat := c.list("chats")
	var saved []string
	if err := cliamp.Call("store.get", map[string]string{"key": "chats"}, &saved); err == nil && saved != nil {
		chat = saved
	}
	return NewFromConfig(config.TelegramConfig{AppID: c.number("api_id", 0), AppHash: c["api_hash"], Phone: c["phone"], Password: c["password"], Chats: chat}), nil
}

func main() {}

var service playlist.Provider

func init() { cliamp.Handle = handle }

// Track metadata travels with the stable ID through the queue, history and favorites.
func rows(tracks []playlist.Track, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(tracks))
	for _, t := range tracks {
		path, id := t.Path, ""
		if strings.HasPrefix(path, uriPrefix) {
			id = strings.TrimPrefix(path, uriPrefix)
			path = ""
		}
		out = append(out, map[string]any{
			"title": t.Title, "artist": t.Artist, "album": t.Album, "genre": t.Genre,
			"year": t.Year, "track_number": t.TrackNumber, "duration": t.DurationSecs,
			"album_art_url": t.AlbumArtURL, "id": id, "path": path, "meta": t.ProviderMeta,
			"unplayable": t.Unplayable, "restricted": t.Restricted, "rating": t.UserRating, "favorite": t.Bookmark, "live": t.Realtime,
		})
	}
	return out, nil
}

func handle(method string, data json.RawMessage) (result any, err error) {
	defer func() {
		if errors.Is(err, playlist.ErrNeedsAuth) {
			err = errors.New("auth_required")
		}
	}()
	if method == "command.check" {
		return "telegram", nil
	}
	if method == "app.quit" {
		if v, ok := service.(provider.Closer); ok {
			v.Close()
		}
		return nil, nil
	}
	if service == nil {
		service, err = connect()
		if err != nil {
			return nil, err
		}
	}
	var a struct {
		IDs                                       []string
		ID, Name, Query, Sort, View, Stream, Code string
		Limit, Offset, Rating                     int
		Track                                     playlist.Track
		Tracks                                    []playlist.Track
		Favorite, Seekable                        bool
		Position, Elapsed, Duration               float64
	}
	if err := json.Unmarshal(data, &a); err != nil {
		return nil, err
	}
	p := service
	switch method {
	case "provider.playlists":
		return p.Playlists()
	case "provider.dialogs":
		return p.(*Provider).Dialogs()
	case "provider.chats":
		return p.(*Provider).Chats(), nil
	case "provider.set_chats":
		return true, p.(*Provider).SetChats(a.IDs)
	case "provider.tracks":
		return rows(p.Tracks(a.ID))
	case "provider.page":
		tracks, next, err := p.(provider.TrackPager).TracksPage(a.ID, a.Offset)
		if err != nil {
			return nil, err
		}
		items, err := rows(tracks, nil)
		return map[string]any{"tracks": items, "next": next}, err
	case "provider.authenticate":
		return true, p.(*Provider).Authenticate(a.Code)
	case "provider.refresh":
		p.(playlist.Refresher).Refresh()
		return true, nil
	case "provider.resolve":
		return p.(*Provider).openAudio(a.ID)
	case "provider.read":
		return p.(*Provider).readAudio(a.Stream, a.Offset, a.Limit)
	case "provider.close":
		closeStream(a.Stream)
		return nil, nil
	case "timer":
		runtime.Gosched()
		return true, nil
	}
	return nil, fmt.Errorf("unsupported method %q", method)
}
