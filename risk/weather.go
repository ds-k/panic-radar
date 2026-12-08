package main

import "math"

// Weather: 지표들을 한 줄로 요약한 "증시 날씨"
//
//	맑음 → 구름 조금 → 흐림 → 비 → 폭풍   (하락 쪽 위험이 커질수록)
//	폭염                                  (위험은 낮은데 과매수가 심할 때)
type Weather struct {
	Code    string `json:"code"`  // sunny | partly_cloudy | cloudy | rain | storm | heatwave
	Label   string `json:"label"` // 맑음 | 구름 조금 | 흐림 | 비 | 폭풍 | 폭염
	Emoji   string `json:"emoji"`
	Risk    int    `json:"risk"`    // 날씨 판정에 쓴 종합 위험 점수 (0~100)
	Summary string `json:"summary"` // 가장 눈에 띄는 지표 한 줄
}

// WeatherOf: macro는 시장 단위에서만 넣고, 종목은 0을 넣어요
func WeatherOf(s Scores, macro int) Weather {
	fear := math.Max(0, float64(50-s.FearGreed)) * 2 // 공포 쪽으로 기울수록 0→100
	var risk float64
	if macro > 0 {
		risk = 0.5*float64(s.DropRisk) + 0.2*float64(s.Volatility) + 0.15*float64(macro) + 0.15*fear
	} else {
		risk = 0.6*float64(s.DropRisk) + 0.25*float64(s.Volatility) + 0.15*fear
	}
	r := int(math.Round(risk))
	// 하락 위험이 빨간불이면 날씨도 최소 비, 아주 높으면 폭풍 (요약 문장과 어긋나지 않게)
	switch {
	case s.DropRisk >= 80 && r < 70:
		r = 70
	case s.DropRisk >= 65 && r < 52:
		r = 52
	}

	w := Weather{Risk: r, Summary: summary(s, macro)}
	switch {
	case r >= 70:
		w.Code, w.Label, w.Emoji = "storm", "폭풍", "⛈️"
	case s.Overbought >= 65 && r < 45:
		w.Code, w.Label, w.Emoji = "heatwave", "폭염", "🥵"
	case r >= 52:
		w.Code, w.Label, w.Emoji = "rain", "비", "🌧️"
	case r >= 35:
		w.Code, w.Label, w.Emoji = "cloudy", "흐림", "☁️"
	case r >= 20:
		w.Code, w.Label, w.Emoji = "partly_cloudy", "구름 조금", "⛅"
	default:
		w.Code, w.Label, w.Emoji = "sunny", "맑음", "☀️"
	}
	return w
}

// summary: 신호등 중 가장 높은(나쁜) 것을 증시 용어로 한 줄
func summary(s Scores, macro int) string {
	type item struct {
		name string
		v    int
	}
	items := []item{
		{"하락 위험", s.DropRisk},
		{"변동성", s.Volatility},
		{"과매수 위험", s.Overbought},
		{"뉴스 관심도", s.Attention},
		{"매크로 리스크", macro},
		{"공포 심리", int(math.Max(0, float64(50-s.FearGreed)) * 2)},
		{"탐욕 심리", int(math.Max(0, float64(s.FearGreed-50)) * 2)},
	}
	best := items[0]
	for _, it := range items[1:] {
		if it.v > best.v {
			best = it
		}
	}
	if best.v < 40 {
		return "눈에 띄는 위험 신호가 없어요"
	}
	level := "높아요"
	if best.v >= 70 {
		level = "매우 높아요"
	}
	return best.name + josa(best.name) + " " + level
}

// josa: 받침이 있으면 "이", 없으면 "가"
func josa(word string) string {
	r := []rune(word)
	last := r[len(r)-1]
	if last >= 0xAC00 && last <= 0xD7A3 && (last-0xAC00)%28 != 0 {
		return "이"
	}
	return "가"
}
