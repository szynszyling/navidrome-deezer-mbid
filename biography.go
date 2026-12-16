package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"
)

func (a *agent) biographyLanguages() []string {
	if a.config != nil {
		raw, _ := a.config("biographyLanguages")
		var configured []string
		if json.Unmarshal([]byte(raw), &configured) == nil {
			var languages []string
			for _, lang := range configured {
				if wikiCode.MatchString(lang) {
					languages = appendUnique(languages, lang)
				}
				if len(languages) == 8 {
					break
				}
			}
			if len(languages) > 0 {
				return languages
			}
		}
	}
	return []string{"en", "ja"}
}

func (a *agent) wikipediaBiography(links artistLinks) (string, error) {
	if links.SupplementError != nil {
		return "", links.SupplementError
	}
	for _, lang := range a.biographyLanguages() {
		title := links.Wikipedia[lang]
		if title == "" {
			continue
		}
		digest := sha256.Sum256([]byte(links.MBID + "\n" + links.Wikidata + "\n" + title))
		key := fmt.Sprintf("bio:article:%s:%x", lang, digest)
		text, err := cacheWithPrevious(a, key, func() (string, time.Duration, error) {
			bio, err := a.wikipediaIntro(lang, title, links.Wikidata)
			if bio == "" {
				return "", negativeTTL, err
			}
			return bio, 7 * day, err
		}, func(bio string) bool { return bio != "" })
		if err != nil || text != "" {
			if text != "" {
				a.trace("source=Wikipedia language=%s outcome=selected", lang)
			}
			return text, err
		}
	}
	return "", nil
}
