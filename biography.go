package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"strings"
	"time"
	"unicode"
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

func (a *agent) wikipediaBiography(links artistLinks, languages []string) (string, error) {
	if links.SupplementError != nil {
		return "", links.SupplementError
	}
	for _, lang := range languages {
		title := links.Wikipedia[lang]
		if title == "" {
			continue
		}
		digest := sha256.Sum256([]byte(links.MBID + "\n" + links.Wikidata + "\n" + title))
		key := fmt.Sprintf("bio:article:%s:%x", lang, digest)
		text, err := cacheWithPrevious(a, key, func() (string, time.Duration, error) {
			// Old entries share a key across languages. Reuse an unexpired entry
			// only if its source is the exact current article in this language.
			if links.Wikidata != "" {
				var legacy string
				old, found, _ := a.get("v1:bio:" + links.Wikidata)
				source := fmt.Sprintf("href=%q>Wikipedia excerpt", wikipediaArticleURL(lang, title))
				if found && json.Unmarshal(old, &legacy) == nil && strings.Contains(legacy, source) {
					return legacy, 0, nil
				}
			}
			bio, err := a.wikipediaIntro(lang, title, links.Wikidata)
			if bio == "" {
				return "", negativeTTL, err
			}
			return bio, 7 * day, err
		}, func(bio string) bool { return bio != "" })
		if err != nil || text != "" {
			if text != "" {
				a.trace("Selected a Wikipedia biography (language: %s).", lang)
			}
			return text, err
		}
	}
	return "", nil
}

func (a *agent) artistBiography(links artistLinks, displayName string) (string, error) {
	languages := a.biographyLanguages()
	wikipediaFirst := languages
	if languages[0] == "en" && !links.Genius.Conflict &&
		(links.Genius.ID != "" || links.Genius.Slug != "" || a.hasCachedGeniusMatch(links, displayName)) {
		wikipediaFirst = languages[:1]
	}
	if bio, err := a.wikipediaBiography(links, wikipediaFirst); bio != "" || err != nil {
		return bio, err
	}
	profile, err := a.geniusProfileForArtist(links, displayName)
	if strings.ContainsFunc(profile.Biography, unicode.IsLetter) {
		words := strings.Fields(profile.Biography)
		excerpt := strings.Join(words[:min(len(words), 25)], " ")
		if len(words) > 25 {
			excerpt += "…"
		}
		a.trace("Selected a biography excerpt from Genius.")
		return fmt.Sprintf(`%s <a href=%q>Genius artist profile</a>`, html.EscapeString(excerpt), profile.URL), err
	}
	if (err != nil && !permanentFailure(err)) || len(wikipediaFirst) == len(languages) {
		return "", err
	}
	return a.wikipediaBiography(links, languages[len(wikipediaFirst):])
}

func wikipediaArticleURL(lang, title string) string {
	return "https://" + lang + ".wikipedia.org/wiki/" + url.PathEscape(strings.ReplaceAll(title, " ", "_"))
}
