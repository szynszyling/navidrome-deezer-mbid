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
			return wikidataArtist{}, 0, invalidResponse(wikidata)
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
			switch {
			case strings.TrimSpace(rawMBID) == "":
				a.trace("Skipped lookup because Navidrome supplied no MusicBrainz artist ID.")
			case normalizedMBID(rawMBID) == "":
				a.trace("Skipped lookup because Navidrome supplied an invalid MusicBrainz artist ID.")
			case err != nil:
				a.trace("Could not verify the MusicBrainz artist ID. %s", lookupMessage(err))
			default:
				a.trace("MusicBrainz has no artist record for this ID.")
			}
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
		if !a.diagnostics {
			return
		}
		var identifiers, conflicts []string
		for _, entry := range []struct {
			label, id string
		}{
			{"Deezer artist", links.Deezer}, {"Genius artist", links.Genius.ID},
			{"Genius profile", links.Genius.Slug}, {"Wikidata item", links.Wikidata},
			{"YouTube channel", links.YouTube},
		} {
			if entry.id != "" {
				identifiers = append(identifiers, entry.label+" "+entry.id)
			}
		}
		if len(identifiers) == 0 {
			a.trace("Verified MusicBrainz artist %s.", links.MBID)
		} else {
			a.trace("Verified MusicBrainz artist %s with links to %s.", links.MBID, strings.Join(identifiers, ", "))
		}
		for _, entry := range []struct {
			label    string
			conflict bool
		}{
			{"Deezer", links.DeezerConflict}, {"Genius", links.Genius.Conflict},
			{"YouTube", links.YouTubeConflict}, {"Wikimedia Commons", links.CommonsConflict},
			{"official website", links.OfficialConflict},
		} {
			if entry.conflict {
				conflicts = append(conflicts, entry.label)
			}
		}
		if len(conflicts) > 0 {
			a.trace("Skipped conflicting artist links for %s.", strings.Join(conflicts, ", "))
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
	if entity.ID == "" {
		a.trace("The linked Wikidata item %s is missing.", links.Wikidata)
		links.Wikidata = ""
		return links, nil
	}
	if len(entity.MBIDs) > 0 && !slices.Contains(entity.MBIDs, links.MBID) &&
		!slices.Contains(entity.MBIDs, normalizedMBID(rawMBID)) {
		a.trace("Skipped Wikidata item %s because it links to a different MusicBrainz artist.", links.Wikidata)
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
			a.trace("Used the direct MusicBrainz link after Wikidata supplied a conflicting Genius profile.")
		}
		links.YouTube, links.YouTubeConflict = mergeIdentifier(links.YouTube, links.YouTubeConflict, entity.Channels)
		links.Official, links.OfficialConflict = mergeIdentifier(links.Official, links.OfficialConflict, entity.Official)
	}
	return links, nil
}
