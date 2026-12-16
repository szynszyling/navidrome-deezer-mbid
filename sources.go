package main

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/navidrome/navidrome/plugins/pdk/go/metadata"
)

var (
	mbidPattern  = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	deezerPath   = regexp.MustCompile(`^/(?:[a-z]{2}(?:-[a-zA-Z]{2})?/)?artist/([1-9][0-9]{0,18})/?$`)
	wikidataPath = regexp.MustCompile(`^/(?:wiki|entity)/(Q[1-9][0-9]*)/?$`)
)

func normalizedMBID(raw string) string {
	id := strings.ToLower(strings.TrimSpace(raw))
	if !mbidPattern.MatchString(id) || id == "00000000-0000-0000-0000-000000000000" {
		return ""
	}
	return id
}

type artistLinks struct {
	Deezer   string
	Genius   geniusReference `json:",omitzero"`
	Wikidata string
	Name     string `json:",omitzero"`
	YouTube  string `json:",omitzero"`
}

type musicBrainzArtist struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Relations *[]struct {
		Type       string `json:"type"`
		TargetType string `json:"target-type"`
		Ended      bool   `json:"ended"`
		URL        struct {
			Resource string `json:"resource"`
		} `json:"url"`
	} `json:"relations"`
}

func singleID(ids []string) string {
	if len(ids) == 1 {
		return ids[0]
	}
	return ""
}

func (a *agent) artistLinks(rawMBID string) (artistLinks, error) {
	mbid := normalizedMBID(rawMBID)
	if mbid == "" {
		return artistLinks{}, nil
	}
	key := "mb:" + mbid
	// Older cache entries lack Genius relationships. Keep using them for
	// installations without Genius enabled.
	if a.geniusToken() != "" && slices.Contains(a.artworkProviders(), "genius") {
		key = "mb:genius-and-channel:" + mbid
	}
	return cacheValue(a, key, func() (artistLinks, time.Duration, error) {
		var record musicBrainzArtist
		found, err := a.fetch(musicBrainz, "https://musicbrainz.org/ws/2/artist/"+mbid+"?fmt=json&inc=url-rels", &record)
		if err != nil || !found {
			return artistLinks{}, day, err
		}
		if normalizedMBID(record.ID) != mbid || record.Relations == nil {
			return artistLinks{}, 0, retryLater(musicBrainz.name, time.Minute)
		}
		var deezerIDs, wikiIDs, channels []string
		var geniusLink geniusReference
		for _, relation := range *record.Relations {
			if relation.Ended || relation.TargetType != "url" {
				continue
			}
			u := trustedURL(relation.URL.Resource)
			if u == nil {
				continue
			}
			switch strings.ToLower(u.Host) {
			case "deezer.com", "www.deezer.com":
				if match := deezerPath.FindStringSubmatch(u.EscapedPath()); match != nil && !slices.Contains(deezerIDs, match[1]) {
					deezerIDs = append(deezerIDs, match[1])
				}
			case "wikidata.org", "www.wikidata.org":
				if match := wikidataPath.FindStringSubmatch(u.EscapedPath()); relation.Type == "wikidata" && match != nil && !slices.Contains(wikiIDs, match[1]) {
					wikiIDs = append(wikiIDs, match[1])
				}
			case "genius.com", "www.genius.com", "api.genius.com":
				geniusLink = geniusLink.merge(geniusRelationship(u))
			case "youtube.com", "www.youtube.com":
				id, ok := strings.CutPrefix(strings.TrimSuffix(u.Path, "/"), "/channel/")
				if relation.Type == "youtube" && ok && youtubeChannelPattern.MatchString(id) && !slices.Contains(channels, id) {
					channels = append(channels, id)
				}
			}
		}
		links := artistLinks{
			Deezer: singleID(deezerIDs), Genius: geniusLink, Wikidata: singleID(wikiIDs),
			Name: record.Name, YouTube: singleID(channels),
		}
		ttl := day
		if links.Deezer != "" && links.Wikidata != "" {
			ttl = 7 * day
		}
		return links, ttl, nil
	})
}

type deezerError struct {
	Code int `json:"code"`
}

func (a *agent) handleDeezerError(fault *deezerError) error {
	switch fault.Code {
	case 800: // DataException: no data for this ID.
		return nil
	case 4: // QuotaException, including HTTP 200 responses.
		return a.cooldown(deezer, time.Minute)
	default:
		return retryLater(deezer.name, time.Minute)
	}
}

func (a *agent) deezerImages(id string) ([]metadata.ImageInfo, error) {
	return cacheValue(a, "pictures:"+id, func() ([]metadata.ImageInfo, time.Duration, error) {
		var profile struct {
			ID     uint64       `json:"id"`
			XL     string       `json:"picture_xl"`
			Big    string       `json:"picture_big"`
			Medium string       `json:"picture_medium"`
			Small  string       `json:"picture_small"`
			Error  *deezerError `json:"error"`
		}
		found, err := a.fetch(deezer, "https://api.deezer.com/artist/"+id, &profile)
		if err != nil || !found {
			return nil, day, err
		}
		if profile.Error != nil {
			return nil, day, a.handleDeezerError(profile.Error)
		}
		if strconv.FormatUint(profile.ID, 10) != id {
			return nil, 0, retryLater(deezer.name, time.Minute)
		}
		var images []metadata.ImageInfo
		for _, candidate := range []metadata.ImageInfo{
			{URL: profile.XL, Size: 1000}, {URL: profile.Big, Size: 500},
			{URL: profile.Medium, Size: 250}, {URL: profile.Small, Size: 56},
		} {
			u := trustedURL(candidate.URL)
			if u == nil || u.Scheme != "https" || (u.Host != "dzcdn.net" && !strings.HasSuffix(u.Host, ".dzcdn.net")) {
				continue
			}
			parts := strings.Split(u.EscapedPath(), "/")
			if len(parts) != 5 || parts[1] != "images" || parts[2] != "artist" || parts[3] == "" || parts[4] == "" {
				continue
			}
			images = append(images, candidate)
		}
		return images, day, nil
	})
}

type deezerTrack struct {
	ID       uint64 `json:"id"`
	Title    string `json:"title"`
	ISRC     string `json:"isrc"`
	Duration uint32 `json:"duration"`
	Artist   struct {
		ID uint64 `json:"id"`
	} `json:"artist"`
}

func (a *agent) deezerTopSongs(id string) ([]deezerTrack, error) {
	return cacheValue(a, "top:"+id, func() ([]deezerTrack, time.Duration, error) {
		var response struct {
			Data  *[]deezerTrack `json:"data"`
			Error *deezerError   `json:"error"`
		}
		found, err := a.fetch(deezer, "https://api.deezer.com/artist/"+id+"/top?limit=50", &response)
		if err != nil || !found {
			return nil, day, err
		}
		if response.Error != nil {
			return nil, day, a.handleDeezerError(response.Error)
		}
		if response.Data == nil {
			return nil, 0, retryLater(deezer.name, time.Minute)
		}
		seen := map[uint64]bool{}
		var tracks []deezerTrack
		for _, track := range *response.Data {
			if track.ID == 0 || seen[track.ID] || track.Title == "" || strconv.FormatUint(track.Artist.ID, 10) != id || track.Duration > 4294967 {
				continue
			}
			seen[track.ID] = true
			tracks = append(tracks, track)
		}
		return tracks, day, nil
	})
}

func (a *agent) biography(qid string) (string, error) {
	return cacheValue(a, "bio:"+qid, func() (string, time.Duration, error) {
		var entityData struct {
			Entities map[string]struct {
				ID        string `json:"id"`
				Sitelinks map[string]struct {
					Title string `json:"title"`
				} `json:"sitelinks"`
			} `json:"entities"`
		}
		endpoint := "https://www.wikidata.org/wiki/Special:EntityData/" + qid + ".json"
		found, err := a.fetch(wikidata, endpoint, &entityData)
		if err != nil || !found {
			return "", day, err
		}
		entity, ok := entityData.Entities[qid]
		if !ok || entity.ID != qid {
			return "", 0, retryLater(wikidata.name, time.Minute)
		}
		for _, lang := range []string{"en", "ja"} {
			title := entity.Sitelinks[lang+"wiki"].Title
			if title == "" {
				continue
			}
			bio, err := a.wikipediaIntro(lang, title, qid)
			if err != nil || bio != "" {
				return bio, 7 * day, err
			}
		}
		return "", day, nil
	})
}

func (a *agent) wikipediaIntro(lang, title, qid string) (string, error) {
	site := "https://" + lang + ".wikipedia.org"
	params := url.Values{
		"action": {"query"}, "prop": {"extracts|pageprops"},
		"ppprop": {"wikibase_item|disambiguation"}, "exintro": {"1"}, "explaintext": {"1"},
		"format": {"json"}, "formatversion": {"2"}, "redirects": {"1"}, "titles": {title},
	}
	var response struct {
		Query *struct {
			Pages []struct {
				Title   string            `json:"title"`
				Extract string            `json:"extract"`
				Props   map[string]string `json:"pageprops"`
			} `json:"pages"`
		} `json:"query"`
	}
	wiki := service{wikipedia.name + "-" + lang, wikipedia.interval}
	found, err := a.fetch(wiki, site+"/w/api.php?"+params.Encode(), &response)
	if err != nil || !found {
		return "", err
	}
	if response.Query == nil {
		return "", retryLater(wikipedia.name, time.Minute)
	}
	for _, page := range response.Query.Pages {
		_, disambiguation := page.Props["disambiguation"]
		extract := strings.TrimSpace(page.Extract)
		if page.Props["wikibase_item"] == qid && !disambiguation && page.Title != "" && extract != "" {
			source := site + "/wiki/" + url.PathEscape(strings.ReplaceAll(page.Title, " ", "_"))
			return fmt.Sprintf(`%s <a href=%q>Wikipedia excerpt</a> (<a href="https://creativecommons.org/licenses/by-sa/4.0/">CC BY-SA 4.0</a>)`, html.EscapeString(extract), source), nil
		}
	}
	return "", nil
}
