package main

import (
	"fmt"
	"math"
	"sort"
)

// ───────── 시세 특징 ─────────

type PriceFeat struct {
	OK          bool    `json:"price_ok"`
	Close       float64 `json:"close"`
	Ret1d       float64 `json:"ret_1d"`
	Ret5d       float64 `json:"ret_5d"`
	Vol20Ann    float64 `json:"vol_20d_annual"` // 연환산 변동성
	DailyVol60  float64 `json:"daily_vol_60d"`  // 평소 하루 변동폭(표준편차)
	VolRatio    float64 `json:"vol_ratio"`      // 최근 5일 변동성 ÷ 평소(60일)
	RSI         float64 `json:"rsi_14"`
	DD20        float64 `json:"drawdown_20d"` // 20일 고점 대비
	VolumeRatio float64 `json:"volume_ratio"` // 오늘 거래량 ÷ 20일 평균
}

// rms: 실현 변동성(평균 0 가정). 표준편차는 '꾸준한 폭락'을 잔잔하다고 착각해서 안 써요
func rms(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	var v float64
	for _, x := range xs {
		v += x * x
	}
	return math.Sqrt(v / float64(len(xs)))
}

// Features: 오름차순 일봉으로 특징 계산 (최소 22개 필요)
func Features(cs []Candle) PriceFeat {
	n := len(cs)
	if n < 22 {
		return PriceFeat{}
	}
	closes := make([]float64, n)
	for i, c := range cs {
		closes[i] = c.Close
	}
	rets := make([]float64, 0, n-1)
	for i := 1; i < n; i++ {
		rets = append(rets, math.Log(closes[i]/closes[i-1]))
	}
	tail := func(xs []float64, k int) []float64 {
		if len(xs) < k {
			return xs
		}
		return xs[len(xs)-k:]
	}
	p := PriceFeat{OK: true, Close: closes[n-1]}
	p.Ret1d = closes[n-1]/closes[n-2] - 1
	p.Ret5d = closes[n-1]/closes[n-6] - 1
	p.Vol20Ann = rms(tail(rets, 20)) * math.Sqrt(252)
	p.DailyVol60 = rms(tail(rets, 60))
	if p.DailyVol60 > 0 {
		p.VolRatio = rms(tail(rets, 5)) / p.DailyVol60
	}
	p.RSI = rsi(closes, 14)
	hi := 0.0
	for _, c := range cs[n-20:] {
		hi = math.Max(hi, math.Max(c.High, c.Close))
	}
	if hi > 0 {
		p.DD20 = closes[n-1]/hi - 1
	}
	var vs float64
	for _, c := range cs[n-21 : n-1] {
		vs += c.Volume
	}
	if avg := vs / 20; avg > 0 {
		p.VolumeRatio = cs[n-1].Volume / avg
	}
	return p
}

// rsi: 와일더 방식 RSI
func rsi(c []float64, period int) float64 {
	if len(c) <= period {
		return 50
	}
	var gain, loss float64
	for i := 1; i <= period; i++ {
		d := c[i] - c[i-1]
		if d > 0 {
			gain += d
		} else {
			loss -= d
		}
	}
	gain /= float64(period)
	loss /= float64(period)
	for i := period + 1; i < len(c); i++ {
		d := c[i] - c[i-1]
		g, l := math.Max(d, 0), math.Max(-d, 0)
		gain = (gain*float64(period-1) + g) / float64(period)
		loss = (loss*float64(period-1) + l) / float64(period)
	}
	if loss == 0 {
		return 100
	}
	return 100 - 100/(1+gain/loss)
}

// ───────── 뉴스 특징 (DB 함수 risk_news_features 결과) ─────────

type NewsFeat struct {
	Symbol      string  `json:"symbol"`
	Neg         float64 `json:"neg"`      // 24시간 악재 압력 (영향도×연결강도×시간감쇠)
	Pos         float64 `json:"pos"`      // 24시간 호재 압력
	NegWeek     float64 `json:"neg_week"` // 3일 뒤에도 남아 있을 악재 압력 (기사별 반감기 반영)
	PosWeek     float64 `json:"pos_week"`
	NegMonth    float64 `json:"neg_month"` // 14일 뒤에도 남아 있을 악재 압력
	PosMonth    float64 `json:"pos_month"`
	Sentiment   float64 `json:"sentiment"`    // 가중 평균 감성
	NRecent     int     `json:"n_recent"`     // 24시간 사건 수
	NWeek       int     `json:"n_week"`       // 7일 사건 수
	MaxCoverage int     `json:"max_coverage"` // 한 사건을 보도한 최대 기사 수

	// 섹터·시장 파급(금리·관세 같은 거시 뉴스가 번진 것). 같은 이유끼리는 묶어서 계산돼 와요
	SpillNeg      float64 `json:"spill_neg"`
	SpillPos      float64 `json:"spill_pos"`
	SpillNegWeek  float64 `json:"spill_neg_week"`
	SpillPosWeek  float64 `json:"spill_pos_week"`
	SpillNegMonth float64 `json:"spill_neg_month"`
	SpillPosMonth float64 `json:"spill_pos_month"`
	HistoryH      float64 `json:"history_h"` // 수집을 시작한 지 몇 시간 됐나 ('평소' 판단용)
}

// NewsDrop: 뉴스로 본 하락 압력 (0~1)
// 직접 다룬 악재는 그대로, 섹터·시장 파급은 최대 0.55까지만 보태요.
// (거시 악재는 매크로 리스크에서 따로 보니, 종목마다 폭풍을 만들면 중복이에요)
func NewsDrop(direct, spill float64) float64 {
	return 1 - (1-sat(direct, 60))*(1-0.55*sat(spill, 80))
}

// NewsUp: 뉴스로 본 호재 쏠림 (0~1). 파급은 절반만 쳐요
func NewsUp(direct, spill float64) float64 { return sat(direct+0.5*spill, 80) }

// typicalDaily: 하루 평균 직접 기사(사건) 수. 수집 초기엔 '평소'를 모르니 하루 2건을 기본으로 깔아요
func typicalDaily(n NewsFeat) float64 {
	const prior = 2.0
	days := math.Max(0, math.Min(6, n.HistoryH/24-1)) // 오늘(24시간)을 뺀 과거 기간
	observed := 0.0
	if days >= 1 {
		observed = float64(n.NWeek-n.NRecent) / days
	}
	if days >= 3 {
		return math.Max(1, observed)
	}
	return math.Max(prior, observed)
}

// ───────── 신호등 지표 ─────────

type Scores struct {
	DropRisk   int `json:"drop_risk"`  // 하락 위험
	FearGreed  int `json:"fear_greed"` // 0 극도의 공포 ~ 100 극도의 탐욕
	Volatility int `json:"volatility"` // 변동성 경보
	Attention  int `json:"attention"`  // 뉴스 관심도
	Overbought int `json:"overbought"` // 과매수 위험
}

func c01(x float64) float64 { return math.Max(0, math.Min(1, x)) }
func cpm(x float64) float64 { return math.Max(-1, math.Min(1, x)) }
func sat(x, k float64) float64 {
	if x <= 0 {
		return 0
	}
	return 1 - math.Exp(-x/k)
}                       // 포화 곡선: 0→0, 커질수록 1에 가까워짐
func pct(x float64) int { return int(math.Round(100 * c01(x))) }

// PriceDropRisk: 시세만으로 본 하락 위험 (0~1). 백테스트도 이 함수를 써요
func PriceDropRisk(p PriceFeat) float64 {
	if !p.OK {
		return 0
	}
	drop := c01(-p.Ret1d / 0.08)  // 하루 -8%면 최대
	slide := c01(-p.Ret5d / 0.15) // 5일 -15%면 최대
	dd := c01(-p.DD20 / 0.20)     // 20일 고점 대비 -20%면 최대
	volSpike := c01((p.VolRatio - 1) / 2)
	sellVolume := 0.0
	if p.Ret1d < 0 {
		sellVolume = c01((p.VolumeRatio - 1) / 3) // 떨어지면서 거래량 폭증 = 투매
	}
	return 0.25*drop + 0.2*slide + 0.2*dd + 0.15*volSpike + 0.2*sellVolume
}

func ComputeSymbol(n NewsFeat, p PriceFeat) Scores {
	var s Scores
	news := NewsDrop(n.Neg, n.SpillNeg) // 영향도 60짜리 직접 악재 1건 ≈ 0.63

	// 1) 하락 위험: 악재 뉴스 압력 + 투매 흔적
	if p.OK {
		price := PriceDropRisk(p)
		// 둘이 겹치면 가장 높고, 한쪽만 강해도(뉴스 없는 폭락, 시세 반영 전 악재) 빨간불까지 켜져요
		s.DropRisk = pct(math.Max(0.55*news+0.45*price, 0.85*math.Max(price, news)))
	} else {
		s.DropRisk = pct(news)
	}

	// 2) 공포·탐욕: 쓸 수 있는 요소의 평균
	var parts []float64
	if n.NRecent > 0 {
		parts = append(parts, 50+50*cpm(n.Sentiment))
		parts = append(parts, 50+50*cpm((n.Pos-n.Neg)/100))
	}
	if p.OK {
		parts = append(parts, 50+50*cpm(p.Ret5d/0.10)) // 모멘텀
		parts = append(parts, p.RSI)
		parts = append(parts, 50-50*cpm((p.VolRatio-1)/1.5)) // 변동성 커지면 공포
	}
	s.FearGreed = 50
	if len(parts) > 0 {
		var sum float64
		for _, x := range parts {
			sum += x
		}
		s.FearGreed = int(math.Round(sum / float64(len(parts))))
	}

	// 3) 변동성 경보: 평소보다 얼마나 출렁이나, 오늘 움직임이 몇 배인가
	if p.OK {
		v1 := c01((p.VolRatio - 0.8) / 1.7)
		v2 := 0.0
		if p.DailyVol60 > 0 {
			v2 = c01((math.Abs(p.Ret1d)/p.DailyVol60 - 1) / 3)
		}
		s.Volatility = pct(math.Max(v1, v2))
	}

	// 4) 뉴스 관심도: 평소 대비 기사(사건) 수 + 한 사건에 몰린 보도량
	if n.NRecent > 0 {
		avg := typicalDaily(n)
		b := sat(float64(n.NRecent)/avg-1, 2.5) + math.Min(0.25, float64(n.MaxCoverage-1)*0.05)
		if n.NRecent < 3 {
			b = math.Min(b, 0.3) // 기사 한두 건으로 관심 급증이라 하지 않아요
		}
		s.Attention = pct(b)
	}

	// 5) 과매수 위험: 과매수 + 단기 급등 + 호재 쏠림 + 매수 거래량
	posNews := NewsUp(n.Pos, n.SpillPos)
	if p.OK {
		buyVolume := 0.0
		if p.Ret1d > 0 {
			buyVolume = c01((p.VolumeRatio - 1) / 3)
		}
		s.Overbought = pct(0.35*c01((p.RSI-60)/25) + 0.3*c01(p.Ret5d/0.2) + 0.2*posNews + 0.15*buyVolume)
	} else {
		s.Overbought = pct(0.4 * posNews)
	}
	return s
}

// Reasons: "왜 이 신호인가"를 사람이 읽는 문장으로
func Reasons(n NewsFeat, p PriceFeat, s Scores) []string {
	var r []string
	if n.Neg >= 40 {
		r = append(r, fmt.Sprintf("최근 24시간 이 종목을 직접 다룬 악재 뉴스가 많아요 (압력 %.0f)", n.Neg))
	}
	if n.SpillNeg >= 60 {
		r = append(r, "금리·관세 같은 시장 전반의 악재가 이 업종에도 번지고 있어요")
	}
	if p.OK {
		if p.Ret1d <= -0.03 {
			r = append(r, fmt.Sprintf("오늘 %.1f%% 하락했어요", p.Ret1d*100))
		}
		if p.Ret5d <= -0.08 {
			r = append(r, fmt.Sprintf("5일간 %.1f%% 빠졌어요", p.Ret5d*100))
		}
		if p.Ret5d >= 0.12 {
			r = append(r, fmt.Sprintf("5일간 %.1f%% 급등했어요", p.Ret5d*100))
		}
		if p.VolRatio >= 1.8 {
			r = append(r, fmt.Sprintf("변동성이 평소의 %.1f배예요", p.VolRatio))
		}
		if p.VolumeRatio >= 2.5 {
			r = append(r, fmt.Sprintf("거래량이 평소의 %.1f배예요", p.VolumeRatio))
		}
		if p.RSI >= 75 {
			r = append(r, fmt.Sprintf("RSI %.0f로 과매수 구간이에요", p.RSI))
		}
		if p.RSI <= 25 {
			r = append(r, fmt.Sprintf("RSI %.0f로 과매도 구간이에요", p.RSI))
		}
	}
	if s.Attention >= 60 {
		r = append(r, "평소보다 관련 기사가 확 늘었어요")
	}
	if len(r) == 0 {
		r = append(r, "눈에 띄는 위험 신호는 없어요")
	}
	return r
}

// ───────── 신호등 색 ─────────

type Light struct {
	Color string `json:"color"` // green | yellow | red
	Label string `json:"label"`
}

func level3(v, y, rd int, g, ym, rm string) Light {
	switch {
	case v >= rd:
		return Light{"red", rm}
	case v >= y:
		return Light{"yellow", ym}
	}
	return Light{"green", g}
}

func Lights(s Scores) map[string]Light {
	m := map[string]Light{
		"drop_risk":  level3(s.DropRisk, 40, 65, "안정", "주의", "위험"),
		"volatility": level3(s.Volatility, 40, 70, "낮음", "확대", "급등"),
		"attention":  level3(s.Attention, 40, 70, "평소", "증가", "급증"),
		"overbought": level3(s.Overbought, 40, 65, "낮음", "주의", "과매수"),
	}
	fg := s.FearGreed
	switch {
	case fg < 20:
		m["fear_greed"] = Light{"red", "극도의 공포"}
	case fg < 40:
		m["fear_greed"] = Light{"yellow", "공포"}
	case fg <= 60:
		m["fear_greed"] = Light{"green", "중립"}
	case fg <= 80:
		m["fear_greed"] = Light{"yellow", "탐욕"}
	default:
		m["fear_greed"] = Light{"red", "극도의 탐욕"}
	}
	return m
}

func MacroLight(v int) Light { return level3(v, 40, 65, "낮음", "주의", "높음") }

// KimchiLight: 김치 프리미엄(%) — 높으면 국내 과열, 마이너스(역프)면 국내 공포
func KimchiLight(p float64) Light {
	switch {
	case p >= 6:
		return Light{"red", "국내 과열"}
	case p >= 3:
		return Light{"yellow", "프리미엄 높음"}
	case p <= -3:
		return Light{"red", "역프리미엄(국내 공포)"}
	case p <= -1:
		return Light{"yellow", "역프리미엄"}
	}
	return Light{"green", "정상"}
}

// ───────── 시장 단위 집계 ─────────

type MarketInput struct {
	Members []Scores
	Proxies []Scores // 지수 대표(코스피, S&P500, 나스닥, BTC)
	Macro   int
}

func mean(xs []int) float64 {
	if len(xs) == 0 {
		return 0
	}
	var s float64
	for _, x := range xs {
		s += float64(x)
	}
	return s / float64(len(xs))
}

// topMean: 상위 k개 평균 (일부 종목만 과열돼도 잡히게)
func topMean(xs []int, k int) float64 {
	c := append([]int(nil), xs...)
	sort.Sort(sort.Reverse(sort.IntSlice(c)))
	if len(c) > k {
		c = c[:k]
	}
	return mean(c)
}

func ComputeMarket(in MarketInput) Scores {
	pick := func(ss []Scores, f func(Scores) int) []int {
		out := make([]int, len(ss))
		for i, s := range ss {
			out[i] = f(s)
		}
		return out
	}
	blend := func(f func(Scores) int) float64 {
		m := mean(pick(in.Members, f))
		if len(in.Proxies) == 0 {
			return m
		}
		return 0.5*m + 0.5*mean(pick(in.Proxies, f))
	}
	pn := blend(func(s Scores) int { return s.DropRisk })
	return Scores{
		DropRisk:   int(math.Round(0.75*pn + 0.25*float64(in.Macro))),
		FearGreed:  int(math.Round(blend(func(s Scores) int { return s.FearGreed }))),
		Volatility: int(math.Round(blend(func(s Scores) int { return s.Volatility }))),
		Attention:  int(math.Round(topMean(pick(in.Members, func(s Scores) int { return s.Attention }), 5))),
		Overbought: int(math.Round(topMean(pick(in.Members, func(s Scores) int { return s.Overbought }), 5))),
	}
}

// macroK: 매크로 뉴스 압력의 포화 기준. 사건 종류(금리·관세·전쟁…)별로 묶인 압력의 합이라
// 종류 서너 개가 동시에 강하게 나와야 빨간불이 켜지게 잡았어요
const macroK = 220.0

// MacroScore: 매크로(금리·전쟁·환율 등) 악재 뉴스 압력 + (미국·전체 시장은) VIX
func MacroScore(pressure, vix float64, useVIX bool) int {
	news := sat(pressure, macroK)
	if useVIX && vix > 0 {
		return pct(0.6*news + 0.4*c01((vix-14)/20)) // VIX 14 평온 ~ 34 공포
	}
	return pct(news)
}

func KimchiPremium(upbitKRW, usd, usdkrw float64) (float64, bool) {
	if upbitKRW <= 0 || usd <= 0 || usdkrw <= 0 {
		return 0, false
	}
	return math.Round((upbitKRW/(usd*usdkrw)-1)*10000) / 100, true
}
