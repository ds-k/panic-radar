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
func EvalBacktest(series map[string][]Candle) []Bucket { return EvalOdds(series, 5, -0.05) }

// EvalOdds: 점수 구간별로 "days일 안에 threshold 넘게 빠진 날"의 비율
func EvalOdds(series map[string][]Candle, days int, threshold float64) []Bucket {
	bs := []Bucket{
		{Label: "낮음 0-20", Lo: 0, Hi: 20},
		{Label: "보통 20-40", Lo: 20, Hi: 40},
		{Label: "높음 40-60", Lo: 40, Hi: 60},
		{Label: "매우 60+", Lo: 60, Hi: 101},
	}
	for _, cs := range series {
		for t := 61; t+days < len(cs); t++ {
			score := 100 * PriceDropRisk(Features(cs[max(0, t-80):t+1]))
			base := cs[t].Close
			fwd := cs[t+days].Close/base - 1
			worst := 0.0
			for k := 1; k <= days; k++ {
				worst = math.Min(worst, cs[t+k].Close/base-1)
			}
			for i := range bs {
				if score >= bs[i].Lo && score < bs[i].Hi {
					bs[i].N++
					bs[i].SumFwd += fwd
					if worst <= threshold {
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

// fetchHistory: 백테스트·통계용 2년 일봉 (코인은 업비트가 200일까지라 야후 달러 시세로)
func fetchHistory(ctx context.Context, cat []catalog.Symbol) map[string][]Candle {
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
	return series
}

// Calibrate: 시장별·기간별로 점수 구간의 과거 결과를 표로
//
//	이번 주 = 5일 안에 -5% / 이번 달 = 20일 안에 -10%
func Calibrate(cat []catalog.Symbol, series map[string][]Candle) []CalibRow {
	groups := map[string]map[string][]Candle{"ALL": {}, "KR": {}, "US": {}, "CRYPTO": {}}
	for _, s := range cat {
		cs, ok := series[s.Symbol]
		if !ok {
			continue
		}
		groups["ALL"][s.Symbol] = cs
		groups[s.Region()][s.Symbol] = cs
	}
	specs := []struct {
		h    string
		days int
		th   float64
	}{{"week", 5, -0.05}, {"month", 20, -0.10}}
	var out []CalibRow
	for _, mk := range []string{"ALL", "KR", "US", "CRYPTO"} {
		for _, sp := range specs {
			for _, b := range EvalOdds(groups[mk], sp.days, sp.th) {
				avg := 0.0
				if b.N > 0 {
					avg = b.SumFwd / float64(b.N)
				}
				out = append(out, CalibRow{Market: mk, Horizon: sp.h, BucketLo: int(b.Lo), BucketHi: int(b.Hi),
					Days: sp.days, Threshold: sp.th, N: b.N, Hits: b.BigDrop, AvgRet: avg})
			}
		}
	}
	return out
}

func runBacktest(ctx context.Context, cat []catalog.Symbol) {
	series := fetchHistory(ctx, cat)
	fmt.Printf("종목 %d개, 최근 2년 시세 기반 하락 위험 점수 검증\n", len(series))
	for _, b := range EvalBacktest(series) {
		fmt.Println(b)
	}
	fmt.Println("→ 점수가 높은 구간일수록 '급락' 비율이 커지면 점수가 제 역할을 하는 거예요.")
}
