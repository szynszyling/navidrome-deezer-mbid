package main

import (
	"fmt"
	"html"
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
		config: host.ConfigGet,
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
	value, _ := a.config("geniusAccessToken")
	return strings.TrimSpace(value)
}

func (a *agent) GetArtistURL(req metadata.ArtistRequest) (*metadata.ArtistURLResponse, error) {
	links, err := a.artistLinks(req.MBID)
	if err != nil {
		return &metadata.ArtistURLResponse{}, err
	}
	if links.Deezer != "" {
		return &metadata.ArtistURLResponse{URL: "https://www.deezer.com/artist/" + links.Deezer}, nil
	}
	profile, err := a.geniusProfileForArtist(links, req.MBID, req.Name)
	return &metadata.ArtistURLResponse{URL: profile.URL}, err
}

func (a *agent) GetArtistImages(req metadata.ArtistRequest) (*metadata.ArtistImagesResponse, error) {
	result := &metadata.ArtistImagesResponse{Images: []metadata.ImageInfo{}}
	links, err := a.artistLinks(req.MBID)
	if err != nil {
		return result, err
	}
	for _, provider := range a.artworkProviders() {
		var images []metadata.ImageInfo
		var providerErr error
		switch provider {
		case "deezer":
			if links.Deezer != "" {
				images, providerErr = a.deezerImages(links.Deezer)
			}
		case "genius":
			var profile geniusProfile
			profile, providerErr = a.geniusProfileForArtist(links, req.MBID, req.Name)
			if profile.Image != "" {
				images = []metadata.ImageInfo{{URL: profile.Image}}
			}
		}
		if len(images) > 0 {
			result.Images = images
			return result, nil
		}
		if providerErr != nil {
			// A temporary failure is not a confirmed miss. Keep the preferred
			// provider eligible on Navidrome's next attempt.
			return result, providerErr
		}
	}
	return result, nil
}

func (a *agent) GetArtistTopSongs(req metadata.TopSongsRequest) (*metadata.TopSongsResponse, error) {
	result := &metadata.TopSongsResponse{Songs: []metadata.SongRef{}}
	if req.Count <= 0 {
		return result, nil
	}
	links, err := a.artistLinks(req.MBID)
	if err != nil || links.Deezer == "" {
		return result, err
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
	return result, nil
}

func (a *agent) GetArtistBiography(req metadata.ArtistRequest) (*metadata.ArtistBiographyResponse, error) {
	links, err := a.artistLinks(req.MBID)
	if err != nil {
		return &metadata.ArtistBiographyResponse{}, err
	}
	if links.Wikidata != "" {
		bio, err := a.biography(links.Wikidata)
		if err != nil || bio != "" {
			return &metadata.ArtistBiographyResponse{Biography: bio}, err
		}
	}
	profile, err := a.geniusProfileForArtist(links, req.MBID, req.Name)
	result := &metadata.ArtistBiographyResponse{}
	if profile.Biography != "" {
		// Prefer a short excerpt and link to the full description.
		words := strings.Fields(profile.Biography)
		excerpt := strings.Join(words[:min(len(words), 25)], " ")
		if len(words) > 25 {
			excerpt += "…"
		}
		result.Biography = fmt.Sprintf(`%s <a href=%q>Genius artist profile</a>`, html.EscapeString(excerpt), profile.URL)
	}
	return result, err
}
