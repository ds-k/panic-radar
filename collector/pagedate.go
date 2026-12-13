package main

import (
	"context"
	"log"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// 피드에 발행 시각이 없거나 읽을 수 없는 기사는, 기사 페이지의 메타 태그에서 실제 발행 시각을 찾아요.
// 본문은 저장하지 않고 시각만 읽어요.

var (
	metaTagRe  = regexp.MustCompile(`(?is)<meta\s[^>]*>`)
	metaKeyRe  = regexp.MustCompile(`(?is)\b(?:property|name|itemprop)\s*=\s*["']([^"']+)["']`)
	metaValRe  = regexp.MustCompile(`(?is)\bcontent\s*=\s*["']([^"']+)["']`)
	jsonLDRe   = regexp.MustCompile(`"datePublished"\s*:\s*"([^"]+)"`)
	koInputRe  = regexp.MustCompile(`입력\s*:?\s*(?:<[^>]*>\s*)*(\d{4}[-.]\s?\d{1,2}[-.]\s?\d{1,2}\.?\s+\d{1,2}:\d{2}(?::\d{2})?)`)
	koDotDayRe = regexp.MustCompile(`^(\d{4})[-.]\s?(\d{1,2})[-.]\s?(\d{1,2})\.?\s+`)
)

// 발행 시각을 담는 메타 태그 이름 (소문자)
var pubMetaKeys = map[string]bool{
	"article:published_time":    true,
	"og:article:published_time": true,
	"article.published":         true,
	"datepublished":             true,
	"pubdate":                   true,
	"publishdate":               true,
	"publish-date":              true,
	"parsely-pub-date":          true,
	"sailthru.date":             true,
	"dc.date.issued":            true,
}

// extractPageDate: HTML에서 발행 시각을 찾아요. 못 찾으면 zero time
func extractPageDate(html string) time.Time {
	for _, tag := range metaTagRe.FindAllString(html, -1) {
		k := metaKeyRe.FindStringSubmatch(tag)
		if k == nil || !pubMetaKeys[strings.ToLower(strings.TrimSpace(k[1]))] {
			continue
		}
		if v := metaValRe.FindStringSubmatch(tag); v != nil {
			if t := parseTime(v[1]); !t.IsZero() {
				return t
			}
		}
	}
	if m := jsonLDRe.FindStringSubmatch(html); m != nil {
		if t := parseTime(m[1]); !t.IsZero() {
			return t
		}
	}
	// 국내 언론사 페이지에 흔한 "입력 : 2026-12-14 01:20:33" 표기
	if m := koInputRe.FindStringSubmatch(html); m != nil {
		s := koDotDayRe.ReplaceAllString(m[1], "$1-$2-$3 ")
		s = normalizeDayDigits(s)
		if t := parseTime(s); !t.IsZero() {
			return t
		}
	}
	return time.Time{}
}

// normalizeDayDigits: "2026-1-5 9:03" → "2026-01-05 09:03"
func normalizeDayDigits(s string) string {
	parts := strings.Fields(s)
	if len(parts) != 2 {
		return s
	}
	d := strings.Split(parts[0], "-")
	tm := strings.Split(parts[1], ":")
	for i := range d {
		if len(d[i]) == 1 {
			d[i] = "0" + d[i]
		}
	}
	if len(tm[0]) == 1 {
		tm[0] = "0" + tm[0]
	}
	return strings.Join(d, "-") + " " + strings.Join(tm, ":")
}

// pageDate: 기사 페이지를 받아 발행 시각을 읽어요. 미래 시각처럼 말이 안 되면 버려요
func pageDate(ctx context.Context, c *http.Client, u string, now time.Time) time.Time {
	body, err := get(ctx, c, u, map[string]string{"Accept": "text/html"})
	if err != nil {
		return time.Time{}
	}
	t := extractPageDate(string(body))
	if t.IsZero() || t.After(now.Add(time.Hour)) || t.Before(now.AddDate(0, 0, -60)) {
		return time.Time{}
	}
	return t.UTC()
}

const maxPageDateFetch = 40 // 한 번 실행에 기사 페이지를 여는 최대 개수

// fillPageDates: 발행 시각이 없던 기사들을 기사 페이지에서 채워요
func fillPageDates(ctx context.Context, arts []Article) {
	var idx []int
	for i := range arts {
		if arts[i].DateGuessed && len(idx) < maxPageDateFetch {
			idx = append(idx, i)
		}
	}
	if len(idx) == 0 {
		return
	}
	now := time.Now()
	var wg sync.WaitGroup
	var mu sync.Mutex
	found := 0
	sem := make(chan struct{}, 4)
	for _, i := range idx {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if t := pageDate(ctx, httpClient, arts[i].URL, now); !t.IsZero() {
				mu.Lock()
				arts[i].PublishedAt = t
				arts[i].DateGuessed = false
				found++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	log.Printf("발행 시각이 없던 기사 %d건 중 %d건을 기사 페이지에서 찾았어요", len(idx), found)
}
