package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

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
	artistURL := geniusAPI + "/artists/123?text_format=plain"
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

func TestGeniusLinkedProfileResumesAfterRateLimit(t *testing.T) {
	const mbid = "a762a792-06f0-4574-93e8-d0def252a0b6"
	a := fixtureAgent(t, map[string]string{
		mbURL(mbid): mbRecord(mbid, relation("https://genius.com/artists/Char-jp")),
		geniusAPI + "/search?q=char+jp": geniusFixtureSearch(
			geniusFixtureHit(837, "Char-jpn"), geniusFixtureHit(4182712, "Char-jp")),
		geniusAPI + "/artists/4182712?text_format=plain": geniusFixtureProfile(4182712, "Char-jp", fixtureGeniusImage),
	})
	useGenius(t, a, "genius")
	geniusCalls := 0
	a.admit = func(provider service) error {
		if provider == genius {
			geniusCalls++
			if geniusCalls > 1 {
				return retryLater(genius.name, time.Second)
			}
		}
		return nil
	}
	request := metadata.ArtistRequest{Name: "Cha'R", MBID: mbid}
	if _, err := a.GetArtistImages(request); err == nil {
		t.Fatal("expected the profile request to wait for the next Genius slot")
	}
	geniusCalls = 0
	result, err := a.GetArtistImages(request)
	if err != nil || len(result.Images) != 1 || result.Images[0].URL != fixtureGeniusImage {
		t.Fatalf("result after retry = %+v, %v", result, err)
	}
}

func TestGeniusLinkedProfileUsesSecondarySongCredits(t *testing.T) {
	const mbid = "98f7cec1-3be2-4ccf-97a9-3dbb001700b4"
	const slug = "Kasane-teto"
	const other = `{"id":1332572,"name":"重音テト","url":"https://genius.com/artists/Jamie-paige"}`
	const linked = `{"id":347259,"url":"https://genius.com/artists/Kasane-teto"}`
	for _, field := range []string{"featured_artists", "primary_artists"} {
		t.Run(field, func(t *testing.T) {
			hit := fmt.Sprintf(`{"type":"song","result":{"id":12071611,"title":"BIRDBRAIN","primary_artist":%s,%q:[%s,%s]}}`, other, field, other, linked)
			searchURL := geniusAPI + "/search?q=kasane+teto"
			fixtures := map[string]string{
				mbURL(mbid): mbRecord(mbid, relation("https://genius.com/artists/"+slug)),
				searchURL:   geniusFixtureSearch(hit),
				geniusAPI + "/artists/347259?text_format=plain": geniusFixtureProfile(347259, slug, fixtureGeniusImage),
			}
			a := fixtureAgent(t, fixtures)
			useGenius(t, a, "genius")
			if err := a.set("v1:genius:profile-plain::kasane-teto", []byte(`{}`), 60); err != nil {
				t.Fatal(err)
			}
			result, err := a.GetArtistImages(metadata.ArtistRequest{MBID: mbid})
			if err != nil || len(result.Images) != 1 || result.Images[0].URL != fixtureGeniusImage {
				t.Fatalf("image from linked credit = %+v, %v", result, err)
			}

			// Two distinct IDs claiming the exact linked URL are ambiguous.
			const conflictingHit = `{"type":"song","result":{"primary_artist":{"id":837,"url":"https://genius.com/artists/Kasane-teto"}}}`
			fixtures[searchURL] = geniusFixtureSearch(hit, conflictingHit)
			conflicting := fixtureAgent(t, fixtures)
			useGenius(t, conflicting, "genius")
			delete(fixtures, geniusAPI+"/artists/347259?text_format=plain")
			result, err = conflicting.GetArtistImages(metadata.ArtistRequest{MBID: mbid})
			if err != nil || len(result.Images) != 0 {
				t.Fatalf("conflicting credits = %+v, %v", result, err)
			}
		})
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
		geniusAPI + "/artists/123?text_format=plain": geniusFixtureProfile(123, fixtureGeniusSlug, fixtureGeniusImage),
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
				searchURL: geniusFixtureSearch(geniusFixtureHit(123, fixtureGeniusSlug)),
				geniusAPI + "/artists/123?text_format=plain": geniusFixtureProfile(123, "Eve", fixtureGeniusImage),
			},
		},
		{
			name:      "untrusted artwork host",
			relations: []string{relation("https://api.genius.com/artists/123")},
			extra: map[string]string{
				geniusAPI + "/artists/123?text_format=plain": geniusFixtureProfile(123, fixtureGeniusSlug, "https://images.genius.com.example.test/123.jpg"),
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
		mbURL(jpEve):                                 mbRecord(jpEve, relation("https://genius.com/artists/Eve-jpn")),
		geniusAPI + "/search?q=eve+jpn":              geniusFixtureSearch(),
		geniusAPI + "/search?q=Eve":                  geniusFixtureSearch(geniusFixtureHit(837, "Eve"), geniusFixtureHit(123, "Eve-jpn")),
		geniusAPI + "/artists/123?text_format=plain": geniusFixtureProfile(123, "Eve-jpn", fixtureGeniusImage),
	})
	useGenius(t, a, "genius")
	result, err := a.GetArtistImages(metadata.ArtistRequest{Name: "ナビドローム表示名", MBID: jpEve})
	if err != nil || len(result.Images) != 1 || result.Images[0].URL != fixtureGeniusImage {
		t.Fatalf("verified Genius profile from an alternate query = %+v, %v", result, err)
	}
}

func TestGeniusFirstRetriesWhenProviderThrottles(t *testing.T) {
	a := fixtureAgent(t, map[string]string{
		mbURL(jpEve): mbRecord(jpEve, relation("https://genius.com/api/artists/123"), relation("https://www.deezer.com/artist/69128312")),
	})
	send := a.send
	attempts := 0
	a.send = func(req host.HTTPRequest) (*host.HTTPResponse, error) {
		if req.URL == geniusAPI+"/artists/123?text_format=plain" {
			attempts++
			return &host.HTTPResponse{StatusCode: 429, Headers: map[string]string{"Retry-After": "120"}}, nil
		}
		return send(req)
	}
	useGenius(t, a, "genius,deezer")
	for range 2 {
		result, err := a.GetArtistImages(metadata.ArtistRequest{Name: "Eve", MBID: jpEve})
		if err == nil || !strings.Contains(err.Error(), "retry_later:") || len(result.Images) != 0 {
			t.Fatalf("Genius retry = %+v, %v", result, err)
		}
	}
	if attempts != 1 {
		t.Fatalf("made %d Genius calls during cooldown", attempts)
	}
}

func TestGeniusFirstFallsBackWhenProfileHasNoArtwork(t *testing.T) {
	const deezerImage = "https://cdn-images.dzcdn.net/images/artist/eve/1000x1000.jpg"
	a := fixtureAgent(t, map[string]string{
		mbURL(jpEve): mbRecord(jpEve, relation("https://genius.com/api/artists/123"), relation("https://www.deezer.com/artist/69128312")),
		geniusAPI + "/artists/123?text_format=plain": geniusFixtureProfile(123, fixtureGeniusSlug, ""),
		deezerEndpoint + "69128312":                  `{"id":69128312,"picture_xl":"` + deezerImage + `"}`,
	})
	useGenius(t, a, "genius,deezer")
	result, err := a.GetArtistImages(metadata.ArtistRequest{MBID: jpEve})
	if err != nil || len(result.Images) != 1 || result.Images[0].URL != deezerImage {
		t.Fatalf("Deezer fallback = %+v, %v", result, err)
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
		name     string
		order    string
		endpoint string
		body     string
		expected string
	}{
		{"Deezer first", "deezer,genius", deezerEndpoint + "69128312", `{"id":69128312,"picture_xl":"` + deezerImage + `"}`, deezerImage},
		{"Genius first", "genius,deezer", geniusAPI + "/artists/123?text_format=plain", geniusFixtureProfile(123, fixtureGeniusSlug, fixtureGeniusImage), fixtureGeniusImage},
		{"default", "", geniusAPI + "/artists/123?text_format=plain", geniusFixtureProfile(123, fixtureGeniusSlug, fixtureGeniusImage), fixtureGeniusImage},
	} {
		t.Run(tc.name, func(t *testing.T) {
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
