package main

import (
	"encoding/json"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

var (
	qidPattern = regexp.MustCompile(`^Q[1-9][0-9]*$`)
	wikiCode   = regexp.MustCompile(`^[a-z]{2,3}(?:-[a-z0-9]{2,8}){0,2}$`)
)

func appendUnique(values []string, value string) []string {
	if slices.Contains(values, value) {
		return values
	}
	return append(values, value)
}

func officialURL(u *url.URL) string {
	if u == nil || u.Scheme != "https" || !strings.Contains(u.Host, ".") || net.ParseIP(u.Host) != nil ||
		strings.HasSuffix(strings.ToLower(u.Host), ".local") {
		return ""
	}
	normalized := *u
	normalized.Host = strings.ToLower(normalized.Host)
	normalized.Fragment = ""
	if normalized.Path == "" {
		normalized.Path = "/"
	}
	return normalized.String()
}

func wikipediaTitle(u *url.URL) (string, string) {
	lang, ok := strings.CutSuffix(strings.ToLower(u.Host), ".wikipedia.org")
	title, article := strings.CutPrefix(u.Path, "/wiki/")
	if !ok || !wikiCode.MatchString(lang) || !article || title == "" || strings.Contains(title, ":") {
		return "", ""
	}
	return lang, strings.ReplaceAll(title, "_", " ")
}

type wikidataClaim struct {
	Rank string `json:"rank"`
	Snak struct {
		Value struct {
			Value json.RawMessage `json:"value"`
		} `json:"datavalue"`
	} `json:"mainsnak"`
}

type wikidataArtist struct {
	ID        string
	MBIDs     []string
	Deezer    []string
	Genius    geniusReference
	Channels  []string
	Official  []string
	Images    []string
	Wikipedia map[string]string
}

func wikidataArtistURL(qid string) string {
	query := url.Values{"action": {"wbgetentities"}, "ids": {qid}, "props": {"claims|sitelinks"}, "redirects": {"yes"}, "format": {"json"}}
	return "https://www.wikidata.org/w/api.php?" + query.Encode()
}

func (a *agent) wikidataArtist(qid string) (wikidataArtist, error) {
	return loadCachedWithPrevious(a, "wikidata:artist:"+qid, a.claim, func() (wikidataArtist, time.Duration, error) {
		var record struct {
			Redirects []struct{ From, To string }
			Entities  map[string]struct {
				ID        string
				Missing   json.RawMessage
				Claims    map[string][]wikidataClaim
				Sitelinks map[string]struct{ Title string }
			}
		}
		found, err := a.fetch(wikidata, wikidataArtistURL(qid), &record)
		if err != nil || !found {
			return wikidataArtist{}, negativeTTL, err
		}
		resolved := qid
		for _, redirect := range record.Redirects {
			if redirect.From == resolved && qidPattern.MatchString(redirect.To) {
				resolved = redirect.To
			}
		}
		entity, ok := record.Entities[resolved]
		if ok && entity.Missing != nil {
			return wikidataArtist{}, negativeTTL, nil
		}
		if !ok || entity.ID != resolved {
			return wikidataArtist{}, 0, retryLater(wikidata.name, time.Minute)
		}
		result := wikidataArtist{ID: resolved, Wikipedia: make(map[string]string)}
		for site, link := range entity.Sitelinks {
			if lang, ok := strings.CutSuffix(strings.ReplaceAll(site, "_", "-"), "wiki"); ok && wikiCode.MatchString(lang) && link.Title != "" {
				result.Wikipedia[lang] = link.Title
			}
		}
		for property, claims := range entity.Claims {
			switch property {
			case "P434", "P2722", "P6351", "P2373", "P2397", "P856", "P18":
			default:
				continue
			}
			for _, claim := range claims {
				var value string
				if claim.Rank == "deprecated" || json.Unmarshal(claim.Snak.Value.Value, &value) != nil {
					continue
				}
				switch property {
				case "P434":
					if id := normalizedMBID(value); id != "" {
						result.MBIDs = appendUnique(result.MBIDs, id)
					}
				case "P2722":
					if validGeniusID(value) {
						result.Deezer = appendUnique(result.Deezer, value)
					}
				case "P6351":
					if validGeniusID(value) {
						result.Genius = result.Genius.merge(geniusReference{ID: value})
					}
				case "P2373":
					if slug := normalizedGeniusSlug(value); slug != "" {
						result.Genius = result.Genius.merge(geniusReference{Slug: slug})
					}
				case "P2397":
					if youtubeChannelPattern.MatchString(value) {
						result.Channels = appendUnique(result.Channels, value)
					}
				case "P856":
					if site := officialURL(trustedURL(value)); site != "" {
						result.Official = appendUnique(result.Official, site)
					}
				case "P18":
					if validCommonsFile(value) {
						result.Images = appendUnique(result.Images, strings.ReplaceAll(value, "_", " "))
					}
				}
			}
		}
		return result, 7 * day, nil
	}, func(artist wikidataArtist) bool { return artist.ID != "" })
}

func mergeIdentifier(direct string, conflict bool, related []string) (string, bool) {
	if conflict || len(related) > 1 || (len(related) == 1 && direct != "" && direct != related[0]) {
		return "", true
	}
	if direct != "" {
		return direct, false
	}
	return singleID(related), false
}

func (a *agent) artistLinks(rawMBID string) (links artistLinks, err error) {
	links, err = a.musicBrainzLinks(rawMBID)
	defer func() {
		if links.MBID == "" {
			a.trace("outcome=unresolved reason=missing_or_unverified_mbid")
			return
		}
		override := a.artistOverride(normalizedMBID(rawMBID))
		if override.DeezerID != "" {
			links.Deezer, links.DeezerConflict = override.DeezerID, false
		}
		if override.GeniusID != "" {
			links.Genius = geniusReference{ID: override.GeniusID}
			links.GeniusSupplemental = false
		}
		a.trace("effective_mbid=%s deezer=%q genius_id=%q genius_slug=%q wikidata=%q youtube=%q",
			links.MBID, links.Deezer, links.Genius.ID, links.Genius.Slug, links.Wikidata, links.YouTube)
		if links.DeezerConflict || links.Genius.Conflict || links.YouTubeConflict || links.CommonsConflict {
			a.trace("outcome=rejected reason=conflicting_identity deezer=%t genius=%t youtube=%t commons=%t",
				links.DeezerConflict, links.Genius.Conflict, links.YouTubeConflict, links.CommonsConflict)
		}
	}()
	if err != nil || links.Wikidata == "" {
		return links, err
	}
	entity, err := a.wikidataArtist(links.Wikidata)
	if err != nil {
		links.SupplementError = err
		return links, nil
	}
	if entity.ID == "" || (len(entity.MBIDs) > 0 && !slices.Contains(entity.MBIDs, links.MBID) &&
		!slices.Contains(entity.MBIDs, normalizedMBID(rawMBID))) {
		a.trace("provider=Wikidata outcome=rejected reason=missing_or_mismatched_entity id=%s", links.Wikidata)
		links.Wikidata = ""
		return links, nil
	}
	links.Wikidata = entity.ID
	for lang, title := range entity.Wikipedia {
		if links.Wikipedia == nil {
			links.Wikipedia = make(map[string]string)
		}
		links.Wikipedia[lang] = title
	}
	// Shared Wikidata items can describe several MusicBrainz personas. Their
	// sitelinks still describe the linked subject, but catalog IDs may be persona-specific.
	if len(entity.MBIDs) <= 1 {
		links.Commons, links.CommonsConflict = mergeIdentifier(links.Commons, links.CommonsConflict, entity.Images)
		links.Deezer, links.DeezerConflict = mergeIdentifier(links.Deezer, links.DeezerConflict, entity.Deezer)
		// A Genius profile linked directly to this MBID is more specific
		// than a claim on the linked Wikidata item. Keep the whole direct
		// reference so a Wikidata ID cannot steer an exact MusicBrainz slug.
		if links.Genius == (geniusReference{}) {
			links.Genius = entity.Genius
			links.GeniusSupplemental = entity.Genius != (geniusReference{})
		} else if links.Genius.merge(entity.Genius).Conflict && !links.Genius.Conflict {
			a.trace("provider=Genius outcome=ignored reason=musicbrainz_link_takes_precedence source=Wikidata")
		}
		links.YouTube, links.YouTubeConflict = mergeIdentifier(links.YouTube, links.YouTubeConflict, entity.Channels)
		links.Official, links.OfficialConflict = mergeIdentifier(links.Official, links.OfficialConflict, entity.Official)
	}
	return links, nil
}
