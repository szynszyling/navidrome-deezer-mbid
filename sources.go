package main

import (
	"errors"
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

const musicBrainzArtistAPI = "https://musicbrainz.org/ws/2/artist/"

type musicBrainzRedirect string

func (musicBrainzRedirect) Error() string { return "MusicBrainz artist redirected" }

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
	MBID, Name, Deezer, Wikidata, YouTube, Official, Commons string
	Genius                                                   geniusReference
	GeniusSupplemental                                       bool `json:"-"`
	Wikipedia                                                map[string]string
	DeezerConflict, YouTubeConflict, OfficialConflict        bool
	CommonsDirect, CommonsConflict                           bool
	SupplementError                                          error `json:"-"`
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

func (a *agent) musicBrainzLinks(rawMBID string) (artistLinks, error) {
	mbid := normalizedMBID(rawMBID)
	if mbid == "" {
		return artistLinks{}, nil
	}
	return loadCachedWithPrevious(a, "mb:identity-v2:"+mbid, a.claim, func() (artistLinks, time.Duration, error) {
		record, resolved, found, err := a.fetchMusicBrainzArtist(mbid)
		if err != nil || !found {
			return artistLinks{}, negativeTTL, err
		}
		if normalizedMBID(record.ID) != resolved || record.Relations == nil {
			return artistLinks{}, 0, retryLater(musicBrainz.name, time.Minute)
		}
		var deezerIDs, wikiIDs, channels, websites, images []string
		wikipedia := make(map[string][]string)
		var geniusLink geniusReference
		for _, relation := range *record.Relations {
			if relation.Ended || relation.TargetType != "url" {
				continue
			}
			u := trustedURL(relation.URL.Resource)
			if u == nil {
				continue
			}
			if relation.Type == "official homepage" {
				if website := officialURL(u); website != "" {
					websites = appendUnique(websites, website)
				}
			}
			if relation.Type == "wikipedia" {
				if lang, title := wikipediaTitle(u); title != "" {
					wikipedia[lang] = appendUnique(wikipedia[lang], title)
				}
			}
			if relation.Type == "image" && u.Hostname() == "commons.wikimedia.org" {
				if file, ok := strings.CutPrefix(u.Path, "/wiki/File:"); ok && validCommonsFile(file) {
					images = appendUnique(images, strings.ReplaceAll(file, "_", " "))
				}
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
			case "youtube.com", "www.youtube.com", "music.youtube.com":
				id, ok := strings.CutPrefix(strings.TrimSuffix(u.Path, "/"), "/channel/")
				if relation.Type == "youtube" && ok && youtubeChannelPattern.MatchString(id) && !slices.Contains(channels, id) {
					channels = append(channels, id)
				}
			}
		}
		links := artistLinks{
			MBID: resolved, Name: record.Name, Deezer: singleID(deezerIDs), Genius: geniusLink,
			Wikidata: singleID(wikiIDs), YouTube: singleID(channels), Official: singleID(websites),
			Wikipedia: make(map[string]string), DeezerConflict: len(deezerIDs) > 1,
			YouTubeConflict: len(channels) > 1, OfficialConflict: len(websites) > 1,
			Commons: singleID(images), CommonsDirect: len(images) == 1, CommonsConflict: len(images) > 1,
		}
		for lang, titles := range wikipedia {
			links.Wikipedia[lang] = singleID(titles)
		}
		ttl := negativeTTL
		if links.Deezer != "" || links.Wikidata != "" || links.Genius.ID != "" || links.Genius.Slug != "" ||
			links.YouTube != "" || links.Official != "" || links.Commons != "" || len(links.Wikipedia) != 0 {
			ttl = 7 * day
		}
		return links, ttl, nil
	}, func(links artistLinks) bool { return links.MBID != "" })
}

func (a *agent) fetchMusicBrainzArtist(id string) (musicBrainzArtist, string, bool, error) {
	// Cache the target separately so an alias lookup can resume if the host rate
	// limiter defers the second request.
	seen := []string{id}
	for len(seen) <= 3 {
		record, err := cacheValue(a, "mb:redirect-step:"+id, func() (musicBrainzArtistStep, time.Duration, error) {
			endpoint := musicBrainzArtistAPI + id + "?fmt=json&inc=url-rels"
			var data musicBrainzArtist
			found, err := a.fetch(musicBrainz, endpoint, &data)
			var redirect musicBrainzRedirect
			if errors.As(err, &redirect) {
				base, _ := url.Parse(endpoint)
				target, parseErr := base.Parse(string(redirect))
				if parseErr != nil || target.Scheme != "https" || target.Host != "musicbrainz.org" || target.User != nil {
					return musicBrainzArtistStep{}, 0, retryLater(musicBrainz.name, time.Minute)
				}
				prefix := "/ws/2/artist/"
				if strings.HasPrefix(target.Path, "/artist/") {
					prefix = "/artist/"
				}
				raw, ok := strings.CutPrefix(strings.TrimSuffix(target.Path, "/"), prefix)
				if next := normalizedMBID(raw); ok && next != "" {
					return musicBrainzArtistStep{Target: next}, day, nil
				}
				return musicBrainzArtistStep{}, 0, retryLater(musicBrainz.name, time.Minute)
			}
			if err != nil || !found {
				return musicBrainzArtistStep{}, 0, err
			}
			if data.Relations == nil || normalizedMBID(data.ID) != id {
				return musicBrainzArtistStep{}, 0, retryLater(musicBrainz.name, time.Minute)
			}
			return musicBrainzArtistStep{Artist: &data}, 0, nil
		})
		if err != nil {
			return musicBrainzArtist{}, "", false, err
		}
		if record.Artist != nil {
			return *record.Artist, id, true, nil
		}
		if record.Target == "" {
			return musicBrainzArtist{}, "", false, nil
		}
		if slices.Contains(seen, record.Target) {
			break
		}
		id = record.Target
		seen = append(seen, id)
	}
	return musicBrainzArtist{}, "", false, retryLater(musicBrainz.name, time.Minute)
}

type musicBrainzArtistStep struct {
	Target string
	Artist *musicBrainzArtist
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
	images, err := cacheWithPrevious(a, "pictures:"+id, func() ([]metadata.ImageInfo, time.Duration, error) {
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
			return nil, negativeTTL, err
		}
		if profile.Error != nil {
			return nil, negativeTTL, a.handleDeezerError(profile.Error)
		}
		if strconv.FormatUint(profile.ID, 10) != id {
			return nil, 0, retryLater(deezer.name, time.Minute)
		}
		var images []metadata.ImageInfo
		for _, candidate := range []metadata.ImageInfo{
			{URL: profile.XL, Size: 1000}, {URL: profile.Big, Size: 500},
			{URL: profile.Medium, Size: 250}, {URL: profile.Small, Size: 56},
		} {
			if deezerPortrait(candidate.URL) {
				images = append(images, candidate)
			}
		}
		if len(images) == 0 {
			a.trace("provider=Deezer outcome=rejected reason=no_suitable_portrait")
			return nil, negativeTTL, nil
		}
		return images, day, nil
	}, func(images []metadata.ImageInfo) bool { return len(images) > 0 })
	// Older releases cached URLs before the current suitability checks.
	return slices.DeleteFunc(images, func(image metadata.ImageInfo) bool { return !deezerPortrait(image.URL) }), err
}

func deezerPortrait(raw string) bool {
	u := portraitURL(raw)
	if u == nil || (u.Host != "dzcdn.net" && !strings.HasSuffix(u.Host, ".dzcdn.net")) {
		return false
	}
	parts := strings.Split(u.Path, "/")
	return len(parts) == 5 && parts[1] == "images" && parts[2] == "artist" &&
		parts[3] != "" && strings.Trim(parts[3], "0") != ""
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
	return cacheWithPrevious(a, "top:"+id, func() ([]deezerTrack, time.Duration, error) {
		var response struct {
			Data  *[]deezerTrack `json:"data"`
			Error *deezerError   `json:"error"`
		}
		found, err := a.fetch(deezer, "https://api.deezer.com/artist/"+id+"/top?limit=50", &response)
		if err != nil || !found {
			return nil, negativeTTL, err
		}
		if response.Error != nil {
			return nil, negativeTTL, a.handleDeezerError(response.Error)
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
		if len(tracks) == 0 {
			return nil, negativeTTL, nil
		}
		return tracks, day, nil
	}, func(tracks []deezerTrack) bool { return len(tracks) > 0 })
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
		sameSubject := page.Props["wikibase_item"] == qid
		if qid == "" {
			sameSubject = strings.ReplaceAll(page.Title, "_", " ") == strings.ReplaceAll(title, "_", " ")
		}
		if sameSubject && !disambiguation && page.Title != "" && extract != "" {
			source := wikipediaArticleURL(lang, page.Title)
			return fmt.Sprintf(`%s <a href=%q>Wikipedia excerpt</a> (<a href="https://creativecommons.org/licenses/by-sa/4.0/">CC BY-SA 4.0</a>)`, html.EscapeString(extract), source), nil
		}
	}
	return "", nil
}
