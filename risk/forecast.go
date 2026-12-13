package main

import (
	"fmt"
	"math"
)

// ───────── 기간별 예보: 오늘 · 이번 주(+3일) · 이번 달(+14일) ─────────
//
// 뉴스 압력은 DB 함수가 기사별 반감기(단기 12시간·중기 3일·장기 14일)로 미리 계산해 줘요.
// 시세 흔적은 시간이 지나면 옅어진다고 보고 기간별로 줄여요.

type Forecast struct {
	Horizon  string  `json:"horizon"` // today | week | month
	Label    string  `json:"label"`   // 오늘 | 이번 주 | 이번 달
	Weather  Weather `json:"weather"`
	DropRisk int     `json:"drop_risk"`
}

type ForecastSet struct {
	Items []Forecast `json:"items"`
	Note  string     `json:"note"`
}

type horizonSpec struct {
	key, label string
	priceKeep  float64 // 시세 흔적(급락·투매)이 남는 비율
	volKeep    float64 // 변동성이 남는 비율 (변동성은 뭉쳐 다녀서 조금 더 오래가요)
}

var horizons = []horizonSpec{
	{"today", "오늘", 1, 1},
	{"week", "이번 주", 0.6, 0.7},
	{"month", "이번 달", 0.3, 0.4},
}

func (n NewsFeat) at(h string) (neg, pos, spillNeg, spillPos float64) {
	switch h {
	case "week":
		return n.NegWeek, n.PosWeek, n.SpillNegWeek, n.SpillPosWeek
	case "month":
		return n.NegMonth, n.PosMonth, n.SpillNegMonth, n.SpillPosMonth
	}
	return n.Neg, n.Pos, n.SpillNeg, n.SpillPos
}

func (m MacroFeat) at(h string) float64 {
	switch h {
	case "week":
		return m.PressureWeek
	case "month":
		return m.PressureMonth
	}
	return m.Pressure
}

// HorizonScores: 오늘 지표를 기준으로 이후 기간의 지표를 추정해요
func HorizonScores(n NewsFeat, p PriceFeat, today Scores, h horizonSpec) Scores {
	if h.key == "today" {
		return today
	}
	neg, pos, sneg, spos := n.at(h.key)
	news := NewsDrop(neg, sneg)
	price := 0.0
	if p.OK {
		price = PriceDropRisk(p) * h.priceKeep
	}
	keep := func(v int, k float64) int { return int(math.Round(float64(v) * k)) }
	return Scores{
		DropRisk:   pct(math.Max(0.55*news+0.45*price, 0.85*math.Max(price, news))),
		FearGreed:  int(math.Round(50 + float64(today.FearGreed-50)*h.priceKeep)), // 시간이 지나면 중립 쪽으로
		Volatility: keep(today.Volatility, h.volKeep),
		Attention:  keep(today.Attention, h.priceKeep*0.5), // 관심은 빨리 식어요
		Overbought: pct(math.Max(float64(today.Overbought)/100*h.priceKeep, 0.4*NewsUp(pos, spos))),
	}
}

func buildForecast(scores map[string]Scores, macro map[string]int) ForecastSet {
	var fs ForecastSet
	for _, h := range horizons {
		s := scores[h.key]
		fs.Items = append(fs.Items, Forecast{Horizon: h.key, Label: h.label, Weather: WeatherOf(s, macro[h.key]), DropRisk: s.DropRisk})
	}
	fs.Note = forecastNote(fs.Items)
	return fs
}

// forecastNote: 예보 흐름을 한 줄로 (단기 충격인지, 오래가는 악재인지)
func forecastNote(items []Forecast) string {
	if len(items) < 3 {
		return ""
	}
	t, w, m := weatherRank[items[0].Weather.Code], weatherRank[items[1].Weather.Code], weatherRank[items[2].Weather.Code]
	switch {
	case t >= 3 && m <= 1:
		return "단기 충격이 커요. 지금 뉴스만 보면 시간이 지나며 옅어지는 흐름이에요"
	case t >= 3 && m >= 3:
		return "금리·정책처럼 오래가는 악재가 섞여 있어 이번 달까지 이어질 수 있어요"
	case t >= 3:
		return "이번 주까지는 영향이 남고, 이번 달엔 조금 옅어지는 흐름이에요"
	case m > t:
		return "오늘보다 이후가 더 흐려요. 장기 악재가 쌓이고 있는지 지켜볼 만해요"
	case t == w && w == m:
		return "당분간 비슷한 날씨가 이어질 흐름이에요"
	}
	return "큰 변화 없이 점차 맑아지는 흐름이에요"
}

// ───────── "시세 흐름이 비슷했던 날"의 과거 결과 ─────────

type CalibRow struct {
	Market    string  `json:"market"`
	Horizon   string  `json:"horizon"`
	BucketLo  int     `json:"bucket_lo"`
	BucketHi  int     `json:"bucket_hi"`
	Days      int     `json:"days"`
	Threshold float64 `json:"threshold"`
	N         int     `json:"n"`
	Hits      int     `json:"hits"`
	AvgRet    float64 `json:"avg_ret"`
}

type Odds struct {
	Horizon string  `json:"horizon"`
	Pct     int     `json:"pct"` // 과거 비슷한 날 중 실제로 빠진 비율
	N       int     `json:"n"`
	Days    int     `json:"days"`
	Drop    float64 `json:"drop"` // -0.05 → 5%
	Text    string  `json:"text"`
}

const minSample = 30 // 표본이 이보다 적으면 확률을 말하지 않아요

// OddsFor: 오늘의 시세 기반 점수가 속한 구간의 과거 결과
func OddsFor(calib map[string][]CalibRow, market string, priceScore float64) []Odds {
	var out []Odds
	for _, h := range []string{"week", "month"} {
		for _, c := range calib[market+"|"+h] {
			if priceScore < float64(c.BucketLo) || priceScore >= float64(c.BucketHi) || c.N < minSample {
				continue
			}
			p := int(math.Round(100 * float64(c.Hits) / float64(c.N)))
			unit := "거래일"
			if market == "CRYPTO" {
				unit = "일"
			}
			out = append(out, Odds{
				Horizon: h, Pct: p, N: c.N, Days: c.Days, Drop: c.Threshold,
				Text: fmt.Sprintf("시세 흐름이 비슷했던 날 중 %d%%는 %d%s 안에 %.0f%% 넘게 빠졌어요 (표본 %d일)",
					p, c.Days, unit, -c.Threshold*100, c.N),
			})
		}
	}
	return out
}
