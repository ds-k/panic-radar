package main

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// News: 분석할 기사 (news 테이블에서 필요한 컬럼만)
type News struct {
	ID          int64     `json:"id"`
	Title       string    `json:"title"`
	Summary     string    `json:"summary"`
	Source      string    `json:"source"`
	Region      string    `json:"region"` // 국내 | 해외 | 코인
	Tickers     []string  `json:"tickers"`
	PublishedAt time.Time `json:"published_at"`
}

// Link: 기사 → 종목 연결. hop 1=직접 언급, 2=섹터 파급, 3=시장 전체
type Link struct {
	NewsID    int64   `json:"news_id"`
	Symbol    string  `json:"symbol"`
	Weight    float64 `json:"weight"`
	Direction int     `json:"direction"` // -1 악재, 0 중립, 1 호재
	Hop       int     `json:"hop"`
	Reason    string  `json:"reason"`
}

type Result struct {
	NewsID    int64    `json:"news_id"`
	Sentiment float64  `json:"sentiment"` // -1 ~ 1
	Impact    int      `json:"impact"`    // 0 ~ 100
	Events    []string `json:"events"`
	Engine    string   `json:"engine"`      // rule | llm
	HalfLifeH float64  `json:"half_life_h"` // 시장 영향이 절반으로 줄어드는 시간
	Links     []Link   `json:"-"`
}

// Engine: 룰·LLM·하이브리드가 모두 이 모양을 따라요 (나중에 갈아끼우기 쉽게)
type Engine interface {
	Name() string
	Analyze(ctx context.Context, ns []News) ([]Result, error)
}

// ───────── 무료 룰 기반 엔진 ─────────

type RuleEngine struct{ D *Dict }

func (r *RuleEngine) Name() string { return "rule" }

func (r *RuleEngine) Analyze(_ context.Context, ns []News) ([]Result, error) {
	out := make([]Result, len(ns))
	for i, n := range ns {
		out[i] = r.analyzeOne(n)
	}
	return out, nil
}

var regionProxies = map[string][]string{
	"국내": {"KOSPI", "KOSDAQ"},
	"해외": {"SPY", "QQQ"},
	"코인": {"BTC"},
}

var eventRegionProxies = map[string][]string{
	"ALL":    {"KOSPI", "SPY", "QQQ", "BTC"},
	"KR":     {"KOSPI", "KOSDAQ"},
	"US":     {"SPY", "QQQ"},
	"CRYPTO": {"BTC"},
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }

func clamp(f, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, f)) }

func sign(f float64) int {
	switch {
	case f > 0.15:
		return 1
	case f < -0.15:
		return -1
	}
	return 0
}

func (r *RuleEngine) analyzeOne(n News) Result {
	d := r.D
	text := n.Title + "\n" + n.Summary
	lower := strings.ToLower(text)
	titleLower := strings.ToLower(n.Title)

	// 1) 이벤트 찾기 (+ 억제 규칙: '금리 인하 지연'이면 '금리 인하'는 빼기)
	found := map[string]*Event{}
	for _, e := range d.Events {
		if e.m.count(lower, text) > 0 && e.ex.count(lower, text) == 0 {
			found[e.ID] = e
		}
	}
	var events []*Event
	for _, e := range d.Events {
		if _, ok := found[e.ID]; !ok {
			continue
		}
		suppressed := false
		for _, s := range e.SuppressedBy {
			if _, ok := found[s]; ok {
				suppressed = true
			}
		}
		if !suppressed {
			events = append(events, e)
		}
	}

	// 2) 감성: 어휘 점수 + 이벤트 극성
	pos := float64(d.lexPos.count(lower, text) + 2*d.lexIntPos.count(lower, text))
	neg := float64(d.lexNeg.count(lower, text) + 2*d.lexIntNeg.count(lower, text))
	sent := (pos - neg) / (pos + neg + 2)
	maxSev := 0.0
	if len(events) > 0 {
		var s, w float64
		for _, e := range events {
			s += e.Polarity * e.Severity
			w += e.Severity
			maxSev = math.Max(maxSev, e.Severity)
		}
		sent = 0.65*(s/w) + 0.35*sent
	}
	sent = round2(clamp(sent, -1, 1))
	dir := sign(sent)

	// 3) 종목 직접 언급
	links := map[string]*Link{}
	add := func(sym string, w float64, direction, hop int, reason string) {
		if w < 0.1 {
			return
		}
		if l, ok := links[sym]; ok {
			if w > l.Weight { // 더 강한 연결만 남겨요
				l.Weight, l.Direction, l.Hop, l.Reason = round2(w), direction, hop, reason
			}
			return
		}
		links[sym] = &Link{NewsID: n.ID, Symbol: sym, Weight: round2(w), Direction: direction, Hop: hop, Reason: reason}
	}
	var direct []*Symbol
	for _, s := range d.Symbols {
		switch {
		case s.match(titleLower, n.Title):
			add(s.Symbol, 1.0, dir, 1, "제목에 직접 언급")
			direct = append(direct, s)
		case s.match(lower, text):
			add(s.Symbol, 0.7, dir, 1, "본문 요약에 언급")
			direct = append(direct, s)
		}
	}
	for _, t := range n.Tickers { // CryptoPanic 등이 알려준 티커
		if s, ok := d.bySymbol[strings.ToUpper(t)]; ok {
			if _, done := links[s.Symbol]; !done {
				add(s.Symbol, 0.9, dir, 1, "출처가 지정한 관련 종목")
				direct = append(direct, s)
			}
		}
	}

	// 4) 영향도: 가장 심각한 이벤트 + 강한 표현 가산 × 출처 신뢰도
	base := maxSev
	if base == 0 {
		if len(direct) > 0 {
			base = 0.2
		} else {
			base = 0.08
		}
	}
	intense := d.lexIntNeg.count(lower, text) + d.lexIntPos.count(lower, text)
	bonus := math.Min(0.2, 0.1*float64(intense))
	impact := int(math.Round(100 * math.Min(1, base+bonus) * d.srcWeight(n.Source)))

	// 5) 2차 연결: 이벤트 → 섹터, 거시 이벤트 → 시장 지수
	if impact >= 15 {
		for _, e := range events {
			secs := make([]string, 0, len(e.Sectors))
			for s := range e.Sectors {
				secs = append(secs, s)
			}
			sort.Strings(secs)
			for _, sec := range secs {
				w := e.Sectors[sec]
				members := d.bySector[sec]
				if len(members) > 6 {
					members = members[:6] // 섹터 대표 종목만
				}
				for _, s := range members {
					add(s.Symbol, math.Abs(w)*0.5, sign(e.Polarity*w), 2,
						fmt.Sprintf("%s → %s 섹터", e.Label, d.label(sec)))
				}
			}
			if e.Macro {
				proxies := eventRegionProxies[e.Region]
				if proxies == nil {
					proxies = regionProxies[n.Region]
				}
				for _, p := range proxies {
					add(p, 0.3+0.4*e.Severity, sign(e.Polarity), 3, e.Label+" → 시장 전체")
				}
			}
		}
		// 큰 악재는 같은 업종 종목에도 번져요
		if impact >= 50 && dir < 0 {
			for _, s := range direct {
				peers := d.bySector[s.Sector]
				if strings.HasPrefix(s.Sector, "index") {
					continue
				}
				for i, p := range peers {
					if i >= 5 {
						break
					}
					add(p.Symbol, 0.25, -1, 2, s.Name+" 악재 → 동종 업종 동반 영향")
				}
			}
		}
		// 코인 뉴스인데 특정 코인이 안 잡히면 시장 대표(BTC)로
		if n.Region == "코인" && len(links) == 0 && impact >= 30 {
			add("BTC", 0.3, dir, 3, "코인 시장 전반")
		}
	}

	res := Result{NewsID: n.ID, Sentiment: sent, Impact: impact, Engine: "rule", Events: []string{}}
	for _, e := range events {
		res.Events = append(res.Events, e.ID)
	}
	res.HalfLifeH = d.HalfLife(res.Events)
	for _, l := range links {
		res.Links = append(res.Links, *l)
	}
	sort.Slice(res.Links, func(i, j int) bool {
		if res.Links[i].Hop != res.Links[j].Hop {
			return res.Links[i].Hop < res.Links[j].Hop
		}
		if res.Links[i].Weight != res.Links[j].Weight {
			return res.Links[i].Weight > res.Links[j].Weight
		}
		return res.Links[i].Symbol < res.Links[j].Symbol
	})
	return res
}
