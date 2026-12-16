package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/metadata"
)

const (
	fixtureGeniusToken = "fixture-token"
	fixtureGeniusSlug  = "eve-japanese"
	fixtureGeniusImage = "https://images.genius.com/artist.600x600x1.jpg"
)

func useGenius(t *testing.T, a *agent, order string) {
	t.Helper()
	a.config = func(key string) (string, bool) {
		settings := map[string]string{
			"artworkProviders":  order,
			"geniusAccessToken": fixtureGeniusToken,
		}
		value, ok := settings[key]
		return value, ok
	}
	send := a.send
	a.send = func(req host.HTTPRequest) (*host.HTTPResponse, error) {
		authorization := req.Headers["Authorization"]
		if strings.HasPrefix(req.URL, geniusAPI+"/") {
			if authorization != "Bearer "+fixtureGeniusToken || !req.NoFollowRedirects {
				t.Fatal("Genius request lacked a bearer token or allowed redirects")
			}
		} else if authorization != "" {
			t.Fatal("Genius authorization was sent to another provider")
		}
		return send(req)
	}
}

func geniusFixtureProfile(id int, slug, image string) string {
	return fmt.Sprintf(`{"meta":{"status":200},"response":{"artist":{"id":%d,"name":"Eve","url":%q,"image_url":%q}}}`,
		id, "https://genius.com/artists/"+slug, image)
}

func geniusFixtureHit(id int, slug string) string {
	return fmt.Sprintf(`{"type":"song","result":{"primary_artist":{"id":%d,"name":"Eve","url":%q}}}`,
		id, "https://genius.com/artists/"+slug)
}

func geniusFixtureSearch(hits ...string) string {
	return `{"meta":{"status":200},"response":{"hits":[` + strings.Join(hits, ",") + `]}}`
}

func TestGeniusArtworkFallbackAndCache(t *testing.T) {
	mb := mbURL(jpEve)
	deezerURL := deezerEndpoint + "69128312"
	searchURL := geniusAPI + "/search?q=eve+japanese"
	artistURL := geniusAPI + "/artists/123"
	fixtures := map[string]string{
		mb: mbRecord(jpEve, relation("https://www.deezer.com/artist/69128312"),
			relation("https://genius.com/artists/Eve-japanese")),
		deezerURL: `{"id":69128312,"picture_xl":"https://cdn-images.dzcdn.net/images/artist//1000x1000.jpg"}`,
		searchURL: geniusFixtureSearch(geniusFixtureHit(837, "Eve"), geniusFixtureHit(123, "Eve-japanese")),
		artistURL: geniusFixtureProfile(123, "Eve-japanese", fixtureGeniusImage),
	}
	a := fixtureAgent(t, fixtures)
	useGenius(t, a, "deezer,genius")
	request := metadata.ArtistRequest{Name: "Eve", MBID: jpEve}
	got, err := a.GetArtistImages(request)
	if err != nil || len(got.Images) != 1 || got.Images[0].URL != fixtureGeniusImage {
		t.Fatalf("Genius fallback = %+v, %v", got, err)
	}
	for endpoint := range fixtures {
		delete(fixtures, endpoint)
	}
	next := *a
	got, err = next.GetArtistImages(request)
	if err != nil || len(got.Images) != 1 || got.Images[0].URL != fixtureGeniusImage {
		t.Fatalf("cached Genius image = %+v, %v", got, err)
	}
	link, err := a.GetArtistURL(request)
	if err != nil || link.URL != "https://www.deezer.com/artist/69128312" {
		t.Fatalf("existing Deezer artist URL = %+v, %v", link, err)
	}
}

func TestGeniusWikidataNumericFallbackAndURL(t *testing.T) {
	a := fixtureAgent(t, map[string]string{
		mbURL(jpEve): mbRecord(jpEve, `{"type":"wikidata","target-type":"url","url":{"resource":"https://www.wikidata.org/wiki/Q29855173"}}`),
		"https://www.wikidata.org/wiki/Special:EntityData/Q29855173.json": `{"entities":{"Q29855173":{"id":"Q29855173","claims":{
			"P6351":[{"rank":"normal","mainsnak":{"datavalue":{"value":"123"}}},{"rank":"deprecated","mainsnak":{"datavalue":{"value":"987"}}}],
			"P2373":[{"rank":"normal","mainsnak":{"datavalue":{"value":"Eve-japanese"}}}],
			"P577":[{"rank":"normal","mainsnak":{"datavalue":{"value":{"time":"+2025-01-01T00:00:00Z"}}}}]
		}}}}`,
		geniusAPI + "/artists/123": geniusFixtureProfile(123, fixtureGeniusSlug, fixtureGeniusImage),
	})
	useGenius(t, a, "genius")
	request := metadata.ArtistRequest{Name: "イヴ", MBID: jpEve}
	got, err := a.GetArtistImages(request)
	if err != nil || len(got.Images) != 1 || got.Images[0].URL != fixtureGeniusImage {
		t.Fatalf("Wikidata Genius image = %+v, %v", got, err)
	}
	link, err := a.GetArtistURL(request)
	if err != nil || link.URL != "https://genius.com/artists/"+fixtureGeniusSlug {
		t.Fatalf("Genius URL fallback = %+v, %v", link, err)
	}
}

func TestGeniusDoesNotSelectAnAmbiguousOrUnverifiedArtist(t *testing.T) {
	const searchURL = geniusAPI + "/search?q=eve+japanese"
	for _, tc := range []struct {
		name      string
		relations []string
		extra     map[string]string
	}{
		{
			name:      "same name wrong artist URL",
			relations: []string{relation("https://genius.com/artists/Eve-japanese")},
			extra: map[string]string{
				searchURL:                   geniusFixtureSearch(geniusFixtureHit(837, "Eve")),
				geniusAPI + "/search?q=Eve": geniusFixtureSearch(geniusFixtureHit(837, "Eve")),
			},
		},
		{
			name:      "conflicting exact results",
			relations: []string{relation("https://genius.com/artists/Eve-japanese")},
			extra:     map[string]string{searchURL: geniusFixtureSearch(geniusFixtureHit(123, fixtureGeniusSlug), geniusFixtureHit(837, fixtureGeniusSlug))},
		},
		{
			name:      "conflicting explicit MusicBrainz relationships",
			relations: []string{relation("https://genius.com/artists/Eve-japanese"), relation("https://genius.com/artists/Eve")},
		},
		{
			name:      "linked artist URL changed between index and profile",
			relations: []string{relation("https://genius.com/artists/Eve-japanese")},
			extra: map[string]string{
				searchURL:                  geniusFixtureSearch(geniusFixtureHit(123, fixtureGeniusSlug)),
				geniusAPI + "/artists/123": geniusFixtureProfile(123, "Eve", fixtureGeniusImage),
			},
		},
		{
			name:      "untrusted artwork host",
			relations: []string{relation("https://api.genius.com/artists/123")},
			extra: map[string]string{
				geniusAPI + "/artists/123": geniusFixtureProfile(123, fixtureGeniusSlug, "https://images.genius.com.example.test/123.jpg"),
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixtures := map[string]string{mbURL(jpEve): mbRecord(jpEve, tc.relations...)}
			for endpoint, body := range tc.extra {
				fixtures[endpoint] = body
			}
			a := fixtureAgent(t, fixtures)
			useGenius(t, a, "genius")
			result, err := a.GetArtistImages(metadata.ArtistRequest{Name: "Eve", MBID: jpEve})
			if err != nil || len(result.Images) != 0 {
				t.Fatalf("unverified Genius result = %+v, %v", result, err)
			}
		})
	}
}

func TestGeniusDisambiguatedSlugCanBeFoundThroughLinkedName(t *testing.T) {
	a := fixtureAgent(t, map[string]string{
		mbURL(jpEve):                    mbRecord(jpEve, relation("https://genius.com/artists/Eve-jpn")),
		geniusAPI + "/search?q=eve+jpn": geniusFixtureSearch(),
		geniusAPI + "/search?q=Eve":     geniusFixtureSearch(geniusFixtureHit(837, "Eve"), geniusFixtureHit(123, "Eve-jpn")),
		geniusAPI + "/artists/123":      geniusFixtureProfile(123, "Eve-jpn", fixtureGeniusImage),
	})
	useGenius(t, a, "genius")
	result, err := a.GetArtistImages(metadata.ArtistRequest{Name: "ナビドローム表示名", MBID: jpEve})
	if err != nil || len(result.Images) != 1 || result.Images[0].URL != fixtureGeniusImage {
		t.Fatalf("verified Genius profile from an alternate query = %+v, %v", result, err)
	}
}

func TestGeniusFirstFallsBackToDeezerWhenProviderThrottles(t *testing.T) {
	const deezerImage = "https://cdn-images.dzcdn.net/images/artist/eve/1000x1000.jpg"
	a := fixtureAgent(t, map[string]string{
		mbURL(jpEve):                mbRecord(jpEve, relation("https://genius.com/api/artists/123"), relation("https://www.deezer.com/artist/69128312")),
		deezerEndpoint + "69128312": `{"id":69128312,"picture_xl":"` + deezerImage + `"}`,
	})
	send := a.send
	attempts := 0
	a.send = func(req host.HTTPRequest) (*host.HTTPResponse, error) {
		if req.URL == geniusAPI+"/artists/123" {
			attempts++
			return &host.HTTPResponse{StatusCode: 429, Headers: map[string]string{"Retry-After": "120"}}, nil
		}
		return send(req)
	}
	useGenius(t, a, "genius,deezer")
	for range 2 {
		result, err := a.GetArtistImages(metadata.ArtistRequest{Name: "Eve", MBID: jpEve})
		if err != nil || len(result.Images) != 1 || result.Images[0].URL != deezerImage {
			t.Fatalf("Deezer fallback = %+v, %v", result, err)
		}
	}
	if attempts != 1 {
		t.Fatalf("made %d Genius calls during cooldown", attempts)
	}
}

func TestGeniusRemainsOffWithoutToken(t *testing.T) {
	a := fixtureAgent(t, map[string]string{
		mbURL(jpEve): mbRecord(jpEve, relation("https://api.genius.com/artists/123")),
	})
	result, err := a.GetArtistImages(metadata.ArtistRequest{Name: "Eve", MBID: jpEve})
	if err != nil || len(result.Images) != 0 {
		t.Fatalf("Genius without configured token = %+v, %v", result, err)
	}
}

func TestArtworkProviderUsesFirstVerifiedImage(t *testing.T) {
	const deezerImage = "https://cdn-images.dzcdn.net/images/artist/eve/1000x1000.jpg"
	for _, tc := range []struct {
		order    string
		endpoint string
		body     string
		expected string
	}{
		{"deezer,genius", deezerEndpoint + "69128312", `{"id":69128312,"picture_xl":"` + deezerImage + `"}`, deezerImage},
		{"genius,deezer", geniusAPI + "/artists/123", geniusFixtureProfile(123, fixtureGeniusSlug, fixtureGeniusImage), fixtureGeniusImage},
	} {
		t.Run(tc.order, func(t *testing.T) {
			a := fixtureAgent(t, map[string]string{
				mbURL(jpEve): mbRecord(jpEve, relation("https://genius.com/api/artists/123"), relation("https://www.deezer.com/artist/69128312")),
				tc.endpoint:  tc.body,
			})
			useGenius(t, a, tc.order)
			result, err := a.GetArtistImages(metadata.ArtistRequest{Name: "Eve", MBID: jpEve})
			if err != nil || len(result.Images) != 1 || result.Images[0].URL != tc.expected {
				t.Fatalf("first verified image = %+v, %v", result, err)
			}
		})
	}
}
