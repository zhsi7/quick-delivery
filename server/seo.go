package main

import (
	"encoding/xml"
	"net/url"
	"slices"
)

const sitemapNS = "http://www.sitemaps.org/schemas/sitemap/0.9"

type sitemapURL struct {
	Loc string `xml:"loc"`
}

type seoSitemap struct {
	XMLName xml.Name     `xml:"urlset"`
	NS      string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}

func (a *app) canonicalOrigin() string {
	origin := env("APP_CANONICAL", a.primary)
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "" ||
		u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || (!a.dev && !slices.Contains(a.origins(), origin)) {
		origin = a.primary
	}
	return origin
}

func sitemapXML(origin string) string {
	result := seoSitemap{NS: sitemapNS}
	for _, lang := range langs {
		result.URLs = append(result.URLs, sitemapURL{Loc: origin + localPath(lang)})
	}
	data, _ := xml.MarshalIndent(result, "", "  ")
	return xml.Header + string(data) + "\n"
}
