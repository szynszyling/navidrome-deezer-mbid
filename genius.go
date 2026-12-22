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

func (a *agent) geniusProfileForArtist(links artistLinks, displayName string) (geniusProfile, error) {
	token := a.geniusToken()
	ref := links.Genius
	if ref.Conflict || !slices.Contains(a.artworkProviders(), "genius") {
		return geniusProfile{}, nil
	}
	if token == "" {
		a.trace("Skipped Genius because no client access token is configured.")
		return geniusProfile{}, nil
	}
	if ref != (geniusReference{}) {
		profile, err := a.geniusProfileForReference(ref, links.Name, token)
		if profile.URL != "" || err != nil || ref.ID != "" || !links.GeniusSupplemental {
			return profile, err
		}
		// An unresolvable Wikidata slug can be obsolete. Only independent
		// recording or channel evidence may identify another profile.
		a.trace("Could not verify the Genius profile listed on Wikidata. Checking linked videos for another match.")
	}
	ref, err := a.geniusFromVideoEvidence(links, displayName, token)
	if err != nil {
		return geniusProfile{}, err
	}
	if ref.Conflict || ref.ID == "" {
		return geniusProfile{}, links.SupplementError
	}
	return a.geniusProfileForReference(ref, links.Name, token)
}

func (a *agent) geniusFromVideoEvidence(links artistLinks, displayName, token string) (geniusReference, error) {
	var ref geniusReference
	if links.Name != "" && links.MBID != "" {
		var err error
		ref, err = a.geniusFromRecordings(links.MBID, links.Name, token)
		if err != nil {
			return geniusReference{}, err
		}
	}
	if ref == (geniusReference{}) && links.YouTube != "" {
		return a.geniusFromChannel(links.YouTube, links.Name, displayName, token)
	}
	return ref, nil
}

func (a *agent) hasCachedGeniusMatch(links artistLinks, displayName string) bool {
	if links.MBID == "" {
		return false
	}
	ref, found := readCacheValue[geniusReference](a, geniusRecordingKey(links.MBID))
	if found && ref != (geniusReference{}) {
		return !ref.Conflict && validGeniusID(ref.ID)
	}
	// If there is no cached recording outcome, the normal resolver still
	// needs to check it for conflicts before it can use channel evidence.
	if !found || links.YouTube == "" {
		return false
	}
	ref, found = readCacheValue[geniusReference](a, geniusChannelKey(links.YouTube, links.Name, displayName))
	return found && !ref.Conflict && validGeniusID(ref.ID)
}

func (a *agent) geniusProfileForReference(ref geniusReference, canonicalName, token string) (geniusProfile, error) {
	key := "genius:profile-plain:" + ref.ID + ":" + ref.Slug
	if ref.ID == "" {
		// Previous slug lookups could cache a miss for featured artists.
		key = "genius:profile-by-slug:" + ref.Slug
	}
	profile, err := cacheWithPrevious(a, key, func() (geniusProfile, time.Duration, error) {
		id := ref.ID
		if id == "" {
			var err error
			id, err = a.geniusIDBySlug(ref.Slug, canonicalName, token)
			if id == "" && err == nil {
				a.trace("Could not verify the linked Genius profile (%s) from the song credits.", ref.Slug)
			}
			if id == "" || err != nil {
				return geniusProfile{}, negativeTTL, err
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
			return geniusProfile{}, negativeTTL, err
		}
		if profile.Meta.Status != 200 {
			return geniusProfile{}, 0, a.geniusAPIError(profile.Meta.Status)
		}
		artist := profile.Response.Artist
		if strconv.FormatUint(artist.ID, 10) != id {
			return geniusProfile{}, 0, invalidResponse(genius)
		}
		u := trustedURL(artist.URL)
		if u == nil || u.Scheme != "https" {
			a.trace("Skipped Genius because it returned an invalid artist profile address.")
			return geniusProfile{}, negativeTTL, nil
		}
		slug := geniusRelationship(u).Slug
		if slug == "" || (ref.Slug != "" && slug != ref.Slug) {
			a.trace("Skipped Genius because the returned profile address did not match the linked artist profile.")
			return geniusProfile{}, negativeTTL, nil
		}
		result := geniusProfile{URL: "https://genius.com" + u.EscapedPath(), Biography: strings.TrimSpace(artist.Description.Plain)}
		a.trace("Verified Genius artist %s (%s).", id, slug)
		image := portraitURL(artist.Image)
		if image != nil && allowedGeniusImage(image) {
			result.Image = artist.Image
		} else {
			a.trace("The verified Genius profile has no suitable portrait.")
		}
		return result, day, nil
	}, func(profile geniusProfile) bool { return profile.URL != "" })
	if image := portraitURL(profile.Image); image == nil || !allowedGeniusImage(image) {
		profile.Image = ""
	}
	return profile, err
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
			return nil, negativeTTL, err
		}
		if search.Meta.Status != 200 {
			return nil, 0, a.geniusAPIError(search.Meta.Status)
		}
		if search.Response.Hits == nil {
			return nil, 0, invalidResponse(genius)
		}
		if len(search.Response.Hits) == 0 {
			return nil, negativeTTL, nil
		}
		return search.Response.Hits, day, nil
	})
}

func (a *agent) geniusAPIError(status int) error {
	a.trace("Genius reported API status %d.", status)
	switch status {
	case 401, 403:
		return &lookupError{provider: genius.name, reason: "authorization"}
	case 429:
		return a.cooldown(genius, time.Minute)
	case 503:
		return a.cooldownFor(genius, time.Minute, "provider_unavailable")
	default:
		return a.cooldownFor(genius, time.Minute, "invalid_response")
	}
}

func allowedGeniusImage(image *url.URL) bool {
	return image.Host == "images.genius.com" ||
		image.Host == "images.rapgenius.com" ||
		(image.Host == "s3.amazonaws.com" && strings.HasPrefix(image.EscapedPath(), "/rapgenius/"))
}
