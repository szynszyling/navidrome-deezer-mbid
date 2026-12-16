package main

import (
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const geniusAPI = "https://api.genius.com"

var (
	geniusArtistPath = regexp.MustCompile(`^/artists/([A-Za-z0-9][A-Za-z0-9_-]{0,199})/?$`)
	geniusAPIPath    = regexp.MustCompile(`^/artists/([1-9][0-9]{0,18})/?$`)
	geniusNumericID  = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)
)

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
	switch strings.ToLower(u.Host) {
	case "api.genius.com":
		if match := geniusAPIPath.FindStringSubmatch(u.EscapedPath()); match != nil {
			return geniusReference{ID: match[1]}
		}
	case "genius.com", "www.genius.com":
		if match := geniusArtistPath.FindStringSubmatch(u.Path); match != nil {
			return geniusReference{Slug: strings.ToLower(match[1])}
		}
		if path, ok := strings.CutPrefix(u.EscapedPath(), "/api"); ok {
			if match := geniusAPIPath.FindStringSubmatch(path); match != nil {
				return geniusReference{ID: match[1]}
			}
		}
	}
	return geniusReference{}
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
			if claim.Rank != "deprecated" && geniusNumericID.MatchString(claim.Snak.Value.Value) {
				ref = ref.merge(geniusReference{ID: claim.Snak.Value.Value})
			}
		}
		for _, claim := range entity.Claims.Slugs {
			if claim.Rank != "deprecated" {
				if match := geniusArtistPath.FindStringSubmatch("/artists/" + claim.Snak.Value.Value); match != nil {
					ref = ref.merge(geniusReference{Slug: strings.ToLower(match[1])})
				}
			}
		}
		return ref, day, nil
	})
}

type geniusProfile struct {
	URL   string
	Image string
}

type geniusArtist struct {
	ID    uint64 `json:"id"`
	URL   string `json:"url"`
	Image string `json:"image_url"`
}

type geniusMeta struct {
	Status int `json:"status"`
}

func (a *agent) geniusProfileForArtist(links artistLinks) (geniusProfile, error) {
	token := a.geniusToken()
	ref := links.Genius
	if token == "" || ref.Conflict || !slices.Contains(a.artworkProviders(), "genius") {
		return geniusProfile{}, nil
	}
	if ref.ID == "" && links.Wikidata != "" {
		wiki, err := a.wikidataGenius(links.Wikidata)
		if err != nil && ref.Slug == "" {
			return geniusProfile{}, err
		}
		ref = ref.merge(wiki)
	}
	if ref.Conflict || (ref.ID == "" && ref.Slug == "") {
		return geniusProfile{}, nil
	}
	return cacheValue(a, "genius:profile:"+ref.ID+":"+ref.Slug, func() (geniusProfile, time.Duration, error) {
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
		found, err := a.fetchJSON(genius, geniusAPI+"/artists/"+id, token, &profile)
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
		result := geniusProfile{URL: "https://genius.com" + u.EscapedPath()}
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
	query := url.Values{"q": {term}}
	var search struct {
		Meta     geniusMeta `json:"meta"`
		Response struct {
			Hits []struct {
				Type   string `json:"type"`
				Result struct {
					Artist geniusArtist `json:"primary_artist"`
				} `json:"result"`
			} `json:"hits"`
		} `json:"response"`
	}
	found, err := a.fetchJSON(genius, geniusAPI+"/search?"+query.Encode(), token, &search)
	if err != nil || !found {
		return geniusReference{}, err
	}
	if search.Meta.Status != 200 {
		return geniusReference{}, a.geniusAPIError(search.Meta.Status)
	}
	var ref geniusReference
	for _, hit := range search.Response.Hits {
		artist := hit.Result.Artist
		u := trustedURL(artist.URL)
		if hit.Type == "song" && artist.ID > 0 && u != nil && geniusRelationship(u).Slug == slug {
			id := strconv.FormatUint(artist.ID, 10)
			if geniusNumericID.MatchString(id) {
				ref = ref.merge(geniusReference{ID: id})
			}
		}
	}
	return ref, nil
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
