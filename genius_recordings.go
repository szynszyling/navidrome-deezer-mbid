package main

import (
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var youtubeVideoPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

func youtubeVideoID(raw string) string {
	u := trustedURL(raw)
	if u == nil {
		return ""
	}
	var id string
	switch strings.ToLower(u.Host) {
	case "youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com":
		if u.Path == "/watch" && len(u.Query()["v"]) == 1 {
			id = u.Query().Get("v")
		}
	case "youtu.be":
		id = strings.TrimPrefix(u.Path, "/")
	}
	if youtubeVideoPattern.MatchString(id) {
		return id
	}
	return ""
}

type recordingVideos struct {
	Title string
	Video bool
	IDs   []string
}

func (a *agent) recordingVideos(mbid string) ([]recordingVideos, error) {
	return cacheValue(a, "mb:recording-videos:"+mbid, func() ([]recordingVideos, time.Duration, error) {
		query := url.Values{"artist": {mbid}, "fmt": {"json"}, "inc": {"artist-credits+url-rels"}, "limit": {"100"}}
		var response struct {
			Recordings []struct {
				Title   string `json:"title"`
				Video   bool   `json:"video"`
				Credits []struct {
					Artist struct {
						ID string `json:"id"`
					} `json:"artist"`
				} `json:"artist-credit"`
				Relations []struct {
					Ended bool `json:"ended"`
					URL   struct {
						Resource string `json:"resource"`
					} `json:"url"`
				} `json:"relations"`
			} `json:"recordings"`
		}
		found, err := a.fetch(musicBrainz, "https://musicbrainz.org/ws/2/recording?"+query.Encode(), &response)
		if err != nil || !found {
			return nil, negativeTTL, err
		}
		if response.Recordings == nil {
			return nil, 0, retryLater(musicBrainz.name, time.Minute)
		}
		var eligible []recordingVideos
		for _, recording := range response.Recordings {
			title := strings.TrimSpace(recording.Title)
			if title == "" || len(title) > 400 || len(recording.Credits) != 1 || normalizedMBID(recording.Credits[0].Artist.ID) != mbid {
				continue
			}
			var ids []string
			for _, relation := range recording.Relations {
				id := youtubeVideoID(relation.URL.Resource)
				if !relation.Ended && id != "" && !slices.Contains(ids, id) {
					ids = append(ids, id)
				}
			}
			if len(ids) != 0 {
				eligible = append(eligible, recordingVideos{Title: title, Video: recording.Video, IDs: ids})
			}
		}
		slices.SortStableFunc(eligible, func(left, right recordingVideos) int {
			if left.Video == right.Video {
				return 0
			}
			if left.Video {
				return -1
			}
			return 1
		})
		if len(eligible) == 0 {
			return nil, negativeTTL, nil
		}
		return eligible, day, nil
	})
}

func geniusRecordingKey(mbid string) string {
	return "genius:recording-match:" + mbid
}

func (a *agent) geniusFromRecordings(mbid, name, token string) (geniusReference, error) {
	return cacheValue(a, geniusRecordingKey(mbid), func() (geniusReference, time.Duration, error) {
		recordings, err := a.recordingVideos(mbid)
		if err != nil {
			return geniusReference{}, 0, err
		}
		var ref geniusReference
		for _, recording := range recordings[:min(len(recordings), 3)] {
			hits, err := a.geniusSearch(recording.Title+" "+name, token)
			if err != nil {
				return geniusReference{}, 0, err
			}
			// Titles narrow the search. Only a shared video and matching sole credits identify an artist.
			attempts := 0
			for _, hit := range hits {
				if hit.Type != "song" || hit.Result.ID == 0 || !geniusCandidateLabel(recording.Title, hit.Result.Title) {
					continue
				}
				if attempts == 2 {
					break
				}
				attempts++
				match, err := a.geniusVideoCredit(hit.Result.ID, recording.IDs, name, token)
				if err != nil {
					return geniusReference{}, 0, err
				}
				ref = ref.merge(match)
				if ref.Conflict {
					return ref, negativeTTL, nil
				}
			}
		}
		if ref.ID == "" {
			return ref, negativeTTL, nil
		}
		return ref, day, nil
	})
}

func geniusCandidateLabel(recordingTitle, songTitle string) bool {
	normalize := func(title string) string {
		return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(title), "’", "'"))
	}
	recording, song := normalize(recordingTitle), normalize(songTitle)
	return song == recording || strings.HasPrefix(song, recording+" (")
}

func (a *agent) geniusVideoCredit(id uint64, videoIDs []string, artistName, token string) (geniusReference, error) {
	credit, err := a.geniusSongCredit(id, token)
	if err != nil || !credit.matchesVideo(videoIDs, artistName) {
		return geniusReference{}, err
	}
	return credit.Artist, nil
}

type geniusRecordingCredit struct {
	Artist   geniusReference
	Name     string
	VideoIDs []string
}

func (credit geniusRecordingCredit) matchesVideo(videoIDs []string, names ...string) bool {
	if credit.Artist.ID == "" {
		return false
	}
	matchName := slices.ContainsFunc(names, func(name string) bool {
		return strings.TrimSpace(name) != "" && geniusCandidateLabel(name, credit.Name)
	})
	return matchName && slices.ContainsFunc(credit.VideoIDs, func(id string) bool { return slices.Contains(videoIDs, id) })
}

func (a *agent) geniusSongCredit(id uint64, token string) (geniusRecordingCredit, error) {
	key := strconv.FormatUint(id, 10)
	return cacheValue(a, "genius:song-credit:"+key, func() (geniusRecordingCredit, time.Duration, error) {
		var response struct {
			Meta     geniusMeta `json:"meta"`
			Response struct {
				Song struct {
					ID      uint64         `json:"id"`
					Primary geniusArtist   `json:"primary_artist"`
					Artists []geniusArtist `json:"primary_artists"`
					Media   []struct {
						Provider string `json:"provider"`
						URL      string `json:"url"`
					} `json:"media"`
				} `json:"song"`
			} `json:"response"`
		}
		found, err := a.fetchJSON(genius, geniusAPI+"/songs/"+key, token, &response)
		if err != nil || !found {
			return geniusRecordingCredit{}, day, err
		}
		if response.Meta.Status != 200 {
			return geniusRecordingCredit{}, 0, a.geniusAPIError(response.Meta.Status)
		}
		song := response.Response.Song
		if song.ID != id {
			return geniusRecordingCredit{}, 0, retryLater(genius.name, time.Minute)
		}
		if song.Primary.ID == 0 || len(song.Artists) != 1 || song.Artists[0].ID != song.Primary.ID {
			return geniusRecordingCredit{}, negativeTTL, nil
		}
		u := trustedURL(song.Primary.URL)
		if u == nil {
			return geniusRecordingCredit{}, day, nil
		}
		slug := geniusRelationship(u).Slug
		if slug == "" {
			return geniusRecordingCredit{}, day, nil
		}
		credit := geniusRecordingCredit{
			Artist: geniusReference{ID: strconv.FormatUint(song.Primary.ID, 10), Slug: slug},
			Name:   song.Primary.Name,
		}
		for _, medium := range song.Media {
			if video := youtubeVideoID(medium.URL); medium.Provider == "youtube" && video != "" && !slices.Contains(credit.VideoIDs, video) {
				credit.VideoIDs = append(credit.VideoIDs, video)
			}
		}
		return credit, day, nil
	})
}
