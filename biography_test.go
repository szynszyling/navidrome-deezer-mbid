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
		englishWikipedia                   bool
	}{
		{"prefer English Wikipedia", "", "English Genius biography", "English Wikipedia biography", true},
		{"try linked Genius next", "", "English Genius biography", "English Genius biography", false},
		{"skip placeholder", "", "?", "Japanese Wikipedia biography", false},
		{"respect Japanese first", `["ja","en"]`, "English Genius biography", "Japanese Wikipedia biography", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wikipedia := `"jawiki":{"title":"Japanese article"}`
			if tc.englishWikipedia {
				wikipedia += `,"enwiki":{"title":"English article"}`
			}
			fixtures := map[string]string{
				mbURL(lyn):             artistRecord(lyn, "稲泉りん", wikiRelation(qid), relation("https://api.genius.com/artists/1122924")),
				wikidataArtistURL(qid): wikiRecord(qid, `"sitelinks":{`+wikipedia+`}`),
				geniusAPI + "/artists/1122924?text_format=plain": fmt.Sprintf(
					`{"meta":{"status":200},"response":{"artist":{"id":1122924,"url":"https://genius.com/artists/Lyn","description":{"plain":%q}}}}`, tc.description),
			}
			a := fixtureAgent(t, fixtures)
			useGenius(t, a, "genius")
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
