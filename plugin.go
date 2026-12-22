package main

import (
	"strings"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/metadata"
)

func main() {}

func init() {
	metadata.Register(&agent{
		send:   host.HTTPSend,
		get:    host.KVStoreGet,
		set:    host.KVStoreSetWithTTL,
		admit:  reserveRequest,
		claim:  claimIdentity,
		config: host.ConfigGet,
		log:    pluginLog,
	})
}

func (a *agent) artworkProviders() []string {
	if a.config != nil {
		switch order, _ := a.config("artworkProviders"); order {
		case "genius,deezer", "deezer,genius", "deezer", "genius":
			return strings.Split(order, ",")
		}
	}
	return []string{"genius", "deezer"}
}

func (a *agent) geniusToken() string {
	if a.config == nil {
		return ""
	}
	value, configured := a.config("geniusAccessToken")
	if !configured {
		return ""
	}
	return strings.TrimSpace(value)
}

func (a *agent) GetArtistURL(req metadata.ArtistRequest) (*metadata.ArtistURLResponse, error) {
	a = a.forArtist(req.MBID, "profile")
	links, err := a.artistLinks(req.MBID)
	if err != nil {
		return &metadata.ArtistURLResponse{}, err
	}
	if links.Deezer != "" {
		a.trace("Selected the Deezer artist page.")
		return &metadata.ArtistURLResponse{URL: "https://www.deezer.com/artist/" + links.Deezer}, nil
	}
	profile, err := a.geniusProfileForArtist(links, req.Name)
	if profile.URL == "" && links.Official != "" {
		a.trace("Selected the official artist website.")
		return &metadata.ArtistURLResponse{URL: links.Official}, nil
	}
	if err == nil && profile.URL == "" {
		err = links.SupplementError
	}
	if profile.URL != "" {
		a.trace("Selected the Genius artist page.")
	}
	return &metadata.ArtistURLResponse{URL: profile.URL}, err
}

func (a *agent) GetArtistImages(req metadata.ArtistRequest) (*metadata.ArtistImagesResponse, error) {
	a = a.forArtist(req.MBID, "artwork")
	result := &metadata.ArtistImagesResponse{Images: []metadata.ImageInfo{}}
	override := a.artistOverride(a.mbid)
	if override.PortraitURL != "" {
		a.trace("Selected the portrait from the administrator’s artist override.")
		result.Images = []metadata.ImageInfo{{URL: override.PortraitURL}}
		return result, nil
	}
	links, err := a.artistLinks(req.MBID)
	if err != nil {
		return result, err
	}
	var commonsErr error
	if a.commonsEnabled() {
		var images []metadata.ImageInfo
		images, commonsErr = a.commonsArtwork(links)
		if len(images) > 0 {
			a.trace("Selected a portrait from Wikimedia Commons.")
			result.Images = images
			return result, nil
		}
	}
	var permanentErr, deferredErr error
	for _, provider := range a.artworkProviders() {
		var images []metadata.ImageInfo
		var providerErr error
		var source string
		switch provider {
		case "deezer":
			source = "Deezer"
			if links.Deezer != "" {
				images, providerErr = a.deezerImages(links.Deezer)
			}
		case "genius":
			source = "Genius"
			var profile geniusProfile
			profile, providerErr = a.geniusProfileForArtist(links, req.Name)
			if profile.Image != "" {
				images = []metadata.ImageInfo{{URL: profile.Image}}
			}
		}
		if len(images) > 0 {
			if deferredErr != nil {
				a.trace("Selected a portrait from %s while the preferred lookup waits for a request slot.", source)
			} else {
				a.trace("Selected a portrait from %s.", source)
			}
			result.Images = images
			return result, nil
		}
		if providerErr != nil {
			if permanentFailure(providerErr) {
				permanentErr = providerErr
				continue
			}
			if lookupOutcome(providerErr) == "local_rate_limit" {
				// A later configured provider can still supply an independently
				// verified image. Preserve the retry if none does.
				deferredErr = providerErr
				continue
			}
			// A temporary failure is not a confirmed miss. Keep the preferred
			// provider eligible on Navidrome's next attempt.
			return result, providerErr
		}
	}
	if deferredErr != nil {
		a.trace("No verified fallback portrait was available. Navidrome can retry the lookup.")
		return result, deferredErr
	}
	if commonsErr != nil {
		return result, commonsErr
	}
	if permanentErr != nil {
		return result, permanentErr
	}
	if links.SupplementError == nil {
		a.trace("No verified provider supplied an artist portrait.")
	}
	return result, links.SupplementError
}

func (a *agent) commonsEnabled() bool {
	if a.config != nil {
		if value, found := a.config("commonsArtwork"); found {
			return strings.EqualFold(value, "true")
		}
	}
	return len(a.artworkProviders()) > 1
}

func (a *agent) GetArtistTopSongs(req metadata.TopSongsRequest) (*metadata.TopSongsResponse, error) {
	a = a.forArtist(req.MBID, "top_tracks")
	result := &metadata.TopSongsResponse{Songs: []metadata.SongRef{}}
	if req.Count <= 0 {
		return result, nil
	}
	links, err := a.artistLinks(req.MBID)
	if err != nil {
		return result, err
	}
	if links.Deezer == "" {
		return result, links.SupplementError
	}
	tracks, err := a.deezerTopSongs(links.Deezer)
	if err != nil {
		return result, err
	}
	for _, track := range tracks {
		result.Songs = append(result.Songs, metadata.SongRef{
			Name: track.Title, ISRC: track.ISRC,
			Artists:    []metadata.ArtistRef{{ID: req.ID, MBID: normalizedMBID(req.MBID)}},
			DurationMs: track.Duration * 1000,
		})
		if len(result.Songs) == int(req.Count) {
			break
		}
	}
	if len(result.Songs) > 0 {
		a.trace("Selected %d top tracks from Deezer.", len(result.Songs))
	}
	return result, nil
}

func (a *agent) GetArtistBiography(req metadata.ArtistRequest) (*metadata.ArtistBiographyResponse, error) {
	a = a.forArtist(req.MBID, "biography")
	links, err := a.artistLinks(req.MBID)
	if err != nil {
		return &metadata.ArtistBiographyResponse{}, err
	}
	bio, err := a.artistBiography(links, req.Name)
	if bio == "" && err == nil && links.MBID != "" {
		a.trace("No verified provider supplied a biography in the configured source order.")
	}
	return &metadata.ArtistBiographyResponse{Biography: bio}, err
}
