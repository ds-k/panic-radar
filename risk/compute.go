package main

import (
	"sort"
	"time"

	"stockweather/internal/catalog"
)

type MacroFeat struct {
	Region        string   `json:"region"` // 국내 | 해외 | 코인
	Pressure      float64  `json:"pressure"`
	PressureWeek  float64  `json:"pressure_week"`
	PressureMonth float64  `json:"pressure_month"`
	Events        []string `json:"events"`
}

type SymbolRow struct {
	Symbol string `json:"symbol"`
	Scores
	Weather    Weather          `json:"weather"`
	Forecast   ForecastSet      `json:"forecast"`
	Levels     map[string]Light `json:"levels"`
	Details    map[string]any   `json:"details"`
	ComputedAt time.Time        `json:"computed_at"`
}

type MarketRow struct {
	Market string `json:"market"` // ALL | KR | US | CRYPTO
	Scores
	Weather    Weather          `json:"weather"`
	Forecast   ForecastSet      `json:"forecast"`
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

// Compute: 시세·뉴스 특징 → 종목·시장 지표, 날씨, 기간별 예보, 과거 통계 (DB 없이 계산만)
func Compute(cat []catalog.Symbol, candles map[string][]Candle, nf map[string]NewsFeat,
	mf []MacroFeat, quotes map[string]float64, calib map[string][]CalibRow, now time.Time) Snapshot {

	var snap Snapshot
	// byH[기간][종목] = 그 기간의 지표
	byH := map[string]map[string]Scores{}
	for _, h := range horizons {
		byH[h.key] = map[string]Scores{}
	}
	priceScore := map[string]float64{}

	for _, s := range cat {
		p := Features(candles[s.Symbol])
		n := nf[s.Symbol]
		n.Symbol = s.Symbol
		today := ComputeSymbol(n, p)
		perH := map[string]Scores{}
		for _, h := range horizons {
			sc := HorizonScores(n, p, today, h)
			byH[h.key][s.Symbol] = sc
			perH[h.key] = sc
		}
		ps := 100 * PriceDropRisk(p)
		priceScore[s.Symbol] = ps
		details := map[string]any{"price": p, "news": n, "reasons": Reasons(n, p, today)}
		if p.OK {
			if odds := OddsFor(calib, s.Region(), ps); len(odds) > 0 {
				details["odds"] = odds
			}
		}
		snap.Symbols = append(snap.Symbols, SymbolRow{
			Symbol: s.Symbol, Scores: today, Weather: WeatherOf(today, 0),
			Forecast: buildForecast(perH, nil), Levels: Lights(today), Details: details, ComputedAt: now,
		})
	}

	// 매크로 압력: 지역별 + 전체 합, 기간별로
	pressure := map[string]map[string]float64{}
	for _, h := range horizons {
		pressure[h.key] = map[string]float64{}
	}
	events := map[string]map[string]bool{}
	for _, m := range mf {
		k := regionKey[m.Region]
		if k == "" {
			continue
		}
		for _, key := range []string{k, "ALL"} {
			for _, h := range horizons {
				pressure[h.key][key] += m.at(h.key)
			}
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
		var members []catalog.Symbol
		for _, s := range cat {
			if (mk == "ALL" || s.Region() == mk) && s.Market != "INDEX" {
				members = append(members, s)
			}
		}
		perH := map[string]Scores{}
		macroH := map[string]int{}
		for _, h := range horizons {
			var in MarketInput
			for _, s := range members {
				in.Members = append(in.Members, byH[h.key][s.Symbol])
			}
			for _, p := range marketProxies[mk] {
				if sc, ok := byH[h.key][p]; ok {
					in.Proxies = append(in.Proxies, sc)
				}
			}
			stress, hasStress := Stress(quotes, mk)
			in.Macro = MacroScoreWith(pressure[h.key][mk], vix, mk == "US" || mk == "ALL", stress, hasStress)
			perH[h.key] = ComputeMarket(in)
			macroH[h.key] = in.Macro
		}
		sc := perH["today"]
		lv := Lights(sc)
		lv["macro"] = MacroLight(macroH["today"])

		// 신호등별 빨간불 종목 수 + 하락 위험 상위 종목
		today := byH["today"]
		reds := map[string]int{}
		for _, s := range members {
			for k, l := range Lights(today[s.Symbol]) {
				if l.Color == "red" {
					reds[k]++
				}
			}
		}
		sort.SliceStable(members, func(i, j int) bool {
			return today[members[i].Symbol].DropRisk > today[members[j].Symbol].DropRisk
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
		if md := macroData(quotes, mk); len(md) > 0 {
			details["macro_data"] = md
		}
		// 시장 통계는 대표 지수(코스피·S&P500·나스닥·BTC)의 시세 점수 평균으로
		var sum float64
		var cnt int
		for _, p := range marketProxies[mk] {
			if _, ok := candles[p]; ok {
				sum += priceScore[p]
				cnt++
			}
		}
		if cnt > 0 {
			if odds := OddsFor(calib, mk, sum/float64(cnt)); len(odds) > 0 {
				details["odds"] = odds
			}
		}

		row := MarketRow{Market: mk, Scores: sc, Weather: WeatherOf(sc, macroH["today"]),
			Forecast: buildForecast(perH, macroH), Macro: macroH["today"], Levels: lv, Details: details, ComputedAt: now}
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
