package main

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

type lookupError struct {
	provider string
	reason   string
	delay    time.Duration
}

func (e *lookupError) Error() string {
	message := e.message()
	if e.delay <= 0 {
		return message
	}
	seconds := max(int64(1), int64((e.delay+time.Second-1)/time.Second))
	return fmt.Sprintf("%s Retry in at least %ds. agent(retry_later:%d)", message, seconds, seconds)
}

func (e *lookupError) message() string {
	switch e.reason {
	case "lookup_in_flight":
		return "Another request is already checking this artist’s identity."
	case "local_rate_limit":
		return fmt.Sprintf("The plugin is spacing out requests to %s. The next request slot is busy.", e.provider)
	case "provider_throttled":
		return fmt.Sprintf("%s asked the plugin to slow down.", e.provider)
	case "provider_unavailable":
		return fmt.Sprintf("%s is temporarily unavailable.", e.provider)
	case "cooldown":
		return fmt.Sprintf("The plugin is waiting before contacting %s again.", e.provider)
	case "network":
		return fmt.Sprintf("The plugin could not complete its request to %s.", e.provider)
	case "invalid_response":
		return fmt.Sprintf("%s returned a response the plugin could not use.", e.provider)
	case "invalid_redirect":
		return "The plugin could not follow the MusicBrainz artist redirect."
	case "local_storage":
		return fmt.Sprintf("The plugin could not access its local storage for the %s lookup.", e.provider)
	case "unexpected_status":
		return fmt.Sprintf("%s returned an unexpected HTTP status.", e.provider)
	case "authorization":
		return "Genius denied access. Check the client access token in the plugin settings."
	case "rejected_request":
		return fmt.Sprintf("%s rejected the lookup request.", e.provider)
	default:
		return fmt.Sprintf("The plugin could not complete the %s lookup.", e.provider)
	}
}

func lookupMessage(err error) string {
	var failure *lookupError
	if errors.As(err, &failure) {
		return failure.message()
	}
	return "The lookup failed."
}

func lookupOutcome(err error) string {
	if err == nil {
		return "ok"
	}
	var failure *lookupError
	if errors.As(err, &failure) {
		return failure.reason
	}
	return "failed"
}

func permanentFailure(err error) bool {
	var failure *lookupError
	return errors.As(err, &failure) && failure.delay <= 0
}

func (a *agent) forArtist(mbid, field string) *agent {
	call := *a
	call.mbid = normalizedMBID(mbid)
	call.field = field
	config := ""
	if a.config != nil && a.log != nil {
		config, _ = a.config("diagnostics")
	}
	call.diagnostics = strings.EqualFold(config, "true")
	return &call
}

func (a *agent) trace(format string, values ...any) {
	if a.diagnostics {
		a.log(fmt.Sprintf("deezer-mbid mbid=%q field=%s ", a.mbid, a.field) + fmt.Sprintf(format, values...))
	}
}

func (a *agent) cacheTrace(key, outcome string) {
	if !a.diagnostics {
		return
	}
	category, rest, _ := strings.Cut(key, ":")
	detail, _, _ := strings.Cut(rest, ":")
	label := "lookup result"
	switch category {
	case "mb":
		label = "MusicBrainz artist lookup"
		if detail == "recording-videos" {
			label = "MusicBrainz recording links"
		}
	case "wikidata":
		label = "Wikidata artist lookup"
	case "pictures":
		label = "Deezer portraits"
	case "top":
		label = "Deezer top tracks"
	case "bio":
		label = "Wikipedia biography"
	case "commons":
		label = "Wikimedia Commons lookup"
	case "youtube":
		label = "YouTube channel videos"
	case "genius":
		label = "Genius artist profile"
		switch detail {
		case "search-credits":
			label = "Genius song search"
		case "song-credit":
			label = "Genius song credits"
		case "recording-match", "channel-match":
			label = "Genius video match"
		}
	}
	switch outcome {
	case "hit":
		a.trace("Used cached %s.", label)
	case "miss":
		a.trace("No current cache entry for %s.", label)
	case "hit_after_reservation":
		a.trace("Used %s cached by another request.", label)
	case "previous_valid_result":
		a.trace("Used a previous verified result for %s after a temporary failure.", label)
	}
}
