package main

import (
	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/metadata"
)

func main() {}

func init() {
	metadata.Register(&agent{
		send:  host.HTTPSend,
		get:   host.KVStoreGet,
		set:   host.KVStoreSetWithTTL,
		admit: reserveRequest,
	})
}

func (a *agent) GetArtistURL(req metadata.ArtistRequest) (*metadata.ArtistURLResponse, error) {
	links, err := a.artistLinks(req.MBID)
	if err != nil || links.Deezer == "" {
		return &metadata.ArtistURLResponse{}, err
	}
	return &metadata.ArtistURLResponse{URL: "https://www.deezer.com/artist/" + links.Deezer}, nil
}

func (a *agent) GetArtistImages(req metadata.ArtistRequest) (*metadata.ArtistImagesResponse, error) {
	result := &metadata.ArtistImagesResponse{Images: []metadata.ImageInfo{}}
	links, err := a.artistLinks(req.MBID)
	if err != nil || links.Deezer == "" {
		return result, err
	}
	images, err := a.deezerImages(links.Deezer)
	if len(images) > 0 {
		result.Images = images
	}
	return result, err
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
	if err != nil || links.Wikidata == "" {
		return &metadata.ArtistBiographyResponse{}, err
	}
	bio, err := a.biography(links.Wikidata)
	return &metadata.ArtistBiographyResponse{Biography: bio}, err
}
