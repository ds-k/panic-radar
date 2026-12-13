package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// RSS 2.0 / RSS 1.0(RDF) / Atom 을 한 구조체로 읽어요
type feedDoc struct {
	Channel struct {
		Items []feedItem `xml:"item"`
	} `xml:"channel"`
	Items   []feedItem  `xml:"item"`
	Entries []atomEntry `xml:"entry"`
}

type feedItem struct {
	Title   string   `xml:"title"`
	Links   []string `xml:"link"`
	GUID    string   `xml:"guid"`
	Desc    string   `xml:"description"`
	PubDate string   `xml:"pubDate"`
	DCDate  string   `xml:"http://purl.org/dc/elements/1.1/ date"`
	Source  string   `xml:"source"`
}

type atomEntry struct {
	Title string `xml:"title"`
	Links []struct {
		Href string `xml:"href,attr"`
		Rel  string `xml:"rel,attr"`
	} `xml:"link"`
	Summary   string `xml:"summary"`
	Content   string `xml:"content"`
	Published string `xml:"published"`
	Updated   string `xml:"updated"`
}

type RSSFetcher struct {
	Src  RSSSource
	Type string // rss | google_news
	// google_news 제목은 "제목 - 매체" 형태라 매체명을 떼어내요
	SplitSource bool
}

func (f *RSSFetcher) Name() string { return f.Src.Name }

func (f *RSSFetcher) Fetch(ctx context.Context, c *http.Client) ([]Article, error) {
	body, err := get(ctx, c, f.Src.URL, map[string]string{"Accept": "application/rss+xml, application/atom+xml, application/xml, text/xml"})
	if err != nil {
		return nil, err
	}
	return f.parse(body)
}

func (f *RSSFetcher) parse(body []byte) ([]Article, error) {
	var doc feedDoc
	dec := xml.NewDecoder(bytes.NewReader(body))
	dec.Strict = false
	dec.Entity = xml.HTMLEntity
	dec.CharsetReader = func(charset string, in io.Reader) (io.Reader, error) {
		switch strings.ToLower(charset) {
		case "", "utf-8", "utf8", "us-ascii":
			return in, nil
		}
		return nil, fmt.Errorf("지원하지 않는 인코딩 %s (sources.json에서 빼거나 UTF-8 피드로 바꿔주세요)", charset)
	}
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("피드 파싱: %w", err)
	}

	items := append(doc.Channel.Items, doc.Items...)
	out := make([]Article, 0, len(items)+len(doc.Entries))
	badDate := ""
	for _, it := range items {
		link := ""
		for _, l := range it.Links {
			if l = strings.TrimSpace(l); l != "" {
				link = l
				break
			}
		}
		if link == "" && strings.HasPrefix(it.GUID, "http") {
			link = strings.TrimSpace(it.GUID)
		}
		a := Article{
			URL: link, Title: it.Title, Summary: it.Desc,
			Source: f.Src.Name, SourceType: f.Type, Lang: f.Src.Lang, Region: f.Src.Region,
			PublishedAt: parseTime(firstNonEmpty(it.PubDate, it.DCDate)),
		}
		if raw := firstNonEmpty(it.PubDate, it.DCDate); a.PublishedAt.IsZero() && badDate == "" {
			badDate = "(비어 있음)"
			if raw != "" {
				badDate = truncateRunes(strings.TrimSpace(raw), 60)
			}
		}
		if f.SplitSource {
			a.Title, a.Source = splitGoogleTitle(cleanText(it.Title), strings.TrimSpace(it.Source))
			a.Summary = "" // 구글 뉴스 description은 링크 목록이라 의미가 없어요
		}
		out = append(out, a)
	}
	for _, e := range doc.Entries {
		link := ""
		for _, l := range e.Links {
			if l.Rel == "" || l.Rel == "alternate" {
				link = l.Href
				break
			}
		}
		out = append(out, Article{
			URL: link, Title: e.Title, Summary: firstNonEmpty(e.Summary, e.Content),
			Source: f.Src.Name, SourceType: f.Type, Lang: f.Src.Lang, Region: f.Src.Region,
			PublishedAt: parseTime(firstNonEmpty(e.Published, e.Updated)),
		})
	}
	if badDate != "" {
		log.Printf("· %s: 피드의 발행 시각을 읽지 못한 기사가 있어요 (예: %q)", f.Src.Name, badDate)
	}
	return out, nil
}

func splitGoogleTitle(title, source string) (string, string) {
	if i := strings.LastIndex(title, " - "); i > 0 {
		if source == "" {
			source = strings.TrimSpace(title[i+3:])
		}
		title = strings.TrimSpace(title[:i])
	}
	if source == "" {
		source = "Google News"
	}
	return title, source
}

// NewGoogleNews: 구글 뉴스 검색 RSS. 최근 1시간 기사만 받아요
func NewGoogleNews(q GoogleNewsQuery) *RSSFetcher {
	hl, gl, ceid := "ko", "KR", "KR:ko"
	if q.Lang == "en" {
		hl, gl, ceid = "en-US", "US", "US:en"
	}
	u := "https://news.google.com/rss/search?" + url.Values{
		"q": {q.Q + " when:1h"}, "hl": {hl}, "gl": {gl}, "ceid": {ceid},
	}.Encode()
	return &RSSFetcher{
		Src:         RSSSource{Name: "구글뉴스:" + q.Q, URL: u, Region: q.Region, Lang: q.Lang},
		Type:        "google_news",
		SplitSource: true,
	}
}

var seoul, _ = time.LoadLocation("Asia/Seoul")

var timeLayouts = []string{
	time.RFC1123Z, time.RFC1123, time.RFC3339, time.RFC3339Nano,
	"Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST",
	"Mon, 02 Jan 2006 15:04 -0700", "Mon, 2 Jan 2006 15:04:05 Z",
	"02 Jan 2006 15:04:05 -0700", "2 Jan 2006 15:04:05 -0700",
	// 매일경제처럼 시간대에 콜론을 넣는 피드 ("+09:00")
	"Mon, 02 Jan 2006 15:04:05 -07:00", "Mon, 2 Jan 2006 15:04:05 -07:00",
	"2006-01-02T15:04:05-0700", "2006-01-02T15:04:05Z0700",
}

// 시간대가 없는 형식은 국내 피드라고 보고 한국 시간으로 해석해요
var localLayouts = []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006.01.02 15:04:05", "2006.01.02 15:04", "2006-01-02 15:04", "2006-01-02"}

func parseTime(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	// "KST"는 Go가 오프셋을 몰라 UTC로 읽어버려서, +0900으로 바꿔 읽어요
	if strings.HasSuffix(s, " KST") {
		s = strings.TrimSuffix(s, " KST") + " +0900"
	}
	for _, l := range timeLayouts {
		if t, err := time.Parse(l, s); err == nil {
			return t
		}
	}
	for _, l := range localLayouts {
		if t, err := time.ParseInLocation(l, s, seoul); err == nil {
			return t
		}
	}
	return time.Time{}
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
