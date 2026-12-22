package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/navidrome/navidrome/plugins/pdk/go/metadata"
)

const commonsAPI = "https://commons.wikimedia.org/w/api.php?"

type commonsPortrait struct {
	PageID int64
	Image  metadata.ImageInfo
}

func commonsInfoURL(file string) string {
	query := url.Values{
		"action": {"query"}, "format": {"json"}, "formatversion": {"2"}, "redirects": {"1"},
		"titles": {"File:" + file}, "prop": {"imageinfo"}, "iiprop": {"url|size|mime|extmetadata"},
		"iiurlwidth": {"800"}, "iiextmetadatafilter": {"LicenseShortName|LicenseUrl|Copyrighted|AttributionRequired"},
	}
	return commonsAPI + query.Encode()
}

func (a *agent) commonsImage(file string) (commonsPortrait, error) {
	key := fmt.Sprintf("commons:image:%x", sha256.Sum256([]byte(file)))
	return cacheValue(a, key, func() (commonsPortrait, time.Duration, error) {
		var record struct {
			Query *struct {
				Pages []struct {
					ID   int64 `json:"pageid"`
					Info []struct {
						URL, ThumbURL, Mime       string
						Width, Height, ThumbWidth int32
						ExtMetadata               map[string]struct{ Value string }
					} `json:"imageinfo"`
				}
			}
		}
		found, err := a.fetch(commons, commonsInfoURL(file), &record)
		if err != nil || !found {
			return commonsPortrait{}, negativeTTL, err
		}
		if record.Query == nil {
			return commonsPortrait{}, 0, invalidResponse(commons)
		}
		for _, page := range record.Query.Pages {
			if page.ID <= 0 || len(page.Info) == 0 {
				continue
			}
			img := page.Info[0]
			switch img.Mime {
			case "image/jpeg", "image/png", "image/webp":
			default:
				continue
			}
			width, height := int64(img.Width), int64(img.Height)
			if min(width, height) < 120 || max(width, height) > min(width, height)*2 {
				continue
			}
			license := img.ExtMetadata["LicenseShortName"].Value
			licenseURL := img.ExtMetadata["LicenseUrl"].Value
			copyrighted := img.ExtMetadata["Copyrighted"].Value
			attribution := img.ExtMetadata["AttributionRequired"].Value
			if !commonsUnrestricted(license, licenseURL, copyrighted, attribution) {
				continue
			}
			image, size := img.ThumbURL, img.ThumbWidth
			if image == "" {
				image, size = img.URL, img.Width
			}
			u := portraitURL(image)
			if u != nil && u.Host == "upload.wikimedia.org" && strings.HasPrefix(u.Path, "/wikipedia/commons/") {
				return commonsPortrait{PageID: page.ID, Image: metadata.ImageInfo{URL: image, Size: size}}, day, nil
			}
		}
		a.trace("No Wikimedia Commons image met the format, size, and license requirements.")
		return commonsPortrait{}, negativeTTL, nil
	})
}

func commonsUnrestricted(license, licenseURL, copyrighted, attribution string) bool {
	if !strings.EqualFold(attribution, "false") && attribution != "" {
		return false
	}
	if strings.HasPrefix(license, "CC0") {
		u := trustedURL(licenseURL)
		return u != nil && u.Host == "creativecommons.org" && strings.TrimSuffix(u.Path, "/") == "/publicdomain/zero/1.0"
	}
	return (strings.EqualFold(license, "Public domain") || strings.EqualFold(license, "PDM")) && strings.EqualFold(copyrighted, "false")
}

func commonsSubjectsURL(mediaID string) string {
	return commonsAPI + url.Values{"action": {"wbgetentities"}, "ids": {mediaID}, "format": {"json"}}.Encode()
}

func (a *agent) commonsSubjects(pageID int64) ([]string, error) {
	mediaID := "M" + strconv.FormatInt(pageID, 10)
	return cacheValue(a, "commons:depicts:"+mediaID, func() ([]string, time.Duration, error) {
		var record struct {
			Entities map[string]struct {
				ID         string
				Missing    json.RawMessage
				Statements map[string][]wikidataClaim
				Claims     map[string][]wikidataClaim
			}
		}
		found, err := a.fetch(commons, commonsSubjectsURL(mediaID), &record)
		if err != nil || !found {
			return nil, negativeTTL, err
		}
		if record.Entities == nil {
			return nil, 0, invalidResponse(commons)
		}
		entry, ok := record.Entities[mediaID]
		if !ok || entry.Missing != nil {
			return nil, negativeTTL, nil
		}
		if entry.ID != mediaID {
			return nil, 0, invalidResponse(commons)
		}
		var ids []string
		for _, claim := range append(entry.Statements["P180"], entry.Claims["P180"]...) {
			var subject struct{ ID string }
			if claim.Rank != "deprecated" && json.Unmarshal(claim.Snak.Value.Value, &subject) == nil && qidPattern.MatchString(subject.ID) {
				ids = appendUnique(ids, subject.ID)
			}
		}
		if len(ids) == 0 {
			return nil, negativeTTL, nil
		}
		return ids, day, nil
	})
}

func (a *agent) commonsArtwork(links artistLinks) ([]metadata.ImageInfo, error) {
	if links.Commons == "" {
		return nil, nil
	}
	portrait, err := a.commonsImage(links.Commons)
	if err != nil || portrait.PageID == 0 {
		return nil, err
	}
	if !links.CommonsDirect || links.Wikidata != "" {
		subjects, err := a.commonsSubjects(portrait.PageID)
		if err != nil || links.Wikidata == "" || singleID(subjects) != links.Wikidata {
			if err == nil {
				a.trace("Skipped the Wikimedia Commons image because its subject could not be verified.")
			}
			return nil, err
		}
	}
	return []metadata.ImageInfo{portrait.Image}, nil
}
