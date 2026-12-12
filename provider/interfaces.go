package provider

import (
	"github.com/cliamp/provider-telegram/playlist"
)

// Closer is implemented by providers that hold resources (sessions,
// connections) that should be released on shutdown.
type Closer interface {
	Close()
}

// TrackPager is implemented by providers that can return a playlist's tracks
// one page at a time so the UI can populate the queue progressively. Pages are
// requested sequentially: the caller feeds each returned next back in until it
// is 0. Unlike the Tracks path, paged results are not run through PLS/M3U
// wrapper resolution and skip the ResumeTarget probe, so only implement this
// for providers returning direct, already-resolved track URIs.
type TrackPager interface {
	TracksPage(playlistID string, offset int) (tracks []playlist.Track, next int, err error)
}

// CodeAuthenticator is implemented by providers whose sign-in asks for a
// one-time code instead of a browser flow. The provider pane collects the
// code the Prompt describes and hands it to Authenticate, so the terminal is
// never taken over mid-session.
type CodeAuthenticator interface {
	// Prompt returns the copy shown above the code input.
	Prompt() string
	// Authenticate completes the sign-in with the code the user typed.
	Authenticate(code string) error
}
