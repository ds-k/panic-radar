package main

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"hash/fnv"
	"math/bits"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

var trackingParams = map[string]bool{
	"fbclid": true, "gclid": true, "ncid": true, "cmpid": true, "mc_cid": true, "mc_eid": true,
	"ref_src": true, "ref": true, "taid": true, "yptr": true, "guccounter": true, "src": true,
}

// NormalizeURL: 같은 기사가 다른 주소로 들어와도 하나로 맞춰요
func NormalizeURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("잘못된 URL: %q", raw)
	}
	u.Scheme = "https"
	host := strings.ToLower(u.Hostname())
	for _, p := range []string{"www.", "m.", "mobile."} {
		host = strings.TrimPrefix(host, p)
	}
	u.Host = host
	u.User = nil
	u.Fragment = ""
	q := u.Query()
	for k := range q {
		lk := strings.ToLower(k)
		if strings.HasPrefix(lk, "utm_") || trackingParams[lk] {
			q.Del(k)
		}
	}
	u.RawQuery = q.Encode()
	u.Path = strings.TrimSuffix(u.Path, "/")
	u.RawPath = ""
	return u.String(), nil
}

func HashURL(normalized string) string {
	h := sha1.Sum([]byte(normalized))
	return hex.EncodeToString(h[:])
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

// normTitle: 문장부호·공백을 지우고 소문자로. 한글도 그대로 유지
func normTitle(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Simhash: 제목을 글자 3-gram으로 쪼개 64비트 지문을 만들어요.
// 띄어쓰기에 의존하지 않아 한국어 제목에도 잘 맞아요.
func Simhash(title string) uint64 {
	r := []rune(normTitle(title))
	var v [64]int
	add := func(s string) {
		h := fnv.New64a()
		h.Write([]byte(s))
		x := h.Sum64()
		for i := 0; i < 64; i++ {
			if x&(1<<uint(i)) != 0 {
				v[i]++
			} else {
				v[i]--
			}
		}
	}
	if len(r) < 3 {
		add(string(r))
	} else {
		for i := 0; i+3 <= len(r); i++ {
			add(string(r[i : i+3]))
		}
	}
	var out uint64
	for i := 0; i < 64; i++ {
		if v[i] > 0 {
			out |= 1 << uint(i)
		}
	}
	return out
}

func Hamming(a, b uint64) int { return bits.OnesCount64(a ^ b) }

type simEntry struct {
	sim uint64
	key string
	at  time.Time
}

// Deduper: 같은 URL은 버리고, 제목이 거의 같은 기사는 같은 cluster_key로 묶어요.
// (여러 매체가 같은 사건을 보도한 횟수 = 3·4단계에서 중요한 위험 신호)
type Deduper struct {
	mu        sync.Mutex
	threshold int
	window    time.Duration
	urls      map[string]time.Time
	recent    []simEntry
}

func NewDeduper(threshold int, window time.Duration) *Deduper {
	return &Deduper{threshold: threshold, window: window, urls: map[string]time.Time{}}
}

// Remember: DB에 이미 있는 기사를 시작할 때 채워 넣어요
func (d *Deduper) Remember(urlHash string, sim uint64, clusterKey string, at time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.urls[urlHash] = at
	d.recent = append(d.recent, simEntry{sim, clusterKey, at})
}

// Check: 이미 본 URL이면 true. 아니면 a.ClusterKey를 채우고 기억해요.
func (d *Deduper) Check(a *Article) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.prune()
	if _, ok := d.urls[a.URLHash]; ok {
		return true
	}
	sim := uint64(a.Simhash)
	a.ClusterKey = a.URLHash
	// 너무 짧은 제목은 우연히 비슷할 수 있어 묶지 않아요
	if utf8.RuneCountInString(normTitle(a.Title)) >= 10 {
		best := d.threshold + 1
		for _, e := range d.recent {
			if h := Hamming(sim, e.sim); h < best {
				best = h
				a.ClusterKey = e.key
			}
		}
	}
	now := time.Now()
	d.urls[a.URLHash] = now
	d.recent = append(d.recent, simEntry{sim, a.ClusterKey, now})
	return false
}

func (d *Deduper) prune() {
	cut := time.Now().Add(-d.window)
	if len(d.recent) > 0 && d.recent[0].at.Before(cut) {
		i := 0
		for i < len(d.recent) && d.recent[i].at.Before(cut) {
			i++
		}
		d.recent = append([]simEntry(nil), d.recent[i:]...)
	}
	for k, t := range d.urls {
		if t.Before(cut) {
			delete(d.urls, k)
		}
	}
}
