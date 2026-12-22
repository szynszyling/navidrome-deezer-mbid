package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/metadata"
)

func testExpiringCache(a *agent) func(time.Duration) {
	type entry struct {
		value []byte
		until time.Duration
	}
	var now time.Duration
	entries := make(map[string]entry)
	a.get = func(key string) ([]byte, bool, error) {
		item, found := entries[key]
		return item.value, found && now < item.until, nil
	}
	a.set = func(key string, value []byte, seconds int64) error {
		entries[key] = entry{value, now + time.Duration(seconds)*time.Second}
		return nil
	}
	return func(elapsed time.Duration) { now += elapsed }
}

func TestNegativeExpiryAndPortraitRecovery(t *testing.T) {
	a := fixtureAgent(t, nil)
	advance := testExpiringCache(a)
	calls := 0
	a.send = func(req host.HTTPRequest) (*host.HTTPResponse, error) {
		calls++
		switch calls {
		case 1:
			return &host.HTTPResponse{StatusCode: 404}, nil
		case 2:
			return &host.HTTPResponse{StatusCode: 200, Body: []byte(deezerPortraitFixture("11", "first"))}, nil
		case 3:
			return &host.HTTPResponse{StatusCode: 429, Headers: map[string]string{"retry-after": "120"}}, nil
		default:
			return &host.HTTPResponse{StatusCode: 200, Body: []byte(deezerPortraitFixture("11", "updated"))}, nil
		}
	}
	check := func(want string, requests int) {
		t.Helper()
		result, err := a.deezerImages("11")
		image := ""
		if len(result) > 0 {
			image = result[0].URL
		}
		if err != nil || (image == "") != (want == "") || !strings.Contains(image, want) || calls != requests {
			t.Fatalf("image for %q = %+v, %v, request count %d", want, result, err, calls)
		}
	}
	check("", 1)
	advance(negativeTTL - time.Second)
	check("", 1)
	advance(time.Second)
	check("first", 2)
	advance(day)
	check("first", 3)
	if delay := a.cooldownRemaining(deezer); delay < 119*time.Second || delay > 120*time.Second {
		t.Fatalf("Retry-After cooldown = %v", delay)
	}
	check("first", 3)
	advance(121 * time.Second)
	check("updated", 4)
}

func TestNetworkFailuresAreSafeToLogAndRetry(t *testing.T) {
	a := fixtureAgent(t, nil)
	var messages []string
	a.log = func(message string) { messages = append(messages, message) }
	a.config = func(key string) (string, bool) { return "true", key == "diagnostics" }
	a.send = func(req host.HTTPRequest) (*host.HTTPResponse, error) {
		return nil, errors.New("timeout with credentials fixture-secret")
	}
	a = a.forArtist(jpEve, "artwork")
	_, err := a.fetchJSON(genius, geniusAPI+"/artists/19", "fixture-secret", new(any))
	logs := strings.Join(messages, "\n")
	if err == nil || lookupOutcome(err) != "network" || strings.Contains(err.Error()+logs, "fixture-secret") ||
		!strings.Contains(logs, jpEve) || !strings.Contains(logs, "could not complete its request to Genius") ||
		!strings.Contains(logs, "The request took") {
		t.Fatalf("classified network failure = %v, diagnostics = %s", err, logs)
	}
}

func TestArtistDiagnosticsDistinguishMissingTagsFromProviderOutage(t *testing.T) {
	a := fixtureAgent(t, nil)
	var messages []string
	a.log = func(message string) { messages = append(messages, message) }
	a.config = func(key string) (string, bool) { return "true", key == "diagnostics" }
	a.send = func(req host.HTTPRequest) (*host.HTTPResponse, error) {
		if req.URL != mbURL(jpEve) {
			t.Fatalf("unexpected request %s", req.URL)
		}
		return &host.HTTPResponse{
			StatusCode: 503,
			Headers:    map[string]string{"Retry-After": "12"},
			Body:       []byte("private provider response"),
		}, nil
	}
	if _, err := a.GetArtistImages(metadata.ArtistRequest{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(messages, "\n"), "Navidrome supplied no MusicBrainz artist ID") {
		t.Fatalf("missing tag diagnostics: %v", messages)
	}
	messages = nil
	if _, err := a.GetArtistImages(metadata.ArtistRequest{MBID: jpEve}); err == nil ||
		!strings.Contains(err.Error(), "MusicBrainz is temporarily unavailable.") ||
		!strings.HasSuffix(err.Error(), "agent(retry_later:12)") {
		t.Fatalf("outage error = %v", err)
	}
	logs := strings.Join(messages, "\n")
	if !strings.Contains(logs, "HTTP 503") || !strings.Contains(logs, "Could not verify the MusicBrainz artist ID") ||
		strings.Contains(logs, "supplied no MusicBrainz artist ID") || strings.Contains(logs, "private provider response") ||
		strings.Contains(logs, mbURL(jpEve)) {
		t.Fatalf("outage diagnostics: %s", logs)
	}
}

func TestLegacyPortraitCacheStillUsable(t *testing.T) {
	a := fixtureAgent(t, nil)
	for id, photo := range map[string]string{
		"12": "https://cdn-images.dzcdn.net/images/artist/legacy/1000x1000.jpg",
		"13": "https://cdn-images.dzcdn.net/images/artist/000000/1000x1000.jpg",
		"14": "https://cdn-images.dzcdn.net/images/album/legacy/1000x1000.jpg",
		"15": "https://cdn-images.dzcdn.net/images/artist/legacy/1000x1000.svg",
	} {
		a.set("v1:pictures:"+id, []byte(fmt.Sprintf(`[{"url":%q,"size":1000}]`, photo)), 3600)
		got, err := a.deezerImages(id)
		if err != nil || (len(got) == 1) != (id == "12") {
			t.Fatalf("cached %s = %+v, %v", id, got, err)
		}
	}
}

func TestPermanentGeniusFailureLetsDeezerResolve(t *testing.T) {
	a := fixtureAgent(t, map[string]string{
		mbURL(jpEve):          artistRecord(jpEve, "Eve", relation("https://api.genius.com/artists/123"), relation("https://deezer.com/artist/19")),
		deezerEndpoint + "19": deezerPortraitFixture("19", "eve"),
	})
	useGenius(t, a, "genius,deezer")
	send := a.send
	a.send = func(req host.HTTPRequest) (*host.HTTPResponse, error) {
		if strings.HasPrefix(req.URL, geniusAPI+"/artists/123") {
			return &host.HTTPResponse{StatusCode: 401}, nil
		}
		return send(req)
	}
	got, err := a.GetArtistImages(metadata.ArtistRequest{MBID: jpEve})
	if err != nil || len(got.Images) != 1 || !strings.Contains(got.Images[0].URL, "/eve/") {
		t.Fatalf("fallback after authorization failure = %+v, %v", got, err)
	}
}

func TestLocalGeniusContentionUsesOnlyVerifiedArtworkFallback(t *testing.T) {
	for _, tc := range []struct {
		name, providers, reason, deezerPortrait string
		wantPortrait                            bool
	}{
		{"verified Deezer fallback", "genius,deezer", "local_rate_limit", "eve", true},
		{"unsuitable fallback preserves retry", "genius,deezer", "local_rate_limit", "0000", false},
		{"disabled fallback preserves retry", "genius", "local_rate_limit", "", false},
		{"provider cooldown preserves priority", "genius,deezer", "provider_throttled", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixtures := map[string]string{
				mbURL(jpEve): artistRecord(jpEve, "Eve", relation("https://api.genius.com/artists/123"), relation("https://deezer.com/artist/19")),
			}
			if tc.deezerPortrait != "" {
				fixtures[deezerEndpoint+"19"] = deezerPortraitFixture("19", tc.deezerPortrait)
			}
			a := fixtureAgent(t, fixtures)
			useGenius(t, a, tc.providers)
			failure := &lookupError{provider: genius.name, reason: tc.reason, delay: time.Second}
			a.admit = func(s service) error {
				if s == genius {
					return failure
				}
				return nil
			}
			got, err := a.GetArtistImages(metadata.ArtistRequest{MBID: jpEve})
			if tc.wantPortrait {
				if err != nil || len(got.Images) != 1 || !strings.Contains(got.Images[0].URL, "/eve/") {
					t.Fatalf("verified fallback = %+v, %v", got, err)
				}
			} else if err != failure || len(got.Images) != 0 {
				t.Fatalf("expected Genius retry, got %+v, %v", got, err)
			}
		})
	}
}

func TestSharedIdentityCacheRechecksAfterReservation(t *testing.T) {
	a := fixtureAgent(t, nil)
	claimed, released := false, false
	a.claim = func(key string) (func(), error) {
		claimed = true
		_ = a.set(key, []byte(`"already resolved"`), 60)
		return func() { released = true }, nil
	}
	result, err := loadCachedWithPrevious(a, "test-identity", a.claim, func() (string, time.Duration, error) {
		t.Fatal("duplicate lookup")
		return "", 0, nil
	}, func(value string) bool { return value != "" })
	if result != "already resolved" || err != nil || !claimed || !released {
		t.Fatalf("shared result = %q, %v, claim = %v, release = %v", result, err, claimed, released)
	}
}

func TestVerifiedIdentitySurvivesTemporaryFailure(t *testing.T) {
	a := fixtureAgent(t, nil)
	advance := testExpiringCache(a)
	status := int32(200)
	calls := 0
	a.send = func(req host.HTTPRequest) (*host.HTTPResponse, error) {
		calls++
		if req.URL != mbURL(jpEve) {
			t.Fatalf("unexpected request %s", req.URL)
		}
		return &host.HTTPResponse{
			StatusCode: status,
			Headers:    map[string]string{"Retry-After": "1"},
			Body:       []byte(mbRecord(jpEve, relation("https://www.deezer.com/artist/19"))),
		}, nil
	}
	check := func(wantID string, wantCalls int) {
		t.Helper()
		result, err := a.artistLinks(jpEve)
		if err != nil || result.Deezer != wantID || calls != wantCalls {
			t.Fatalf("artist = %+v, %v, calls = %d, want Deezer %q and %d calls", result, err, calls, wantID, wantCalls)
		}
	}
	check("19", 1)
	advance(7 * day)
	status = 503
	check("19", 2)
	check("19", 2)
	advance(time.Minute)
	status = 404
	check("", 3)
}

func TestVerifiedBiographySurvivesTemporaryFailure(t *testing.T) {
	a := fixtureAgent(t, nil)
	advance := testExpiringCache(a)
	a.send = func(req host.HTTPRequest) (*host.HTTPResponse, error) {
		return &host.HTTPResponse{StatusCode: 200, Body: []byte(`{"query":{"pages":[{"title":"Eve","pageprops":{"wikibase_item":"Q1"},"extract":"Verified biography"}]}}`)}, nil
	}
	links := artistLinks{MBID: jpEve, Wikidata: "Q1", Wikipedia: map[string]string{"en": "Eve"}}
	first, err := a.wikipediaBiography(links, a.biographyLanguages())
	if err != nil || !strings.Contains(first, "Verified biography") {
		t.Fatalf("first biography = %q, %v", first, err)
	}
	advance(7 * day)
	a.send = func(host.HTTPRequest) (*host.HTTPResponse, error) { return nil, errors.New("timeout") }
	stale, err := a.wikipediaBiography(links, a.biographyLanguages())
	if err != nil || stale != first {
		t.Fatalf("retained biography = %q, %v", stale, err)
	}
}

func TestLegacyBiographyRequiresTheCurrentArticleAndLanguage(t *testing.T) {
	a := fixtureAgent(t, nil)
	const previous = `Verified English <a href="https://en.wikipedia.org/wiki/Eve">Wikipedia excerpt</a>`
	if err := a.set("v1:bio:Q1", []byte(fmt.Sprintf("%q", previous)), 3600); err != nil {
		t.Fatal(err)
	}
	links := artistLinks{MBID: jpEve, Wikidata: "Q1", Wikipedia: map[string]string{"en": "Eve", "pl": "Eve PL"}}
	got, err := a.wikipediaBiography(links, a.biographyLanguages())
	if err != nil || got != previous {
		t.Fatalf("legacy English biography = %q, %v", got, err)
	}
	a.config = func(key string) (string, bool) { return `["pl","en"]`, key == "biographyLanguages" }
	a.send = func(req host.HTTPRequest) (*host.HTTPResponse, error) {
		if !strings.HasPrefix(req.URL, "https://pl.wikipedia.org/") {
			t.Fatalf("unexpected article %s", req.URL)
		}
		return &host.HTTPResponse{StatusCode: 200, Body: []byte(`{"query":{"pages":[{"title":"Eve PL","pageprops":{"wikibase_item":"Q1"},"extract":"Preferred Polish biography"}]}}`)}, nil
	}
	got, err = a.wikipediaBiography(links, a.biographyLanguages())
	if err != nil || !strings.Contains(got, "Preferred Polish biography") {
		t.Fatalf("preferred biography = %q, %v", got, err)
	}
}
