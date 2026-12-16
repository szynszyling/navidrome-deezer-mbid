package main

import (
	"net/url"
	"path"
	"strings"
)

func rasterImage(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".webp":
		return true
	default:
		return false
	}
}

func portraitURL(raw string) *url.URL {
	u := trustedURL(raw)
	if u == nil || u.Scheme != "https" || !rasterImage(u.Path) {
		return nil
	}
	name := strings.ToLower(path.Base(u.Path))
	if strings.Contains(name, "placeholder") || strings.Contains(name, "default_avatar") ||
		strings.HasPrefix(name, "default.") || strings.Contains(name, "default-artist") || strings.Contains(name, "no-image") {
		return nil
	}
	return u
}

func validCommonsFile(file string) bool {
	return file == strings.TrimSpace(file) && len(file) <= 255 && !strings.ContainsAny(file, "/\\|:#\r\n\x00") && rasterImage(file)
}
