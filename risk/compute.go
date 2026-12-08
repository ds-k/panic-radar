package main

import (
	"sort"
	"time"

	"stockweather/internal/catalog"
)

type MacroFeat struct {
	Region   string   `json:"region"` // 국내 | 해외 | 코인
	Pressure float64  `json:"pressure"`
	Events   []string `json:"events"`
}

type SymbolRow struct {
	Symbol string `json:"symbol"`
	Scores
	Weather    Weather          `json:"weather"`
	Levels     map[string]Light `json:"levels"`
	Details    map[string]any   `json:"details"`
	ComputedAt time.Time        `json:"computed_at"`
}

type MarketRow struct {
	Market string `json:"market"` // ALL | KR | US | CRYPTO
	Scores
	Weather    Weather          `json:"weather"`
	Macro      int              `json:"macro"`
	Kimchi     *float64         `json:"kimchi"`
	Levels     map[string]Light `json:"levels"`
	Details    map[string]any   `json:"details"`
	ComputedAt time.Time        `json:"computed_at"`
}

type Snapshot struct {
	Symbols []SymbolRow
	Markets []MarketRow
}

var marketProxies = map[string][]string{
	"KR":     {"KOSPI", "KOSDAQ"},
	"US":     {"SPY", "QQQ"},
	"CRYPTO": {"BTC"},
	"ALL":    {"KOSPI", "SPY", "QQQ", "BTC"},
}

var regionKey = map[string]string{"국내": "KR", "해외": "US", "코인": "CRYPTO"}

// Compute: 시세·뉴스 특징 → 종목 신호등 + 시장 신호등 (DB 없이 계산만, 테스트하기 쉽게)
func Compute(cat []catalog.Symbol, candles map[string][]Candle, nf map[string]NewsFeat,
	mf []MacroFeat, quotes map[string]float64, now time.Time) Snapshot {

	var snap Snapshot
	scores := map[string]Scores{}
	for _, s := range cat {
		p := Features(candles[s.Symbol])
		n := nf[s.Symbol]
		n.Symbol = s.Symbol
		sc := ComputeSymbol(n, p)
		scores[s.Symbol] = sc
		snap.Symbols = append(snap.Symbols, SymbolRow{
			Symbol: s.Symbol, Scores: sc, Weather: WeatherOf(sc, 0), Levels: Lights(sc), ComputedAt: now,
			Details: map[string]any{"price": p, "news": n, "reasons": Reasons(n, p, sc)},
		})
	}

	// 매크로 압력: 지역별 + 전체 합
	pressure := map[string]float64{}
	events := map[string]map[string]bool{}
	for _, m := range mf {
		k := regionKey[m.Region]
		if k == "" {
			continue
		}
		for _, key := range []string{k, "ALL"} {
			pressure[key] += m.Pressure
			if events[key] == nil {
				events[key] = map[string]bool{}
			}
			for _, e := range m.Events {
				events[key][e] = true
			}
		}
	}
	vix := quotes["VIX"]

	for _, mk := range []string{"ALL", "KR", "US", "CRYPTO"} {
		var in MarketInput
		var members []catalog.Symbol
		for _, s := range cat {
			if mk != "ALL" && s.Region() != mk {
				continue
			}
			if s.Market != "INDEX" {
				in.Members = append(in.Members, scores[s.Symbol])
				members = append(members, s)
			}
		}
		for _, p := range marketProxies[mk] {
			if sc, ok := scores[p]; ok {
				in.Proxies = append(in.Proxies, sc)
			}
		}
		in.Macro = MacroScore(pressure[mk], vix, mk == "US" || mk == "ALL")
		sc := ComputeMarket(in)
		lv := Lights(sc)
		lv["macro"] = MacroLight(in.Macro)

		// 신호등별 빨간불 종목 수 + 하락 위험 상위 종목
		reds := map[string]int{}
		for _, s := range members {
			for k, l := range Lights(scores[s.Symbol]) {
				if l.Color == "red" {
					reds[k]++
				}
			}
		}
		sort.SliceStable(members, func(i, j int) bool {
			return scores[members[i].Symbol].DropRisk > scores[members[j].Symbol].DropRisk
		})
		var top []string
		for i, s := range members {
			if i >= 5 {
				break
			}
			top = append(top, s.Symbol)
		}
		var evs []string
		for e := range events[mk] {
			evs = append(evs, e)
		}
		sort.Strings(evs)
		details := map[string]any{"red_counts": reds, "top_drop_risk": top, "macro_events": evs, "members": len(members)}
		if mk == "US" || mk == "ALL" {
			details["vix"] = vix
		}

		row := MarketRow{Market: mk, Scores: sc, Weather: WeatherOf(sc, in.Macro), Macro: in.Macro, Levels: lv, Details: details, ComputedAt: now}
		if mk == "CRYPTO" {
			if cs := candles["BTC"]; len(cs) > 0 {
				if k, ok := KimchiPremium(cs[len(cs)-1].Close, quotes["BTC_USD"], quotes["USDKRW"]); ok {
					row.Kimchi = &k
					lv["kimchi"] = KimchiLight(k)
				}
			}
			details["usdkrw"] = quotes["USDKRW"]
		}
		snap.Markets = append(snap.Markets, row)
	}
	return snap
}
