package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
)

const (
	userAgent   = "deezer-mbid/0.3.5 ( https://github.com/szynszyling/navidrome-deezer-mbid )"
	day         = 24 * time.Hour
	negativeTTL = 2 * time.Hour
)

type service struct {
	name     string
	interval time.Duration
}

var (
	musicBrainz = service{"MusicBrainz", 1100 * time.Millisecond}
	deezer      = service{"Deezer", 200 * time.Millisecond}
	genius      = service{"Genius", time.Second}
	wikidata    = service{"Wikidata", 200 * time.Millisecond}
	wikipedia   = service{"Wikipedia", 200 * time.Millisecond}
	youtube     = service{"YouTube", time.Second}
	commons     = service{"Wikimedia Commons", 250 * time.Millisecond}
)

type agent struct {
	send        func(host.HTTPRequest) (*host.HTTPResponse, error)
	get         func(string) ([]byte, bool, error)
	set         func(string, []byte, int64) error
	admit       func(service) error
	claim       func(string) (func(), error)
	config      func(string) (string, bool)
	log         func(string)
	mbid, field string
	diagnostics bool
}

func retryLater(serviceName string, delay time.Duration) error {
	return &lookupError{provider: serviceName, reason: "unavailable", delay: delay}
}

func invalidResponse(s service) error {
	return &lookupError{provider: s.name, reason: "invalid_response", delay: time.Minute}
}

func (a *agent) cooldown(s service, delay time.Duration) error {
	return a.cooldownFor(s, delay, "provider_throttled")
}

func (a *agent) cooldownFor(s service, delay time.Duration, reason string) error {
	until := time.Now().Add(delay).UnixMilli()
	_ = a.set("cooldown:"+s.name, []byte(strconv.FormatInt(until, 10)), int64(delay/time.Second)+1)
	return &lookupError{provider: s.name, reason: reason, delay: delay}
}

func retryAfter(raw string) time.Duration {
	if seconds, err := strconv.ParseInt(raw, 10, 32); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	if stamp, err := http.ParseTime(raw); err == nil && time.Until(stamp) > 0 {
		return time.Until(stamp)
	}
	return time.Minute
}

func (a *agent) cooldownRemaining(s service) time.Duration {
	cooldown, ok, _ := a.get("cooldown:" + s.name)
	if !ok {
		return 0
	}
	ms, _ := strconv.ParseInt(string(cooldown), 10, 64)
	return time.Until(time.UnixMilli(ms))
}

func (a *agent) fetch(s service, endpoint string, result any) (bool, error) {
	return a.fetchJSON(s, endpoint, "", result)
}

func (a *agent) fetchJSON(s service, endpoint, token string, result any) (bool, error) {
	return a.fetchResponse(s, endpoint, token, "application/json", func(body []byte) error {
		return json.Unmarshal(body, result)
	})
}

func (a *agent) fetchResponse(s service, endpoint, token, format string, decode func([]byte) error) (found bool, failure error) {
	start := time.Now().Round(0)
	var status int32
	if a.diagnostics {
		defer func() {
			duration := time.Since(start).Milliseconds()
			var redirect musicBrainzRedirect
			switch {
			case errors.As(failure, &redirect):
				a.trace("MusicBrainz redirected the artist lookup (HTTP %d, %d ms).", status, duration)
			case failure != nil && status != 0:
				a.trace("%s HTTP %d, %d ms.", lookupMessage(failure), status, duration)
			case lookupOutcome(failure) == "network":
				a.trace("%s The request took %d ms.", lookupMessage(failure), duration)
			case failure != nil:
				a.trace("%s", lookupMessage(failure))
			case found:
				a.trace("%s returned a response (HTTP %d, %d ms).", s.name, status, duration)
			default:
				a.trace("%s found no result (HTTP %d, %d ms).", s.name, status, duration)
			}
		}()
	}
	if delay := a.cooldownRemaining(s); delay > 0 {
		return false, &lookupError{provider: s.name, reason: "cooldown", delay: delay}
	}
	if err := a.admit(s); err != nil {
		return false, err
	}
	if delay := a.cooldownRemaining(s); delay > 0 {
		return false, &lookupError{provider: s.name, reason: "cooldown", delay: delay}
	}
	headers := map[string]string{"Accept": format, "User-Agent": userAgent}
	if token != "" {
		u := trustedURL(endpoint)
		if u == nil || u.Scheme != "https" || u.Host != "api.genius.com" || s != genius {
			return false, errors.New("the Genius request was blocked because its API address is invalid")
		}
		headers["Authorization"] = "Bearer " + token
	}
	resp, err := a.send(host.HTTPRequest{
		Method: "GET", URL: endpoint,
		Headers:   headers,
		TimeoutMs: 6000, NoFollowRedirects: true,
	})
	if err != nil || resp == nil {
		return false, a.cooldownFor(s, 15*time.Second, "network")
	}
	status = resp.StatusCode
	switch resp.StatusCode {
	case 301, 302, 307, 308:
		if s == musicBrainz && strings.HasPrefix(endpoint, musicBrainzArtistAPI) {
			return false, musicBrainzRedirect(responseHeader(resp.Headers, "Location"))
		}
	case 404, 410:
		return false, nil
	case 401, 403:
		if s == genius {
			return false, &lookupError{provider: s.name, reason: "authorization"}
		}
	case 400, 405, 422:
		return false, &lookupError{provider: s.name, reason: "rejected_request"}
	case 429:
		return false, a.cooldownFor(s, retryAfter(responseHeader(resp.Headers, "Retry-After")), "provider_throttled")
	case 503:
		return false, a.cooldownFor(s, retryAfter(responseHeader(resp.Headers, "Retry-After")), "provider_unavailable")
	case 200:
		if err := decode(resp.Body); err == nil {
			return true, nil
		}
		return false, a.cooldownFor(s, 30*time.Second, "invalid_response")
	}
	return false, a.cooldownFor(s, 30*time.Second, "unexpected_status")
}

func responseHeader(headers map[string]string, name string) string {
	for key, value := range headers {
		if strings.EqualFold(key, name) {
			return value
		}
	}
	return ""
}

func cacheValue[T any](a *agent, key string, load func() (T, time.Duration, error)) (T, error) {
	return loadCached(a, key, nil, load)
}

func readCacheValue[T any](a *agent, key string) (T, bool) {
	var value T
	data, found, _ := a.get("v1:" + key)
	valid := found && json.Unmarshal(data, &value) == nil
	return value, valid
}

func loadCached[T any](a *agent, key string, claim func(string) (func(), error), load func() (T, time.Duration, error)) (T, error) {
	cacheKey := "v1:" + key
	if cached, ok := readCacheValue[T](a, key); ok {
		a.cacheTrace(key, "hit")
		return cached, nil
	}
	a.cacheTrace(key, "miss")
	if claim != nil {
		release, err := claim(cacheKey)
		if err != nil {
			var empty T
			return empty, err
		}
		defer release()
		if cached, ok := readCacheValue[T](a, key); ok {
			a.cacheTrace(key, "hit_after_reservation")
			return cached, nil
		}
	}
	value, ttl, err := load()
	if err == nil && ttl > 0 {
		if bytes, marshalErr := json.Marshal(value); marshalErr == nil {
			_ = a.set(cacheKey, bytes, int64(ttl/time.Second))
		}
	}
	return value, err
}

// cacheWithPrevious retains verified results across brief outages. It runs in
// the request lifecycle and lets Navidrome schedule any later refresh.
func cacheWithPrevious[T any](a *agent, key string, load func() (T, time.Duration, error), usable func(T) bool) (T, error) {
	return loadCachedWithPrevious(a, key, nil, load, usable)
}

func loadCachedWithPrevious[T any](a *agent, key string, claim func(string) (func(), error), load func() (T, time.Duration, error), usable func(T) bool) (T, error) {
	return loadCached(a, key, claim, func() (T, time.Duration, error) {
		value, ttl, err := load()
		previous := "previous:" + key
		if err != nil {
			var cached T
			if data, ok, _ := a.get(previous); !permanentFailure(err) && ok && json.Unmarshal(data, &cached) == nil && usable(cached) {
				a.cacheTrace(key, "previous_valid_result")
				return cached, 0, nil
			}
			return value, ttl, err
		}
		if data, marshalErr := json.Marshal(value); marshalErr == nil {
			retain := ttl
			if usable(value) {
				retain += 7 * day
			}
			if retain > 0 {
				_ = a.set(previous, data, int64(retain/time.Second))
			}
		}
		return value, ttl, nil
	})
}

func trustedURL(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Host == "" || u.Port() != "" {
		return nil
	}
	return u
}
