package main

import "encoding/json"

type artistOverride struct {
	MBID        string `json:"mbid"`
	PortraitURL string `json:"portraitUrl"`
	DeezerID    string `json:"deezerId"`
	GeniusID    string `json:"geniusId"`
}

func (a *agent) artistOverride(mbid string) artistOverride {
	if a.config == nil || mbid == "" {
		return artistOverride{}
	}
	raw, found := a.config("artistOverrides")
	var rows []artistOverride
	if !found || len(raw) > 65536 || json.Unmarshal([]byte(raw), &rows) != nil || len(rows) > 100 {
		return artistOverride{}
	}
	var selected artistOverride
	for _, row := range rows {
		if normalizedMBID(row.MBID) != mbid {
			continue
		}
		if selected.MBID != "" {
			a.trace("Skipped the artist override because multiple entries use the same MusicBrainz artist ID.")
			return artistOverride{}
		}
		selected = row
	}
	if !validGeniusID(selected.DeezerID) {
		selected.DeezerID = ""
	}
	if !validGeniusID(selected.GeniusID) {
		selected.GeniusID = ""
	}
	if u := portraitURL(selected.PortraitURL); u == nil || u.RawQuery != "" || u.Fragment != "" ||
		(!allowedGeniusImage(u) && !deezerPortrait(selected.PortraitURL)) {
		selected.PortraitURL = ""
	}
	return selected
}
