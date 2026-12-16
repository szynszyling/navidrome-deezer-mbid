package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/metadata"
)

func wikiRelation(qid string) string {
	return fmt.Sprintf(`{"type":"wikidata","target-type":"url","url":{"resource":"https://www.wikidata.org/wiki/%s"}}`, qid)
}

func artistRecord(id, name string, relations ...string) string {
	return fmt.Sprintf(`{"id":%q,"name":%q,"relations":[%s]}`, id, name, strings.Join(relations, ","))
}

func wikiValue(value string) string {
	return fmt.Sprintf(`{"rank":"normal","mainsnak":{"datavalue":{"value":%q}}}`, value)
}

func wikiRecord(id, fields string) string {
	return fmt.Sprintf(`{"entities":{%q:{"id":%q,%s}}}`, id, id, fields)
}

func deezerPortraitFixture(id, slug string) string {
	return fmt.Sprintf(`{"id":%s,"picture_xl":"https://cdn-images.dzcdn.net/images/artist/%s/1000x1000.jpg"}`, id, slug)
}

func TestArtistIdentityRegressionCases(t *testing.T) {
	const (
		ado       = "e134b52f-2e9e-4734-9bc3-bea9648d1fa1"
		phantom   = "10527a74-4a9a-4d5a-9deb-96fb4242d90f"
		lana      = "3fa52c01-4985-407e-a6e0-784564cc52c7"
		natori    = "cad9e169-893d-4432-a23f-3aa16beb9f0e"
		nightmare = "61ac244d-3201-4c43-a234-f99d7166400e"
		ayase     = "4173073b-ae68-476a-a715-e22f1f43046d"
		yoasobi   = "df6c619f-4334-43e2-8b6a-4a32af1e4f85"
	)
	for _, tc := range []struct {
		name, display, mbid, relation, qid, wiki, image string
	}{
		{"9Lana unusual name", "9Lana", lana, "104", "", "", "104"},
		{"Natori Romanized tag", "natori", natori, "", "Q102", `"claims":{"P2722":[` + wikiValue("105") + `]}`, "105"},
		{"Nightmare ambiguous name", "Nightmare", nightmare, "106", "Q103", `"claims":{"P2722":[` + wikiValue("107") + `]}`, ""},
		{"Phantom Siita group", "ファントムシータ", phantom, "108", "Q104", `"claims":{"P2722":[` + wikiValue("108") + `]}`, "108"},
		{"Ayase cannot inherit YOASOBI", "Ayase", ayase, "", "Q105", `"claims":{"P434":[` + wikiValue(yoasobi) + `],"P2722":[` + wikiValue("109") + `]}`, ""},
		{"YOASOBI group", "YOASOBI", yoasobi, "109", "", "", "109"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Provider IDs and Wikidata items here are synthetic fixtures.
			relations := []string{`{"target-type":"artist","type":"member of band"}`}
			if tc.relation != "" {
				relations = append(relations, relation("https://www.deezer.com/artist/"+tc.relation))
			}
			fixtures := make(map[string]string)
			if tc.qid != "" {
				relations = append(relations, wikiRelation(tc.qid))
				fixtures[wikidataArtistURL(tc.qid)] = wikiRecord(tc.qid, tc.wiki)
			}
			name := tc.display
			if tc.mbid == natori {
				name = "なとり"
			}
			fixtures[mbURL(tc.mbid)] = artistRecord(tc.mbid, name, relations...)
			want := 0
			if tc.image != "" {
				want++
				fixtures[deezerEndpoint+tc.image] = deezerPortraitFixture(tc.image, "verified-artist")
			}
			result, err := fixtureAgent(t, fixtures).GetArtistImages(metadata.ArtistRequest{Name: tc.display, MBID: tc.mbid})
			if err != nil || len(result.Images) != want {
				t.Fatalf("portrait = %+v, %v", result, err)
			}
		})
	}
	t.Run("Ado illustration", func(t *testing.T) {
		a := fixtureAgent(t, map[string]string{
			mbURL(ado): artistRecord(ado, "Ado", relation("https://api.genius.com/artists/110")),
			geniusAPI + "/artists/110?text_format=plain": geniusFixtureProfile(110, "ado", "https://images.genius.com/illustrated-ado.webp"),
		})
		useGenius(t, a, "genius")
		result, err := a.GetArtistImages(metadata.ArtistRequest{MBID: ado, Name: "Ado"})
		if err != nil || len(result.Images) != 1 || !strings.Contains(result.Images[0].URL, "illustrated") {
			t.Fatalf("illustrated portrait = %+v, %v", result, err)
		}
	})
}

func TestSharedWikidataRedirectAndPreferredBiography(t *testing.T) {
	const source, canonical = "Q101", "Q102"
	snapshot := `{"redirects":[{"from":"Q101","to":"Q102"}],"entities":{"Q102":{"id":"Q102","claims":{"P434":[` +
		wikiValue(jpEve) + `],"P2722":[` + wikiValue("19") + `]},"sitelinks":{"enwiki":{"title":"Eve EN"},"plwiki":{"title":"Eve PL"}}}}}`
	a := fixtureAgent(t, map[string]string{
		mbURL(jpEve):              artistRecord(jpEve, "Eve", wikiRelation(source)),
		wikidataArtistURL(source): snapshot,
		deezerEndpoint + "19":     deezerPortraitFixture("19", "eve"),
	})
	a.config = func(key string) (string, bool) {
		if key == "biographyLanguages" {
			return `["pl","en"]`, true
		}
		return "", false
	}
	send, calls := a.send, 0
	a.send = func(req host.HTTPRequest) (*host.HTTPResponse, error) {
		if req.URL == wikidataArtistURL(source) {
			calls++
		}
		if strings.HasPrefix(req.URL, "https://pl.wikipedia.org/") && strings.Contains(req.URL, "titles=Eve+PL") {
			return &host.HTTPResponse{StatusCode: 200, Body: []byte(`{"query":{"pages":[{"title":"Eve PL","pageprops":{"wikibase_item":"Q102"},"extract":"Polski wstęp & źródło"}]}}`)}, nil
		}
		return send(req)
	}
	request := metadata.ArtistRequest{MBID: jpEve}
	if result, err := a.GetArtistImages(request); err != nil || len(result.Images) != 1 {
		t.Fatalf("artwork = %+v, %v", result, err)
	}
	if result, err := a.GetArtistBiography(request); err != nil ||
		!strings.Contains(result.Biography, "Polski wstęp &amp; źródło") || !strings.Contains(result.Biography, "CC BY-SA 4.0") {
		t.Fatalf("biography = %+v, %v", result, err)
	}
	if result, err := a.GetArtistURL(request); err != nil || result.URL != "https://www.deezer.com/artist/19" || calls != 1 {
		t.Fatalf("profile = %+v, %v, Wikidata calls = %d, target = %s", result, err, calls, canonical)
	}
}

func TestGeniusMusicBrainzRelationshipTakesPrecedence(t *testing.T) {
	const lyn = "7d858977-5361-491c-bacf-8cdeb2ebf7c7"
	const qid = "Q97031549"
	const direct = "https://genius.com/artists/Lyn"
	const other = "https://genius.com/artists/Lyn-inaizumi"
	for _, tc := range []struct {
		name  string
		urls  []string
		slug  string
		image string
	}{
		{"prefer the direct profile", []string{direct}, "Lyn", fixtureGeniusImage},
		{"use Wikidata when MusicBrainz has no link", nil, "Lyn-inaizumi", fixtureGeniusImage},
		{"reject two different direct profiles", []string{direct, other}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			relationships := []string{wikiRelation(qid)}
			for _, profileURL := range tc.urls {
				relationships = append(relationships, relation(profileURL))
			}
			fixtures := map[string]string{
				mbURL(lyn): artistRecord(lyn, "稲泉りん", relationships...),
				wikidataArtistURL(qid): wikiRecord(qid, `"claims":{"P434":[`+
					wikiValue(lyn)+`],"P2373":[`+wikiValue("Lyn-inaizumi")+`]}`),
			}
			if tc.slug != "" {
				query := strings.ReplaceAll(strings.ToLower(tc.slug), "-", "+")
				if tc.slug == "Lyn" {
					fixtures[geniusAPI+"/search?q=lyn"] = geniusFixtureSearch(geniusFixtureHit(123, "Unrelated-Lyn"))
					// Genius finds the linked profile under the Japanese
					// MusicBrainz name when the slug query misses.
					query = "%E7%A8%B2%E6%B3%89%E3%82%8A%E3%82%93"
				}
				fixtures[geniusAPI+"/search?q="+query] = geniusFixtureSearch(
					geniusFixtureHit(1122924, tc.slug), geniusFixtureHit(123, "Unrelated-Lyn"))
				fixtures[geniusAPI+"/artists/1122924?text_format=plain"] = geniusFixtureProfile(1122924, tc.slug, tc.image)
			}
			a := fixtureAgent(t, fixtures)
			useGenius(t, a, "genius")
			result, err := a.GetArtistImages(metadata.ArtistRequest{MBID: lyn, Name: "Lyn"})
			if err != nil {
				t.Fatal(err)
			}
			if tc.image == "" && len(result.Images) == 0 {
				return
			}
			if len(result.Images) != 1 || result.Images[0].URL != tc.image {
				t.Fatalf("images = %+v, want %q", result.Images, tc.image)
			}
		})
	}
}

func TestObsoleteWikidataGeniusSlugRequiresIndependentVideoEvidence(t *testing.T) {
	const qid = "Q101"
	for _, tc := range []struct {
		name   string
		direct bool
		cached string
		want   int
	}{
		{"use a verified recording match", false, `{"ID":"123","Slug":"current-profile"}`, 1},
		{"skip a name match without evidence", false, `{}`, 0},
		{"reject conflicting evidence", false, `{"Conflict":true}`, 0},
		{"keep the direct MusicBrainz link authoritative", true, `{"ID":"123","Slug":"current-profile"}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			relationships := []string{wikiRelation(qid)}
			if tc.direct {
				relationships = append(relationships, relation("https://genius.com/artists/Old-profile"))
			}
			a := fixtureAgent(t, map[string]string{
				mbURL(jpEve):                                 artistRecord(jpEve, "Old Profile", relationships...),
				wikidataArtistURL(qid):                       wikiRecord(qid, `"claims":{"P2373":[`+wikiValue("Old-profile")+`]}`),
				geniusAPI + "/search?q=old+profile":          geniusFixtureSearch(geniusFixtureHit(123, "Current-profile")),
				geniusAPI + "/artists/123?text_format=plain": geniusFixtureProfile(123, "Current-profile", fixtureGeniusImage),
			})
			useGenius(t, a, "genius")
			if err := a.set("v1:"+geniusRecordingKey(jpEve), []byte(tc.cached), 3600); err != nil {
				t.Fatal(err)
			}
			got, err := a.GetArtistImages(metadata.ArtistRequest{MBID: jpEve, Name: "Old Profile"})
			if err != nil || len(got.Images) != tc.want {
				t.Fatalf("images = %+v, %v, want %d", got, err, tc.want)
			}
		})
	}
}

func TestMusicBrainzArtistRedirect(t *testing.T) {
	a := fixtureAgent(t, map[string]string{
		mbURL(jpEve): artistRecord(jpEve, "Eve", relation("https://www.deezer.com/artist/19")),
	})
	send := a.send
	a.send = func(req host.HTTPRequest) (*host.HTTPResponse, error) {
		if req.URL == mbURL(usEve) {
			return &host.HTTPResponse{StatusCode: 301, Headers: map[string]string{"location": "/ws/2/artist/" + jpEve}}, nil
		}
		return send(req)
	}
	links, err := a.artistLinks(usEve)
	if err != nil || links.MBID != jpEve || links.Deezer != "19" {
		t.Fatalf("canonical artist = %+v, %v", links, err)
	}
}
