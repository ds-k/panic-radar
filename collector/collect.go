package main

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Article: 모든 소스를 이 한 가지 모양으로 맞춰서 저장해요
type Article struct {
	URL         string    `json:"url"`
	URLHash     string    `json:"url_hash"`
	Title       string    `json:"title"`
	Summary     string    `json:"summary"`
	Source      string    `json:"source"`
	SourceType  string    `json:"source_type"`
	Lang        string    `json:"lang"`
	Region      string    `json:"region"`
	Tickers     []string  `json:"tickers"`
	Simhash     int64     `json:"simhash"`
	ClusterKey  string    `json:"cluster_key"`
	PublishedAt time.Time `json:"published_at"`
	// DateGuessed: 피드에 발행 시각이 없어 수집 시각을 임시로 넣은 경우 (DB에는 안 들어가요)
	DateGuessed bool `json:"-"`
}

type Fetcher interface {
	Name() string
	Fetch(ctx context.Context, c *http.Client) ([]Article, error)
}

type RunStats struct {
	StartedAt  time.Time         `json:"started_at"`
	DurationMs int64             `json:"duration_ms"`
	SourcesOK  int               `json:"sources_ok"`
	SourcesErr int               `json:"sources_failed"`
	Fetched    int               `json:"fetched"`
	Fresh      int               `json:"fresh"`
	Inserted   int               `json:"inserted"`
	Errors     map[string]string `json:"errors"`
}

var httpClient = &http.Client{Timeout: 20 * time.Second}

const userAgent = "StockWeatherBot/0.1 (news risk research)"

func buildFetchers(cfg Config) []Fetcher {
	var fs []Fetcher
	for _, s := range cfg.Sources.RSS {
		fs = append(fs, &RSSFetcher{Src: s, Type: "rss"})
	}
	for _, q := range cfg.Sources.GoogleNews {
		fs = append(fs, NewGoogleNews(q))
	}
	for _, q := range cfg.Sources.GDELT {
		fs = append(fs, &GDELTFetcher{Q: q})
	}
	if cfg.NaverID != "" && cfg.NaverSecret != "" {
		for _, q := range cfg.Sources.Naver {
			fs = append(fs, &NaverFetcher{Query: q, ID: cfg.NaverID, Secret: cfg.NaverSecret})
		}
	}
	if cfg.DARTKey != "" {
		fs = append(fs, &DARTFetcher{Key: cfg.DARTKey, Pages: 3})
	}
	if cfg.Sources.CryptoPanic && cfg.CryptoPanicToken != "" {
		fs = append(fs, &CryptoPanicFetcher{Token: cfg.CryptoPanicToken, BaseURL: cfg.CryptoPanicURL})
	}
	return fs
}

func runOnce(ctx context.Context, cfg Config, st Store, d *Deduper) RunStats {
	stats := RunStats{StartedAt: time.Now(), Errors: map[string]string{}}
	fetchers := buildFetchers(cfg)

	type result struct {
		name string
		arts []Article
		err  error
	}
	results := make(chan result)
	sem := make(chan struct{}, cfg.Concurrency)
	var wg sync.WaitGroup
	for _, f := range fetchers {
		wg.Add(1)
		go func(f Fetcher) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			arts, err := f.Fetch(ctx, httpClient)
			results <- result{f.Name(), arts, err}
		}(f)
	}
	go func() { wg.Wait(); close(results) }()

	var all []Article
	for r := range results {
		if r.err != nil {
			stats.SourcesErr++
			stats.Errors[r.name] = r.err.Error()
			log.Printf("✗ %-28s %v", r.name, r.err)
			continue
		}
		stats.SourcesOK++
		all = append(all, r.arts...)
	}
	stats.Fetched = len(all)

	cutoff := time.Now().Add(-cfg.MaxAge)
	fresh := make([]Article, 0, len(all))
	for i := range all {
		a := all[i]
		if !prepare(&a) || a.PublishedAt.Before(cutoff) {
			continue
		}
		if d.Check(&a) { // 이미 본 URL
			continue
		}
		fresh = append(fresh, a)
	}
	stats.Fresh = len(fresh)
	fillPageDates(ctx, fresh)

	n, err := st.Save(ctx, fresh)
	if err != nil {
		stats.Errors["_save"] = err.Error()
		log.Printf("저장 실패: %v", err)
	}
	stats.Inserted = n
	stats.DurationMs = time.Since(stats.StartedAt).Milliseconds()
	log.Printf("소스 %d개 성공 / %d개 실패 · 수집 %d건 → 새 기사 %d건 → 저장 %d건 (%.1fs)",
		stats.SourcesOK, stats.SourcesErr, stats.Fetched, stats.Fresh, stats.Inserted, float64(stats.DurationMs)/1000)
	if err := st.LogRun(ctx, stats); err != nil {
		log.Printf("실행 기록 저장 실패: %v", err)
	}
	if err := st.RepairDates(ctx); err != nil {
		log.Printf("발행 시각 보정 실패: %v", err)
	}
	return stats
}

var (
	tagRe   = regexp.MustCompile(`<[^>]*>`)
	spaceRe = regexp.MustCompile(`\s+`)
)

func cleanText(s string) string {
	s = tagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(html.UnescapeString(s)) // 이중 인코딩된 피드 대비
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n])) + "…"
}

// prepare: 정리 + URL 정규화 + 해시 + simhash. 쓸 수 없는 기사면 false
func prepare(a *Article) bool {
	a.Title = truncateRunes(cleanText(a.Title), 300)
	// 저작권 배려: 본문은 저장하지 않고 짧은 요약만 남겨요
	a.Summary = truncateRunes(cleanText(a.Summary), 300)
	if a.Summary == a.Title {
		a.Summary = ""
	}
	if a.Title == "" {
		return false
	}
	nu, err := NormalizeURL(a.URL)
	if err != nil {
		return false
	}
	a.URL = nu
	a.URLHash = HashURL(nu)
	a.Simhash = int64(Simhash(a.Title))
	now := time.Now()
	a.PublishedAt = fixPublished(a.PublishedAt, a.Lang, now)
	a.DateGuessed = a.PublishedAt.Equal(now)
	a.PublishedAt = a.PublishedAt.UTC()
	if a.Tickers == nil {
		a.Tickers = []string{} // 일괄 insert는 모든 행의 키가 같아야 해요
	}
	if a.Source == "" {
		a.Source = hostOf(a.URL)
	}
	return true
}

// get: 재시도(네트워크 오류, 429, 5xx)와 상태코드 검사를 포함한 GET
func get(ctx context.Context, c *http.Client, url string, headers map[string]string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt*attempt) * 2 * time.Second):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", userAgent)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := c.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
		resp.Body.Close()
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode == 429 || resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncateRunes(string(body), 120))
		}
		return body, nil
	}
	if lastErr == nil {
		lastErr = errors.New("알 수 없는 오류")
	}
	return nil, lastErr
}

// fixPublished: 발행 시각 보정
// 국내 피드 중엔 한국 시간을 GMT(+0000)로 잘못 적는 곳이 있어서, 9시간쯤 미래로 찍혀요.
// 예전엔 미래 시각을 전부 '지금'으로 바꿔서, 며칠 전 기사가 방금 나온 뉴스처럼 보였어요.
func fixPublished(t time.Time, lang string, now time.Time) time.Time {
	if t.IsZero() {
		return now
	}
	if !t.After(now.Add(time.Hour)) {
		return t
	}
	if lang == "ko" {
		if k := t.Add(-9 * time.Hour); !k.After(now.Add(time.Hour)) {
			return k
		}
	}
	return now
}
