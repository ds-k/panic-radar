package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// ───────── GDELT: 전 세계 6만여 매체를 15분 단위로 색인하는 무료 API ─────────

type GDELTFetcher struct{ Q GDELTQuery }

func (f *GDELTFetcher) Name() string { return "GDELT:" + truncateRunes(f.Q.Query, 30) }

// GDELT는 5초에 1번만 허용해서 모든 GDELT 요청을 줄 세워요
var (
	gdeltMu   sync.Mutex
	gdeltLast time.Time
)

func (f *GDELTFetcher) Fetch(ctx context.Context, c *http.Client) ([]Article, error) {
	gdeltMu.Lock()
	if wait := 6*time.Second - time.Since(gdeltLast); wait > 0 {
		select {
		case <-ctx.Done():
			gdeltMu.Unlock()
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
	u := "https://api.gdeltproject.org/api/v2/doc/doc?" + url.Values{
		"query": {f.Q.Query}, "mode": {"ArtList"}, "format": {"json"},
		"maxrecords": {"250"}, "sort": {"DateDesc"}, "timespan": {"30min"},
	}.Encode()
	body, err := get(ctx, c, u, nil)
	gdeltLast = time.Now()
	gdeltMu.Unlock()
	if err != nil {
		return nil, err
	}
	return parseGDELT(body, f.Q.Region)
}

func parseGDELT(body []byte, region string) ([]Article, error) {
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		return nil, nil // 해당 시간대 기사 없음
	}
	if body[0] != '{' { // 제한에 걸리면 JSON 대신 안내 문구가 와요
		return nil, fmt.Errorf("GDELT 응답: %s", truncateRunes(string(body), 100))
	}
	var r struct {
		Articles []struct {
			URL      string `json:"url"`
			Title    string `json:"title"`
			SeenDate string `json:"seendate"`
			Domain   string `json:"domain"`
			Language string `json:"language"`
		} `json:"articles"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("GDELT JSON: %w", err)
	}
	out := make([]Article, 0, len(r.Articles))
	for _, a := range r.Articles {
		t, _ := time.Parse("20060102T150405Z", a.SeenDate)
		lang := ""
		switch strings.ToLower(a.Language) {
		case "english":
			lang = "en"
		case "korean":
			lang = "ko"
		}
		out = append(out, Article{
			URL: a.URL, Title: a.Title, Source: a.Domain, SourceType: "gdelt",
			Lang: lang, Region: region, PublishedAt: t,
		})
	}
	return out, nil
}

// ───────── 네이버 뉴스 검색 API: 국내 언론사 거의 전부 (하루 25,000회 무료) ─────────

type NaverFetcher struct{ Query, ID, Secret string }

func (f *NaverFetcher) Name() string { return "네이버:" + f.Query }

func (f *NaverFetcher) Fetch(ctx context.Context, c *http.Client) ([]Article, error) {
	u := "https://openapi.naver.com/v1/search/news.json?" + url.Values{
		"query": {f.Query}, "display": {"100"}, "sort": {"date"},
	}.Encode()
	body, err := get(ctx, c, u, map[string]string{
		"X-Naver-Client-Id": f.ID, "X-Naver-Client-Secret": f.Secret,
	})
	if err != nil {
		return nil, err
	}
	return parseNaver(body)
}

func parseNaver(body []byte) ([]Article, error) {
	var r struct {
		Items []struct {
			Title        string `json:"title"`
			OriginalLink string `json:"originallink"`
			Link         string `json:"link"`
			Description  string `json:"description"`
			PubDate      string `json:"pubDate"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("네이버 JSON: %w", err)
	}
	out := make([]Article, 0, len(r.Items))
	for _, it := range r.Items {
		link := firstNonEmpty(it.OriginalLink, it.Link)
		out = append(out, Article{
			URL: link, Title: it.Title, Summary: it.Description,
			Source: hostOf(link), SourceType: "naver", Lang: "ko", Region: "국내",
			PublishedAt: parseTime(it.PubDate),
		})
	}
	return out, nil
}

// ───────── CryptoPanic: 코인 뉴스 + 관련 코인 티커까지 붙여주는 API ─────────

type CryptoPanicFetcher struct{ Token, BaseURL string }

func (f *CryptoPanicFetcher) Name() string { return "CryptoPanic" }

func (f *CryptoPanicFetcher) Fetch(ctx context.Context, c *http.Client) ([]Article, error) {
	u := f.BaseURL + "?" + url.Values{
		"auth_token": {f.Token}, "public": {"true"}, "kind": {"news"},
	}.Encode()
	body, err := get(ctx, c, u, nil)
	if err != nil {
		return nil, err
	}
	return parseCryptoPanic(body)
}

func parseCryptoPanic(body []byte) ([]Article, error) {
	type coin struct {
		Code string `json:"code"`
	}
	var r struct {
		Results []struct {
			ID          int64  `json:"id"`
			Slug        string `json:"slug"`
			Title       string `json:"title"`
			Description string `json:"description"`
			PublishedAt string `json:"published_at"`
			URL         string `json:"url"`
			OriginalURL string `json:"original_url"`
			Source      struct {
				Title  string `json:"title"`
				Domain string `json:"domain"`
			} `json:"source"`
			Currencies  []coin `json:"currencies"`  // v1
			Instruments []coin `json:"instruments"` // v2
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("CryptoPanic JSON: %w", err)
	}
	out := make([]Article, 0, len(r.Results))
	for _, p := range r.Results {
		link := firstNonEmpty(p.OriginalURL, p.URL)
		if link == "" && p.ID != 0 {
			link = fmt.Sprintf("https://cryptopanic.com/news/%d/%s", p.ID, p.Slug)
		}
		var tks []string
		for _, c := range append(p.Currencies, p.Instruments...) {
			if c.Code != "" {
				tks = append(tks, strings.ToUpper(c.Code))
			}
		}
		out = append(out, Article{
			URL: link, Title: p.Title, Summary: p.Description,
			Source: firstNonEmpty(p.Source.Title, p.Source.Domain), SourceType: "cryptopanic",
			Lang: "en", Region: "코인", Tickers: tks, PublishedAt: parseTime(p.PublishedAt),
		})
	}
	return out, nil
}
