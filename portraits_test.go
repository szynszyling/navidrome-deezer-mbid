package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/navidrome/navidrome/plugins/pdk/go/metadata"
)

func TestCommonsPortraitIdentityAndSuitability(t *testing.T) {
	const file = "Artist portrait.jpg"
	const portrait = "https://upload.wikimedia.org/wikipedia/commons/1/12/Artist_portrait.jpg"
	const fallback = "https://cdn-images.dzcdn.net/images/artist/eve/1000x1000.jpg"
	for _, tc := range []struct {
		name, license, subject string
		width, height          int
		disabled               bool
		want                   string
	}{
		{"verified portrait", "Public domain", "Q21", 800, 900, false, portrait},
		{"different subject", "Public domain", "Q22", 800, 900, false, fallback},
		{"attribution required", "CC BY-SA 4.0", "Q21", 800, 900, false, fallback},
		{"wide banner", "Public domain", "Q21", 1800, 360, false, fallback},
		{"administrator disabled", "Public domain", "Q21", 800, 900, true, fallback},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commonsJSON := fmt.Sprintf(`{"query":{"pages":[{"pageid":101,"imageinfo":[{"mime":"image/jpeg","url":%q,"width":%d,"height":%d,"extmetadata":{"LicenseShortName":{"value":%q},"Copyrighted":{"value":"False"}}}]}]}}`, portrait, tc.width, tc.height, tc.license)
			subjectJSON := fmt.Sprintf(`{"entities":{"M101":{"id":"M101","statements":{"P180":[{"rank":"normal","mainsnak":{"datavalue":{"value":{"id":%q}}}}]}}}}`, tc.subject)
			fixtures := map[string]string{
				mbURL(jpEve):             artistRecord(jpEve, "Eve", wikiRelation("Q21"), relation("https://deezer.com/artist/19")),
				wikidataArtistURL("Q21"): wikiRecord("Q21", `"claims":{"P18":[`+wikiValue(file)+`]}`),
				deezerEndpoint + "19":    deezerPortraitFixture("19", "eve"),
			}
			if !tc.disabled {
				fixtures[commonsInfoURL(file)] = commonsJSON
			}
			if !tc.disabled && tc.license == "Public domain" && tc.width < 1000 {
				fixtures[commonsSubjectsURL("M101")] = subjectJSON
			}
			a := fixtureAgent(t, fixtures)
			if tc.disabled {
				a.config = func(key string) (string, bool) { return "false", key == "commonsArtwork" }
			}
			img, err := a.GetArtistImages(metadata.ArtistRequest{MBID: jpEve})
			if err != nil || len(img.Images) != 1 || img.Images[0].URL != tc.want {
				t.Fatalf("portrait = %+v, %v", img, err)
			}
		})
	}
}

func TestArtistOverrideIsScopedAndValidated(t *testing.T) {
	const overrideImage = "https://images.genius.com/administrator-portrait.png"
	a := fixtureAgent(t, map[string]string{
		mbURL(usEve): artistRecord(usEve, "Eve"),
		mbURL(jpEve): artistRecord(jpEve, "Eve", relation("https://www.deezer.com/artist/19")),
	})
	value := fmt.Sprintf(`[{"mbid":%q,"portraitUrl":%q,"deezerId":"29"}]`, strings.ToUpper(jpEve), overrideImage)
	a.config = func(key string) (string, bool) {
		if key == "artistOverrides" {
			return value, true
		}
		return "", false
	}
	request := metadata.ArtistRequest{MBID: jpEve}
	got, err := a.GetArtistImages(request)
	if err != nil || len(got.Images) != 1 || got.Images[0].URL != overrideImage {
		t.Fatalf("explicit portrait = %+v, %v", got, err)
	}
	other, err := a.GetArtistImages(metadata.ArtistRequest{MBID: usEve, Name: "Eve"})
	if err != nil || len(other.Images) != 0 {
		t.Fatalf("same-name artist inherited override = %+v, %v", other, err)
	}
	if link, err := a.GetArtistURL(request); err != nil || link.URL != "https://www.deezer.com/artist/29" {
		t.Fatalf("explicit provider ID = %+v, %v", link, err)
	}
	value = fmt.Sprintf(`[{"mbid":%q,"portraitUrl":"https://127.0.0.1/image.jpg","deezerId":"../1"}]`, jpEve)
	if link, err := a.GetArtistURL(request); err != nil || link.URL != "https://www.deezer.com/artist/19" {
		t.Fatalf("invalid override displaced linked artist = %+v, %v", link, err)
	}
	value = fmt.Sprintf(`[{"mbid":%q,"deezerId":"29"},{"mbid":%q,"deezerId":"39"}]`, jpEve, jpEve)
	if link, err := a.GetArtistURL(request); err != nil || link.URL != "https://www.deezer.com/artist/19" {
		t.Fatalf("duplicate override should be ignored = %+v, %v", link, err)
	}
}
