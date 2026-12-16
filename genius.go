package main

import (
	"crypto/sha256"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const geniusAPI = "https://api.genius.com"

type geniusReference struct {
	ID       string
	Slug     string
	Conflict bool
}

func (r geniusReference) merge(other geniusReference) geniusReference {
	if r.Conflict || other.Conflict ||
		(r.ID != "" && other.ID != "" && r.ID != other.ID) ||
		(r.Slug != "" && other.Slug != "" && r.Slug != other.Slug) {
		return geniusReference{Conflict: true}
	}
	if r.ID == "" {
		r.ID = other.ID
	}
	if r.Slug == "" {
		r.Slug = other.Slug
	}
	return r
}

func geniusRelationship(u *url.URL) geniusReference {
	path := strings.TrimSuffix(u.Path, "/")
	switch strings.ToLower(u.Host) {
	case "api.genius.com":
		if id, ok := strings.CutPrefix(path, "/artists/"); ok && validGeniusID(id) {
			return geniusReference{ID: id}
		}
	case "genius.com", "www.genius.com":
		if slug, ok := strings.CutPrefix(path, "/artists/"); ok {
			return geniusReference{Slug: normalizedGeniusSlug(slug)}
		}
		if id, ok := strings.CutPrefix(path, "/api/artists/"); ok && validGeniusID(id) {
			return geniusReference{ID: id}
		}
	}
	return geniusReference{}
}

func validGeniusID(id string) bool {
	if len(id) == 0 || len(id) > 19 || id[0] == '0' {
		return false
	}
	for i := range len(id) {
		if id[i] < '0' || id[i] > '9' {
			return false
		}
	}
	return true
}

func normalizedGeniusSlug(slug string) string {
	if len(slug) == 0 || len(slug) > 200 {
		return ""
	}
	for i := range len(slug) {
		c := slug[i]
		if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			(i > 0 && (c == '-' || c == '_'))) {
			return ""
		}
	}
	return strings.ToLower(slug)
}

type geniusClaim struct {
	Rank string `json:"rank"`
	Snak struct {
		Value struct {
			Value string `json:"value"`
		} `json:"datavalue"`
	} `json:"mainsnak"`
}

func (a *agent) wikidataGenius(qid string) (geniusReference, error) {
	return cacheValue(a, "wikidata:genius:"+qid, func() (geniusReference, time.Duration, error) {
		var record struct {
			Entities map[string]struct {
				ID     string `json:"id"`
				Claims struct {
					IDs   []geniusClaim `json:"P6351"`
					Slugs []geniusClaim `json:"P2373"`
				} `json:"claims"`
			} `json:"entities"`
		}
		found, err := a.fetch(wikidata, "https://www.wikidata.org/wiki/Special:EntityData/"+qid+".json", &record)
		if err != nil || !found {
			return geniusReference{}, day, err
		}
		entity, ok := record.Entities[qid]
		if !ok || entity.ID != qid {
			return geniusReference{}, 0, retryLater(wikidata.name, time.Minute)
		}
		var ref geniusReference
		for _, claim := range entity.Claims.IDs {
			if claim.Rank != "deprecated" && validGeniusID(claim.Snak.Value.Value) {
				ref = ref.merge(geniusReference{ID: claim.Snak.Value.Value})
			}
		}
		for _, claim := range entity.Claims.Slugs {
			if claim.Rank != "deprecated" {
				if slug := normalizedGeniusSlug(claim.Snak.Value.Value); slug != "" {
					ref = ref.merge(geniusReference{Slug: slug})
				}
			}
		}
		return ref, day, nil
	})
}

type geniusProfile struct {
	URL       string
	Image     string
	Biography string
}

type geniusArtist struct {
	ID          uint64 `json:"id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Image       string `json:"image_url"`
	Description struct {
		Plain string `json:"plain"`
	} `json:"description"`
}

type geniusMeta struct {
	Status int `json:"status"`
}

func (a *agent) geniusProfileForArtist(links artistLinks, rawMBID, displayName string) (geniusProfile, error) {
	token := a.geniusToken()
	ref := links.Genius
	if token == "" || ref.Conflict || !slices.Contains(a.artworkProviders(), "genius") {
		return geniusProfile{}, nil
	}
	var wikiErr error
	if ref.ID == "" && links.Wikidata != "" {
		var wiki geniusReference
		wiki, wikiErr = a.wikidataGenius(links.Wikidata)
		ref = ref.merge(wiki)
	}
	if ref == (geniusReference{}) && links.Name != "" && normalizedMBID(rawMBID) != "" {
		var err error
		ref, err = a.geniusFromRecordings(normalizedMBID(rawMBID), links.Name, token)
		if err != nil {
			return geniusProfile{}, err
		}
	}
	if ref == (geniusReference{}) && links.YouTube != "" {
		var err error
		ref, err = a.geniusFromChannel(links.YouTube, links.Name, displayName, token)
		if err != nil {
			return geniusProfile{}, err
		}
	}
	if ref.Conflict || (ref.ID == "" && ref.Slug == "") {
		return geniusProfile{}, wikiErr
	}
	key := "genius:profile-plain:" + ref.ID + ":" + ref.Slug
	if ref.ID == "" {
		// Previous slug lookups could cache a miss for featured artists.
		key = "genius:profile-by-slug:" + ref.Slug
	}
	return cacheValue(a, key, func() (geniusProfile, time.Duration, error) {
		id := ref.ID
		if id == "" {
			var err error
			id, err = a.geniusIDBySlug(ref.Slug, links.Name, token)
			if id == "" || err != nil {
				return geniusProfile{}, day, err
			}
		}
		var profile struct {
			Meta     geniusMeta `json:"meta"`
			Response struct {
				Artist geniusArtist `json:"artist"`
			} `json:"response"`
		}
		found, err := a.fetchJSON(genius, geniusAPI+"/artists/"+id+"?text_format=plain", token, &profile)
		if err != nil || !found {
			return geniusProfile{}, day, err
		}
		if profile.Meta.Status != 200 {
			return geniusProfile{}, 0, a.geniusAPIError(profile.Meta.Status)
		}
		artist := profile.Response.Artist
		if strconv.FormatUint(artist.ID, 10) != id {
			return geniusProfile{}, 0, retryLater(genius.name, time.Minute)
		}
		u := trustedURL(artist.URL)
		if u == nil || u.Scheme != "https" {
			return geniusProfile{}, day, nil
		}
		slug := geniusRelationship(u).Slug
		if slug == "" || (ref.Slug != "" && slug != ref.Slug) {
			return geniusProfile{}, day, nil
		}
		result := geniusProfile{URL: "https://genius.com" + u.EscapedPath(), Biography: strings.TrimSpace(artist.Description.Plain)}
		image := trustedURL(artist.Image)
		if image != nil && image.Scheme == "https" && allowedGeniusImage(image) {
			result.Image = artist.Image
		}
		return result, day, nil
	})
}

func (a *agent) geniusIDBySlug(slug, canonicalName, token string) (string, error) {
	slugQuery := strings.NewReplacer("-", " ", "_", " ").Replace(slug)
	ref, err := a.searchGeniusProfile(slug, slugQuery, token)
	if err != nil || ref.Conflict || ref.ID != "" {
		return ref.ID, err
	}
	// Disambiguated slugs such as Eve-jpn can differ from Genius's indexed
	// artist names. This second query discovers candidates by name, but only
	// an exact profile URL match can establish their identity.
	canonicalName = strings.TrimSpace(canonicalName)
	if canonicalName == "" || len(canonicalName) > 400 || strings.EqualFold(canonicalName, slugQuery) {
		return "", nil
	}
	ref, err = a.searchGeniusProfile(slug, canonicalName, token)
	return ref.ID, err
}

func (a *agent) searchGeniusProfile(slug, term, token string) (geniusReference, error) {
	hits, err := a.geniusSearch(term, token)
	if err != nil {
		return geniusReference{}, err
	}
	var ref geniusReference
	for _, hit := range hits {
		if hit.Type != "song" {
			continue
		}
		credits := slices.Concat([]geniusArtist{hit.Result.Artist}, hit.Result.PrimaryArtists, hit.Result.FeaturedArtists)
		for _, credit := range credits {
			u := trustedURL(credit.URL)
			id := strconv.FormatUint(credit.ID, 10)
			if validGeniusID(id) && u != nil && geniusRelationship(u).Slug == slug {
				ref = ref.merge(geniusReference{ID: id})
			}
		}
	}
	return ref, nil
}

type geniusHit struct {
	Type   string `json:"type"`
	Result struct {
		ID              uint64         `json:"id"`
		Title           string         `json:"title"`
		Artist          geniusArtist   `json:"primary_artist"`
		PrimaryArtists  []geniusArtist `json:"primary_artists"`
		FeaturedArtists []geniusArtist `json:"featured_artists"`
	} `json:"result"`
}

func (a *agent) geniusSearch(term, token string) ([]geniusHit, error) {
	// A later request can be deferred by the rate limiter. Keep completed
	// searches so Navidrome's retry can proceed to the next API request.
	key := fmt.Sprintf("genius:search-credits:%x", sha256.Sum256([]byte(term)))
	return cacheValue(a, key, func() ([]geniusHit, time.Duration, error) {
		query := url.Values{"q": {term}}
		var search struct {
			Meta     geniusMeta `json:"meta"`
			Response struct {
				Hits []geniusHit `json:"hits"`
			} `json:"response"`
		}
		found, err := a.fetchJSON(genius, geniusAPI+"/search?"+query.Encode(), token, &search)
		if err != nil || !found {
			return nil, day, err
		}
		if search.Meta.Status != 200 {
			return nil, 0, a.geniusAPIError(search.Meta.Status)
		}
		return search.Response.Hits, day, nil
	})
}

func (a *agent) geniusAPIError(status int) error {
	switch status {
	case 401, 403:
		return a.cooldown(genius, 5*time.Minute)
	default:
		return a.cooldown(genius, time.Minute)
	}
}

func allowedGeniusImage(image *url.URL) bool {
	return image.Host == "images.genius.com" ||
		image.Host == "images.rapgenius.com" ||
		(image.Host == "s3.amazonaws.com" && strings.HasPrefix(image.EscapedPath(), "/rapgenius/"))
}
