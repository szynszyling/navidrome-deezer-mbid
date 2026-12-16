package main

import (
	"fmt"
	"testing"

	"github.com/navidrome/navidrome/plugins/pdk/go/metadata"
)

func TestGeniusChannelFallback(t *testing.T) {
	const mbid = "65de79f8-5a72-48d9-997b-5739aa5fcf10"
	const channel = "UCC0HORqqyNRQkAB_GW1aWCw"
	const video = "offwZL8To7o"
	for _, tc := range []struct {
		name, feedChannel, creditedName, linkedVideo string
		want                                         int
	}{
		{"verified merged artist channel", channel[2:], "KUROMI", video, 1},
		{"wrong video", channel, "KUROMI", "HTxwOxFt5d4", 0},
		{"different credit", channel, "Another artist", video, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			feed := fmt.Sprintf(`<feed xmlns="http://www.w3.org/2005/Atom" xmlns:yt="http://www.youtube.com/xml/schemas/2015"><yt:channelId>%s</yt:channelId><author><uri>https://www.youtube.com/channel/%s</uri></author><entry><yt:channelId>UCL0b5Cb1YpXgIH5Ox2RoWwg</yt:channelId><yt:videoId>%s</yt:videoId><title>KUROMI 「WANNA BE KUROMI」Official Music Video</title></entry></feed>`, tc.feedChannel, channel, video)
			artist := fmt.Sprintf(`{"id":2944532,"name":%q,"url":"https://genius.com/artists/Kuromi"}`, tc.creditedName)
			a := fixtureAgent(t, map[string]string{
				mbURL(mbid): fmt.Sprintf(`{"id":%q,"name":"クロミ","relations":[{"type":"youtube","target-type":"url","url":{"resource":"https://www.youtube.com/channel/%s"}}]}`, mbid, channel),
				"https://musicbrainz.org/ws/2/recording?artist=" + mbid + "&fmt=json&inc=artist-credits%2Burl-rels&limit=100": `{"recordings":[]}`,
				"https://www.youtube.com/feeds/videos.xml?channel_id=" + channel:                                              feed,
				geniusAPI + "/search?q=WANNA+BE+KUROMI":                                                                       geniusFixtureSearch(`{"type":"song","result":{"id":17}}`),
				geniusAPI + "/songs/17":                                                                                       fmt.Sprintf(`{"meta":{"status":200},"response":{"song":{"id":17,"primary_artist":%s,"primary_artists":[%s],"media":[{"provider":"youtube","url":"https://youtu.be/%s"}]}}}`, artist, artist, tc.linkedVideo),
				geniusAPI + "/artists/2944532?text_format=plain":                                                              geniusFixtureProfile(2944532, "Kuromi", fixtureGeniusImage),
			})
			useGenius(t, a, "genius")
			result, err := a.GetArtistImages(metadata.ArtistRequest{MBID: mbid, Name: "KUROMI"})
			if err != nil || len(result.Images) != tc.want {
				t.Fatalf("channel artwork = %+v, %v", result, err)
			}
		})
	}
}
