package main

import (
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var (
	youtubeChannelPattern = regexp.MustCompile(`^UC[A-Za-z0-9_-]{22}$`)
	musicVideoLabel       = regexp.MustCompile(`(?i)\bofficial music video\b|\[(?:official )?mv\]|ミュージックビデオ`)
	quotedVideoTitle      = regexp.MustCompile(`「([^」]+)」|『([^』]+)』|“([^”]+)”|"([^"]+)"`)
)

type channelVideo struct {
	ID    string
	Title string
}

func (a *agent) channelMusicVideos(channel string) ([]channelVideo, error) {
	return cacheValue(a, "youtube:music-videos:"+channel, func() ([]channelVideo, time.Duration, error) {
		var feed struct {
			XMLName xml.Name `xml:"http://www.w3.org/2005/Atom feed"`
			Channel string   `xml:"http://www.youtube.com/xml/schemas/2015 channelId"`
			Author  string   `xml:"author>uri"`
			Entries []struct {
				ID    string `xml:"http://www.youtube.com/xml/schemas/2015 videoId"`
				Title string `xml:"title"`
			} `xml:"entry"`
		}
		endpoint := "https://www.youtube.com/feeds/videos.xml?channel_id=" + channel
		found, err := a.fetchResponse(youtube, endpoint, "", "application/atom+xml", func(body []byte) error {
			return xml.Unmarshal(body, &feed)
		})
		if err != nil || !found {
			return nil, negativeTTL, err
		}
		if (feed.Channel != channel && "UC"+feed.Channel != channel) ||
			feed.Author != "https://www.youtube.com/channel/"+channel {
			return nil, 0, retryLater(youtube.name, time.Minute)
		}
		var videos []channelVideo
		for _, entry := range feed.Entries {
			// Official Artist Channels can include videos uploaded by their label or distributor.
			if !youtubeVideoPattern.MatchString(entry.ID) || !musicVideoLabel.MatchString(entry.Title) {
				continue
			}
			title := strings.TrimSpace(musicVideoLabel.ReplaceAllString(entry.Title, ""))
			if match := quotedVideoTitle.FindStringSubmatch(title); match != nil {
				title = strings.TrimSpace(strings.Join(match[1:], ""))
			}
			if title != "" && len(title) <= 400 {
				videos = append(videos, channelVideo{ID: entry.ID, Title: title})
			}
		}
		if len(videos) == 0 {
			return nil, negativeTTL, nil
		}
		return videos, day, nil
	})
}

func geniusChannelKey(channel, canonicalName, displayName string) string {
	return fmt.Sprintf("genius:channel-match:%s:%x", channel, sha256.Sum256([]byte(canonicalName+"\n"+displayName)))
}

func (a *agent) geniusFromChannel(channel, canonicalName, displayName, token string) (geniusReference, error) {
	return cacheValue(a, geniusChannelKey(channel, canonicalName, displayName), func() (geniusReference, time.Duration, error) {
		videos, err := a.channelMusicVideos(channel)
		if err != nil {
			return geniusReference{}, 0, err
		}
		for _, video := range videos[:min(2, len(videos))] {
			hits, err := a.geniusSearch(video.Title, token)
			if err != nil {
				return geniusReference{}, 0, err
			}
			var ref geniusReference
			for _, hit := range hits[:min(2, len(hits))] {
				if hit.Type != "song" || hit.Result.ID == 0 {
					continue
				}
				credit, err := a.geniusSongCredit(hit.Result.ID, token)
				if err != nil {
					return geniusReference{}, 0, err
				}
				if credit.matchesVideo([]string{video.ID}, canonicalName, displayName) {
					ref = ref.merge(credit.Artist)
				}
			}
			if ref != (geniusReference{}) {
				if ref.Conflict {
					return ref, negativeTTL, nil
				}
				return ref, day, nil
			}
		}
		return geniusReference{}, negativeTTL, nil
	})
}
