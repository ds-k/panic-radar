package main

// 백테스트: "시세 기반 하락 위험 점수가 높았던 날, 실제로 그 뒤 5일간 더 빠졌나?"
// 뉴스 점수는 뉴스가 쌓이면(수 주 뒤) 같은 방식으로 검증할 수 있어요.

import (
	"context"
	"fmt"
	"log"
	"math"

	"stockweather/internal/catalog"
)

type Bucket struct {
	Label     string
	Lo, Hi    float64
	N         int
	SumFwd    float64
	BigDrop   int // 5일 안에 -5% 이상 빠진 날
	Rebounded int // 5일 뒤 올라 있던 날
}

func (b Bucket) String() string {
	if b.N == 0 {
		return fmt.Sprintf("%-10s 표본 없음", b.Label)
	}
	return fmt.Sprintf("%-10s 표본 %5d일 · 5일 뒤 평균 %+5.2f%% · 5일 내 -5%% 이상 급락 %4.1f%% · 5일 뒤 상승 %4.1f%%",
		b.Label, b.N, 100*b.SumFwd/float64(b.N), 100*float64(b.BigDrop)/float64(b.N), 100*float64(b.Rebounded)/float64(b.N))
}

// EvalBacktest: 종목별 일봉(오름차순) → 점수 구간별 이후 5일 성과
func EvalBacktest(series map[string][]Candle) []Bucket {
	bs := []Bucket{
		{Label: "낮음 0-20", Lo: 0, Hi: 20},
		{Label: "보통 20-40", Lo: 20, Hi: 40},
		{Label: "높음 40-60", Lo: 40, Hi: 60},
		{Label: "매우 60+", Lo: 60, Hi: 101},
	}
	for _, cs := range series {
		for t := 61; t+5 < len(cs); t++ {
			score := 100 * PriceDropRisk(Features(cs[max(0, t-80):t+1]))
			base := cs[t].Close
			fwd := cs[t+5].Close/base - 1
			worst := 0.0
			for k := 1; k <= 5; k++ {
				worst = math.Min(worst, cs[t+k].Close/base-1)
			}
			for i := range bs {
				if score >= bs[i].Lo && score < bs[i].Hi {
					bs[i].N++
					bs[i].SumFwd += fwd
					if worst <= -0.05 {
						bs[i].BigDrop++
					}
					if fwd > 0 {
						bs[i].Rebounded++
					}
				}
			}
		}
	}
	return bs
}

func runBacktest(ctx context.Context, cat []catalog.Symbol) {
	series := map[string][]Candle{}
	for _, s := range cat {
		src, id := s.QuoteSource()
		if src == "upbit" { // 업비트는 200일까지라 코인은 야후 달러 시세로
			id = s.Symbol + "-USD"
		}
		cs, err := fetchCandles(ctx, "yahoo", id, "2y")
		if err != nil {
			log.Printf("%s 건너뜀: %v", s.Symbol, err)
			continue
		}
		series[s.Symbol] = cs
	}
	fmt.Printf("종목 %d개, 최근 2년 시세 기반 하락 위험 점수 검증\n", len(series))
	for _, b := range EvalBacktest(series) {
		fmt.Println(b)
	}
	fmt.Println("→ 점수가 높은 구간일수록 '급락' 비율이 커지면 점수가 제 역할을 하는 거예요.")
}
