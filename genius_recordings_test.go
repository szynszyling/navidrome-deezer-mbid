package main

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/navidrome/navidrome/plugins/pdk/go/metadata"
)

func TestGeniusRecordingFallback(t *testing.T) {
	for _, tc := range []struct {
		name, mbid, title, video, slug string
		profile, song                  int
	}{
		{"原口沙輔", "d8eefa62-4f62-4e44-8546-074b6067acac", "人マニア", "HTxwOxFt5d4", "Sasuke-haraguchi", 3629664, 9417276},
		{"SAMURAI", "86483008-7206-49f6-8094-1d20cd264c22", "Chippin’ In", "Igq3d6XA75Y", "Samurai-cyberpunk", 2067285, 4632559},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mbEndpoint := "https://musicbrainz.org/ws/2/recording?artist=" + tc.mbid + "&fmt=json&inc=artist-credits%2Burl-rels&limit=100"
			searchEndpoint := geniusAPI + "/search?q=" + url.QueryEscape(tc.title+" "+tc.name)
			songEndpoint := fmt.Sprintf("%s/songs/%d", geniusAPI, tc.song)
			profileEndpoint := fmt.Sprintf("%s/artists/%d?text_format=plain", geniusAPI, tc.profile)
			artist := fmt.Sprintf(`{"id":%d,"name":%q,"url":%q}`, tc.profile, tc.name+" (annotation)", "https://genius.com/artists/"+tc.slug)
			hit := fmt.Sprintf(`{"type":"song","result":{"id":%d,"title":%q}}`, tc.song, tc.title+" (annotation)")
			wrongHit := fmt.Sprintf(`{"type":"song","result":{"id":1,"title":%q}}`, tc.title)
			fixtures := map[string]string{
				mbURL(tc.mbid):         fmt.Sprintf(`{"id":%q,"name":%q,"relations":[]}`, tc.mbid, tc.name),
				mbEndpoint:             fmt.Sprintf(`{"recordings":[{"title":%q,"video":true,"artist-credit":[{"artist":{"id":%q}}],"relations":[{"url":{"resource":%q}}]}]}`, tc.title, tc.mbid, "https://music.youtube.com/watch?v="+tc.video),
				searchEndpoint:         geniusFixtureSearch(wrongHit, hit),
				geniusAPI + "/songs/1": `{"meta":{"status":200},"response":{"song":{"id":1,"primary_artist":{"id":837,"name":"` + tc.name + `","url":"https://genius.com/artists/Other"},"primary_artists":[{"id":837}],"media":[{"provider":"youtube","url":"https://youtu.be/Q1234567890"}]}}}`,
				songEndpoint:           fmt.Sprintf(`{"meta":{"status":200},"response":{"song":{"id":%d,"primary_artist":%s,"primary_artists":[%s],"media":[{"provider":"youtube","url":%q}]}}}`, tc.song, artist, artist, "https://youtu.be/"+tc.video),
				profileEndpoint:        fmt.Sprintf(`{"meta":{"status":200},"response":{"artist":{"id":%d,"url":%q,"image_url":%q,"description":{"plain":"Biography <unsafe>"}}}}`, tc.profile, "https://genius.com/artists/"+tc.slug, fixtureGeniusImage),
			}
			a := fixtureAgent(t, fixtures)
			useGenius(t, a, "genius")
			request := metadata.ArtistRequest{MBID: tc.mbid, Name: "local display name"}
			images, err := a.GetArtistImages(request)
			if err != nil || len(images.Images) != 1 || images.Images[0].URL != fixtureGeniusImage {
				t.Fatalf("image = %+v, %v", images, err)
			}
			limited := fixtureAgent(t, fixtures)
			useGenius(t, limited, "genius")
			calls := 0
			limited.admit = func(provider service) error {
				if provider == genius {
					calls++
					if calls > 1 {
						return retryLater(genius.name, time.Second)
					}
				}
				return nil
			}
			for range 4 {
				calls = 0
				images, err = limited.GetArtistImages(request)
				if err == nil {
					break
				}
			}
			if err != nil || len(images.Images) != 1 || images.Images[0].URL != fixtureGeniusImage {
				t.Fatalf("recording lookup after retries = %+v, %v", images, err)
			}
			fixtures[geniusAPI+"/songs/1"] = strings.ReplaceAll(fixtures[geniusAPI+"/songs/1"], "Q1234567890", tc.video)
			conflicting := fixtureAgent(t, fixtures)
			useGenius(t, conflicting, "genius")
			images, err = conflicting.GetArtistImages(request)
			if err != nil || len(images.Images) != 0 {
				t.Fatalf("conflicting credits should yield no image: %+v, %v", images, err)
			}
			clear(fixtures)
			bio, err := a.GetArtistBiography(request)
			if err != nil || !strings.Contains(bio.Biography, "Biography &lt;unsafe&gt;") {
				t.Fatalf("cached biography = %+v, %v", bio, err)
			}
		})
	}
}

func TestGeniusRecordingCreditRejectsAmbiguousOrUntrustedResults(t *testing.T) {
	const profile = `{"id":123,"name":"Eve","url":"https://genius.com/artists/Eve"}`
	const video = "HTxwOxFt5d4"
	for _, tc := range []struct{ name, credits, mediaURL, expectedArtist string }{
		{"joint credit", profile + `,{"id":837}`, "https://youtu.be/" + video, "Eve"},
		{"different artist", profile, "https://youtu.be/" + video, "Another artist"},
		{"different video", profile, "https://youtu.be/JdWlFOKNTQ4", "Eve"},
		{"untrusted video host", profile, "https://youtu.be.example.net/" + video, "Eve"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := fixtureAgent(t, map[string]string{
				geniusAPI + "/songs/12": fmt.Sprintf(`{"meta":{"status":200},"response":{"song":{"id":12,"primary_artist":%s,"primary_artists":[%s],"media":[{"provider":"youtube","url":%q}]}}}`, profile, tc.credits, tc.mediaURL),
			})
			useGenius(t, a, "genius")
			ref, err := a.geniusVideoCredit(12, []string{video}, tc.expectedArtist, fixtureGeniusToken)
			if err != nil || ref != (geniusReference{}) {
				t.Fatalf("unverified credit = %+v, %v", ref, err)
			}
		})
	}
}
