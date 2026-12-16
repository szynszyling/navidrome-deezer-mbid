package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/metadata"
)

func TestBiographyPrefersLinkedGeniusBeforeSecondaryWikipedia(t *testing.T) {
	const lyn = "7d858977-5361-491c-bacf-8cdeb2ebf7c7"
	const qid = "Q97031549"
	for _, tc := range []struct {
		name, languages, description, want string
		englishWikipedia, linked, cached   bool
	}{
		{"prefer English Wikipedia", "", "English Genius biography", "English Wikipedia biography", true, true, false},
		{"try linked Genius next", "", "English Genius biography", "English Genius biography", false, true, false},
		{"reuse a verified recording match", "", "English Genius biography", "English Genius biography", false, false, true},
		{"keep Japanese when Genius is unverified", "", "English Genius biography", "Japanese Wikipedia biography", false, false, false},
		{"skip placeholder", "", "?", "Japanese Wikipedia biography", false, true, false},
		{"respect Japanese first", `["ja","en"]`, "English Genius biography", "Japanese Wikipedia biography", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wikipedia := `"jawiki":{"title":"Japanese article"}`
			if tc.englishWikipedia {
				wikipedia += `,"enwiki":{"title":"English article"}`
			}
			relationships := []string{wikiRelation(qid)}
			if tc.linked {
				relationships = append(relationships, relation("https://api.genius.com/artists/1122924"))
			}
			fixtures := map[string]string{
				mbURL(lyn):             artistRecord(lyn, "稲泉りん", relationships...),
				wikidataArtistURL(qid): wikiRecord(qid, `"sitelinks":{`+wikipedia+`}`),
				geniusAPI + "/artists/1122924?text_format=plain": fmt.Sprintf(
					`{"meta":{"status":200},"response":{"artist":{"id":1122924,"url":"https://genius.com/artists/Lyn","description":{"plain":%q}}}}`, tc.description),
			}
			a := fixtureAgent(t, fixtures)
			useGenius(t, a, "genius")
			if tc.cached {
				if err := a.set("v1:"+geniusRecordingKey(lyn), []byte(`{"ID":"1122924","Slug":"lyn"}`), 3600); err != nil {
					t.Fatal(err)
				}
			}
			config := a.config
			a.config = func(key string) (string, bool) {
				if key == "biographyLanguages" && tc.languages != "" {
					return tc.languages, true
				}
				return config(key)
			}
			send := a.send
			a.send = func(req host.HTTPRequest) (*host.HTTPResponse, error) {
				for _, article := range []string{"English", "Japanese"} {
					if strings.Contains(req.URL, "titles="+article+"+article") {
						body := fmt.Sprintf(`{"query":{"pages":[{"title":%q,"pageprops":{"wikibase_item":%q},"extract":%q}]}}`,
							article+" article", qid, article+" Wikipedia biography")
						return &host.HTTPResponse{StatusCode: 200, Body: []byte(body)}, nil
					}
				}
				return send(req)
			}
			got, err := a.GetArtistBiography(metadata.ArtistRequest{MBID: lyn, Name: "Lyn"})
			if err != nil || !strings.Contains(got.Biography, tc.want) {
				t.Fatalf("biography = %+v, %v, want %q", got, err, tc.want)
			}
		})
	}
}
