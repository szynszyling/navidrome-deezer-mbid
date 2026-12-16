package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
)

const (
	userAgent = "deezer-mbid/0.2.5 ( https://github.com/szynszyling/navidrome-deezer-mbid )"
	day       = 24 * time.Hour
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
)

type agent struct {
	send   func(host.HTTPRequest) (*host.HTTPResponse, error)
	get    func(string) ([]byte, bool, error)
	set    func(string, []byte, int64) error
	admit  func(service) error
	config func(string) (string, bool)
}

func retryLater(serviceName string, delay time.Duration) error {
	seconds := max(int64(1), int64((delay+time.Second-1)/time.Second))
	return fmt.Errorf("%s temporarily unavailable: agent(retry_later:%d)", serviceName, seconds)
}

func (a *agent) cooldown(s service, delay time.Duration) error {
	until := time.Now().Add(delay).UnixMilli()
	_ = a.set("cooldown:"+s.name, []byte(strconv.FormatInt(until, 10)), int64(delay/time.Second)+1)
	return retryLater(s.name, delay)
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

func (a *agent) fetchResponse(s service, endpoint, token, format string, decode func([]byte) error) (bool, error) {
	if delay := a.cooldownRemaining(s); delay > 0 {
		return false, retryLater(s.name, delay)
	}
	if err := a.admit(s); err != nil {
		return false, err
	}
	if delay := a.cooldownRemaining(s); delay > 0 {
		return false, retryLater(s.name, delay)
	}
	headers := map[string]string{"Accept": format, "User-Agent": userAgent}
	if token != "" {
		u := trustedURL(endpoint)
		if u == nil || u.Scheme != "https" || u.Host != "api.genius.com" || s != genius {
			return false, fmt.Errorf("invalid Genius API endpoint")
		}
		headers["Authorization"] = "Bearer " + token
	}
	resp, err := a.send(host.HTTPRequest{
		Method: "GET", URL: endpoint,
		Headers:   headers,
		TimeoutMs: 6000, NoFollowRedirects: true,
	})
	if err != nil || resp == nil {
		return false, a.cooldown(s, 15*time.Second)
	}
	switch resp.StatusCode {
	case 404, 410:
		return false, nil
	case 401, 403:
		if s == genius {
			return false, a.cooldown(s, 5*time.Minute)
		}
	case 429, 503:
		return false, a.cooldown(s, retryAfter(resp.Headers["Retry-After"]))
	case 200:
		if err := decode(resp.Body); err == nil {
			return true, nil
		}
	}
	return false, a.cooldown(s, 30*time.Second)
}

func cacheValue[T any](a *agent, key string, load func() (T, time.Duration, error)) (T, error) {
	key = "v1:" + key
	var cached T
	bytes, ok, _ := a.get(key)
	if ok && json.Unmarshal(bytes, &cached) == nil {
		return cached, nil
	}
	value, ttl, err := load()
	if err == nil {
		if bytes, marshalErr := json.Marshal(value); marshalErr == nil {
			_ = a.set(key, bytes, int64(ttl/time.Second))
		}
	}
	return value, err
}

func trustedURL(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Host == "" || u.Port() != "" {
		return nil
	}
	return u
}
