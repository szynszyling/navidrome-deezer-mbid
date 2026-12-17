package main

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/metadata"
)

const (
	jpEve          = "66bdd1c9-d1c5-40b7-a487-5061fffbd87d"
	usEve          = "1ac10f5e-2079-4435-b78f-dda6ecdeba15"
	mbEndpoint     = "https://musicbrainz.org/ws/2/artist/"
	deezerEndpoint = "https://api.deezer.com/artist/"
)

func fixtureAgent(t *testing.T, fixtures map[string]string) *agent {
	t.Helper()
	cache := map[string][]byte{}
	return &agent{
		admit: func(service) error { return nil },
		send: func(req host.HTTPRequest) (*host.HTTPResponse, error) {
			body, ok := fixtures[req.URL]
			if !ok {
				t.Fatalf("unexpected request %s", req.URL)
			}
			if req.Method != "GET" || req.Headers["User-Agent"] == "" || !req.NoFollowRedirects {
				t.Fatalf("unexpected HTTP options: %+v", req)
			}
			return &host.HTTPResponse{StatusCode: 200, Body: []byte(body)}, nil
		},
		get: func(key string) ([]byte, bool, error) {
			value, ok := cache[key]
			return value, ok, nil
		},
		set: func(key string, value []byte, ttl int64) error {
			if ttl <= 0 {
				t.Fatalf("invalid TTL for %s", key)
			}
			cache[key] = value
			return nil
		},
	}
}

func mbURL(id string) string { return mbEndpoint + id + "?fmt=json&inc=url-rels" }

func relation(resource string) string {
	return fmt.Sprintf(`{"type":"free streaming","target-type":"url","url":{"resource":%q}}`, resource)
}

func mbRecord(id string, relationships ...string) string {
	return fmt.Sprintf(`{"id":%q,"name":"Eve","relations":[%s]}`, id, strings.Join(relationships, ","))
}

func TestSameNameArtistsAndCache(t *testing.T) {
	fixtures := map[string]string{
		mbURL(jpEve):                mbRecord(jpEve, relation("https://www.deezer.com/artist/69128312"), relation("https://deezer.com/ja/artist/69128312?ref=x")),
		mbURL(usEve):                mbRecord(usEve, relation("https://deezer.com/artist/837")),
		deezerEndpoint + "69128312": `{"id":69128312,"picture_xl":"https://cdn-images.dzcdn.net/images/artist/5825a1c6545774d1d3484ec3703b7e37/1000x1000.jpg","picture_big":"https://cdn-images.dzcdn.net/images/artist//500x500.jpg","picture_small":"https://elsewhere.test/images/artist/123/56x56.jpg"}`,
		deezerEndpoint + "837":      `{"id":837,"picture_xl":"https://cdn-images.dzcdn.net/images/artist/rapper/1000x1000.jpg"}`,
	}
	a := fixtureAgent(t, fixtures)
	for _, test := range []struct{ mbid, deezer, image string }{
		{jpEve, "69128312", "5825a1c6545774d1d3484ec3703b7e37"},
		{usEve, "837", "rapper"},
	} {
		req := metadata.ArtistRequest{Name: "Eve", MBID: strings.ToUpper(test.mbid)}
		got, err := a.GetArtistImages(req)
		if err != nil || len(got.Images) != 1 || got.Images[0].Size != 1000 || !strings.Contains(got.Images[0].URL, test.image) {
			t.Fatalf("image for %s = %+v, %v", test.mbid, got, err)
		}
		delete(fixtures, mbURL(test.mbid))
		delete(fixtures, deezerEndpoint+test.deezer)
		// Copy the resolver to model a fresh WASM call using the same store.
		next := *a
		if got, err := next.GetArtistImages(req); err != nil || len(got.Images) != 1 {
			t.Fatalf("cached image = %+v, %v", got, err)
		}
		link, err := next.GetArtistURL(req)
		if err != nil || link.URL != "https://www.deezer.com/artist/"+test.deezer {
			t.Fatalf("URL = %+v, %v", link, err)
		}
	}
}

func TestMissingAndConflictingIdentification(t *testing.T) {
	for name, relationships := range map[string][]string{
		"missing":      nil,
		"wrong host":   {relation("https://www.deezer.com.example.org/artist/1")},
		"wrong entity": {relation("https://deezer.com/album/1")},
		"conflicting":  {relation("https://www.deezer.com/artist/1"), relation("https://www.deezer.com/artist/2")},
		"ended":        {`{"target-type":"url","ended":true,"url":{"resource":"https://www.deezer.com/artist/1"}}`},
	} {
		t.Run(name, func(t *testing.T) {
			fixtures := map[string]string{mbURL(jpEve): mbRecord(jpEve, relationships...)}
			a := fixtureAgent(t, fixtures)
			wantEmpty := func(input string) {
				t.Helper()
				got, err := a.GetArtistImages(metadata.ArtistRequest{Name: "Eve", MBID: input})
				if err != nil || got.Images == nil || len(got.Images) != 0 {
					t.Fatalf("image for %q = %+v, %v", input, got, err)
				}
			}
			wantEmpty("")
			wantEmpty("../Eve")
			wantEmpty(jpEve)
			delete(fixtures, mbURL(jpEve))
			wantEmpty(jpEve)
		})
	}
}

func TestAPIFailuresAreRetryable(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
		body   string
	}{
		{"quota envelope", 200, `{"error":{"code":4}}`},
		{"HTTP throttling", 429, ""},
		{"broken JSON", 200, `{"id":`},
		{"wrong artist", 200, `{"id":837}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := fixtureAgent(t, map[string]string{mbURL(jpEve): mbRecord(jpEve, relation("https://deezer.com/artist/69128312"))})
			send := a.send
			a.send = func(req host.HTTPRequest) (*host.HTTPResponse, error) {
				if req.URL == deezerEndpoint+"69128312" {
					return &host.HTTPResponse{StatusCode: int32(test.status), Body: []byte(test.body), Headers: map[string]string{"Retry-After": "120"}}, nil
				}
				return send(req)
			}
			result, err := a.GetArtistImages(metadata.ArtistRequest{MBID: jpEve})
			if err == nil || !strings.Contains(err.Error(), "agent(retry_later:") || len(result.Images) != 0 {
				t.Fatalf("result = %+v, %v", result, err)
			}
			if _, ok, _ := a.get("v1:pictures:69128312"); ok {
				t.Fatal("cached an API failure as a miss")
			}
		})
	}
}

func TestTopTracksAreScopedToTheVerifiedArtist(t *testing.T) {
	a := fixtureAgent(t, map[string]string{
		mbURL(jpEve):                             mbRecord(jpEve, relation("https://www.deezer.com/artist/69128312")),
		deezerEndpoint + "69128312/top?limit=50": `{"data":[{"id":1,"title":"Wrong credit","artist":{"id":837}},{"id":2,"title":"Kaikai Kitan","duration":220,"artist":{"id":69128312}},{"id":2,"title":"Duplicate","artist":{"id":69128312}}]}`,
	})
	got, err := a.GetArtistTopSongs(metadata.TopSongsRequest{ID: "library-eve", MBID: jpEve, Name: "Eve", Count: 10})
	if err != nil || len(got.Songs) != 1 {
		t.Fatalf("top songs = %+v, %v", got, err)
	}
	song := got.Songs[0]
	if song.Name != "Kaikai Kitan" || song.DurationMs != 220000 || len(song.Artists) != 1 || song.Artists[0].ID != "library-eve" || song.Artists[0].MBID != jpEve || song.Artists[0].Name != "" {
		t.Fatalf("song = %+v", song)
	}
}

func TestAtomicRequestAdmission(t *testing.T) {
	dir := t.TempDir()
	fixed := time.Unix(100, 0)
	clock := func() time.Time { return fixed }
	var allowed atomic.Int32
	var group sync.WaitGroup
	for range 24 {
		group.Go(func() {
			if reserveSlot(dir, musicBrainz, clock) == nil {
				allowed.Add(1)
			}
		})
	}
	group.Wait()
	if allowed.Load() != 1 {
		t.Fatalf("admitted %d requests in one slot", allowed.Load())
	}
	fixed = fixed.Add(musicBrainz.interval)
	if reserveSlot(dir, musicBrainz, clock) == nil {
		t.Fatal("admitted a request in the adjacent slot")
	}
	fixed = fixed.Add(musicBrainz.interval)
	if err := reserveSlot(dir, musicBrainz, clock); err != nil {
		t.Fatalf("request after interval failed: %v", err)
	}
}

func TestLocalRequestContentionWaitsForAnotherSlot(t *testing.T) {
	dir := t.TempDir()
	start := time.Unix(0, 100*int64(musicBrainz.interval))
	current := start
	now := func() time.Time { return current }
	if err := reserveSlot(dir, musicBrainz, now); err != nil {
		t.Fatal(err)
	}
	err := waitForSlot(dir, musicBrainz, now, func(delay time.Duration) {
		current = current.Add(delay)
	})
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := current.Sub(start); elapsed < 2*musicBrainz.interval || elapsed > 6*time.Second {
		t.Fatalf("admitted a second request after %s", elapsed)
	}
}

func TestLocalRequestContentionYieldsWhenWASISleepIsImmediate(t *testing.T) {
	dir := t.TempDir()
	current := time.Unix(100, 0)
	now := func() time.Time { return current }
	if err := reserveSlot(dir, genius, now); err != nil {
		t.Fatal(err)
	}
	sleeps := 0
	err := waitForSlot(dir, genius, now, func(time.Duration) {
		sleeps++
		if sleeps > 1 {
			t.Fatal("limiter kept polling when the host could not sleep")
		}
	})
	if lookupOutcome(err) != "local_rate_limit" || sleeps != 1 {
		t.Fatalf("sleep calls = %d, outcome = %v", sleeps, err)
	}
}

func TestBiographyFollowsWikidataAndSkipsMismatchedArticles(t *testing.T) {
	a := fixtureAgent(t, map[string]string{
		mbURL(jpEve):                   mbRecord(jpEve, `{"type":"wikidata","target-type":"url","url":{"resource":"https://www.wikidata.org/wiki/Q29855173"}}`),
		wikidataArtistURL("Q29855173"): `{"entities":{"Q29855173":{"id":"Q29855173","sitelinks":{"enwiki":{"title":"Eve (Japanese singer)"},"jawiki":{"title":"Eve (歌手)"}}}}}`,
	})
	send := a.send
	a.send = func(req host.HTTPRequest) (*host.HTTPResponse, error) {
		switch {
		case strings.HasPrefix(req.URL, "https://en.wikipedia.org/w/api.php?"):
			return &host.HTTPResponse{StatusCode: 200, Body: []byte(`{"query":{"pages":[{"title":"Eve (rapper)","extract":"Wrong artist","pageprops":{"wikibase_item":"Q239464"}}]}}`)}, nil
		case strings.HasPrefix(req.URL, "https://ja.wikipedia.org/w/api.php?"):
			return &host.HTTPResponse{StatusCode: 200, Body: []byte(`{"query":{"pages":[{"title":"Eve (歌手)","extract":"Japanese <artist>","pageprops":{"wikibase_item":"Q29855173"}}]}}`)}, nil
		default:
			return send(req)
		}
	}
	got, err := a.GetArtistBiography(metadata.ArtistRequest{Name: "Eve", MBID: jpEve})
	if err != nil || !strings.Contains(got.Biography, "Japanese &lt;artist&gt;") || !strings.Contains(got.Biography, "CC BY-SA 4.0") || strings.Contains(got.Biography, "Wrong artist") {
		t.Fatalf("biography = %+v, %v", got, err)
	}
}
