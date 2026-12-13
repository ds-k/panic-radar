// 증시날씨 4단계: 위험도 엔진 (신호등 지표)
//
//	go run ./risk -dry           # DB 없이 실시간 시세만으로 신호등 출력
//	go run ./risk -once          # 시세 갱신 + 뉴스 점수 합쳐서 DB 저장
//	go run ./risk -backtest      # 과거 2년 시세로 하락 위험 점수가 맞았는지 확인
//
// 시세는 모두 무료 소스(Yahoo·Upbit·Coinbase)라 비용 0원이에요.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata"

	"stockweather/internal/catalog"
	"stockweather/internal/supa"
)

var dataGoKey string // 공공데이터포털 키 (없으면 백업 꺼짐)

// 한국 시간 (서버에 tzdata가 없어도 동작)
var seoul = func() *time.Location {
	if l, err := time.LoadLocation("Asia/Seoul"); err == nil {
		return l
	}
	return time.FixedZone("KST", 9*3600)
}()

func main() {
	dry := flag.Bool("dry", false, "DB 없이 시세만으로 계산해서 출력")
	once := flag.Bool("once", false, "한 번 계산하고 종료")
	every := flag.Duration("every", 10*time.Minute, "반복 주기")
	refresh := flag.Duration("price-refresh", 30*time.Minute, "시세를 다시 받는 최소 간격 (무료 API 배려)")
	backtestFlag := flag.Bool("backtest", false, "과거 시세로 하락 위험 점수 검증")
	calibrate := flag.Bool("calibrate", false, "2년 시세로 '비슷한 날의 과거 결과' 통계를 만들어 DB에 저장 (주 1회)")
	flag.Parse()
	loadDotEnv(".env")

	dataGoKey = os.Getenv("DATA_GO_KR_KEY")
	cat, err := catalog.Load()
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch {
	case *backtestFlag:
		runBacktest(ctx, cat)
		return
	case *dry:
		candles, quotes, failed := fetchAll(ctx, cat, "6mo")
		log.Printf("시세 %d개 성공 / %d개 실패", len(candles), len(failed))
		snap := Compute(cat, candles, nil, nil, quotes, nil, time.Now())
		printSnapshot(cat, snap)
		return
	}

	c, err := supa.New(os.Getenv("SUPABASE_URL"), os.Getenv("SUPABASE_SERVICE_ROLE_KEY"))
	if err != nil {
		log.Fatalf("%v (DB 없이 보려면 -dry)", err)
	}
	st := &Store{c: c}
	if *calibrate {
		rows := Calibrate(cat, fetchHistory(ctx, cat))
		if err := st.SaveCalibration(ctx, rows); err != nil {
			log.Fatalf("통계 저장 실패: %v", err)
		}
		for _, r := range rows {
			if r.N > 0 {
				log.Printf("[%s/%s] 점수 %d~%d: 표본 %d일 중 %.0f%%가 %d일 안에 %.0f%% 넘게 하락",
					r.Market, r.Horizon, r.BucketLo, r.BucketHi, r.N, 100*float64(r.Hits)/float64(r.N), r.Days, -r.Threshold*100)
			}
		}
		return
	}
	run := func() {
		if err := runOnce(ctx, st, cat, *refresh); err != nil {
			log.Printf("실패: %v", err)
		}
		// 정리는 실패해도 지표 계산엔 영향이 없어요
		if res, err := st.Cleanup(ctx); err != nil {
			log.Printf("오래된 데이터 정리 실패: %v", err)
		} else {
			log.Printf("오래된 데이터 정리: %s", res)
		}
	}
	run()
	if *once {
		return
	}
	t := time.NewTicker(*every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}

func runOnce(ctx context.Context, st *Store, cat []catalog.Symbol, refresh time.Duration) error {
	last, err := st.LastPriceUpdate(ctx)
	if err != nil {
		return err
	}
	if time.Since(last) >= refresh {
		candles, quotes, failed := fetchAll(ctx, cat, "6mo")
		var rows []priceRow
		cutoff := time.Now().AddDate(0, 0, -150).Format("2006-01-02")
		for sym, cs := range candles {
			for _, c := range cs {
				if c.Date >= cutoff {
					rows = append(rows, priceRow{Symbol: sym, Candle: c})
				}
			}
		}
		if err := st.UpsertPrices(ctx, rows); err != nil {
			return fmt.Errorf("시세 저장: %w", err)
		}
		if err := st.SaveQuotes(ctx, quotes); err != nil {
			return fmt.Errorf("지표 저장: %w", err)
		}
		log.Printf("시세 갱신: %d개 종목 (%d개 실패 %v)", len(candles), len(failed), failed)
	}

	candles, err := st.LoadPrices(ctx, time.Now().AddDate(0, 0, -150).Format("2006-01-02"))
	if err != nil {
		return fmt.Errorf("시세 읽기: %w", err)
	}
	nf, err := st.NewsFeatures(ctx)
	if err != nil {
		return fmt.Errorf("뉴스 특징: %w", err)
	}
	mf, err := st.MacroFeatures(ctx)
	if err != nil {
		return fmt.Errorf("매크로 특징: %w", err)
	}
	quotes, err := st.LoadQuotes(ctx)
	if err != nil {
		return fmt.Errorf("지표 읽기: %w", err)
	}
	calib, err := st.LoadCalibration(ctx)
	if err != nil {
		log.Printf("과거 통계 읽기 실패(통계 없이 진행): %v", err)
	}
	snap := Compute(cat, candles, nf, mf, quotes, calib, time.Now().UTC())
	notifier := NewNotifierFromEnv() // 텔레그램 키가 없으면 nil → 알림 꺼짐
	var prev map[string]string
	if notifier != nil {
		if prev, err = st.MarketWeather(ctx); err != nil {
			log.Printf("이전 날씨 읽기 실패(알림 건너뜀): %v", err)
		}
	}
	if err := st.Save(ctx, snap); err != nil {
		return fmt.Errorf("결과 저장: %w", err)
	}
	if notifier != nil && prev != nil {
		for _, msg := range WeatherAlerts(prev, snap.Markets, os.Getenv("SITE_URL")) {
			if err := notifier.Send(ctx, msg); err != nil {
				log.Printf("알림 실패: %v", err)
			} else {
				log.Printf("알림 보냄: %s", strings.SplitN(msg, "\n", 2)[0])
			}
		}
	}
	for _, m := range snap.Markets {
		log.Printf("[%s] 예보 %s → %s → %s", m.Market, m.Forecast.Items[0].Weather.Label, m.Forecast.Items[1].Weather.Label, m.Forecast.Items[2].Weather.Label)
		log.Printf("[%s] %s %s · 하락위험 %d · 공포탐욕 %d · 변동성 %d · 관심도 %d · 과매수 %d · 매크로 %d",
			m.Market, m.Weather.Emoji, m.Weather.Label, m.DropRisk, m.FearGreed, m.Volatility, m.Attention, m.Overbought, m.Macro)
	}
	return nil
}

// fetchAll: 모든 종목 시세 + VIX·환율·BTC 달러가를 동시에 (무료 API라 3개씩만)
func fetchAll(ctx context.Context, cat []catalog.Symbol, rng string) (map[string][]Candle, map[string]float64, []string) {
	var mu sync.Mutex
	candles := map[string][]Candle{}
	var failed []string
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for _, s := range cat {
		wg.Add(1)
		go func(s catalog.Symbol) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			src, id := s.QuoteSource()
			cs, err := fetchCandles(ctx, src, id, rng)
			// 국내 종목·지수는 Yahoo가 막히면 공공데이터포털(공식) 시세로 한 번 더
			if (err != nil || len(cs) == 0) && dataGoKey != "" {
				if b, berr := fetchDataGoKR(ctx, dataGoKey, s); berr == nil && len(b) > 0 {
					cs, err = b, nil
					log.Printf("%s: Yahoo 대신 공공데이터 시세 사용", s.Symbol)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil || len(cs) == 0 {
				failed = append(failed, s.Symbol)
				return
			}
			candles[s.Symbol] = cs
		}(s)
	}
	quotes := map[string]float64{}
	var qmu sync.Mutex
	setQ := func(k string, v float64, err error) {
		qmu.Lock()
		defer qmu.Unlock()
		if err == nil && v > 0 {
			quotes[k] = v
		} else {
			log.Printf("%s 시세 실패: %v", k, err)
		}
	}
	var macro map[string]float64
	wg.Add(4)
	go func() { defer wg.Done(); v, err := lastClose(ctx, "^VIX"); setQ("VIX", v, err) }()
	go func() {
		defer wg.Done()
		cs, err := fetchCandles(ctx, "yahoo", "KRW=X", "1mo")
		if err != nil || len(cs) == 0 {
			setQ("USDKRW", 0, err)
			return
		}
		last := cs[len(cs)-1].Close
		setQ("USDKRW", last, nil)
		if len(cs) >= 6 && cs[len(cs)-6].Close > 0 {
			qmu.Lock()
			quotes["USDKRW_CHG5"] = last/cs[len(cs)-6].Close - 1 // 5일 원화 약세(+) 비율
			qmu.Unlock()
		}
	}()
	go func() { defer wg.Done(); v, err := fetchCoinbaseSpot(ctx, "BTC-USD"); setQ("BTC_USD", v, err) }()
	go func() { defer wg.Done(); macro = fetchMacroData(ctx) }() // FRED·ECOS (키 있을 때만)
	wg.Wait()
	for k, v := range macro {
		quotes[k] = v
	}
	return candles, quotes, failed
}

func dot(l Light) string {
	switch l.Color {
	case "red":
		return "🔴"
	case "yellow":
		return "🟡"
	}
	return "🟢"
}

func printSnapshot(cat []catalog.Symbol, snap Snapshot) {
	name := map[string]string{}
	for _, s := range cat {
		name[s.Symbol] = s.Name
	}
	fmt.Println("시장     날씨       하락위험 공포탐욕  변동성   관심도   과매수   매크로")
	for _, m := range snap.Markets {
		l := m.Levels
		fmt.Printf("%-8s %s %-6s %s%3d  %s%3d    %s%3d   %s%3d    %s%3d    %s%3d", m.Market, m.Weather.Emoji, m.Weather.Label,
			dot(l["drop_risk"]), m.DropRisk, dot(l["fear_greed"]), m.FearGreed, dot(l["volatility"]), m.Volatility,
			dot(l["attention"]), m.Attention, dot(l["overbought"]), m.Overbought, dot(l["macro"]), m.Macro)
		if m.Kimchi != nil {
			fmt.Printf("  김프 %s%.2f%%", dot(l["kimchi"]), *m.Kimchi)
		}
		fmt.Println()
	}
	fmt.Println()
	for _, r := range snap.Symbols {
		l := r.Levels
		fmt.Printf("%-8s %-12s %s %s%3d  %s%3d  %s%3d  %s%3d  %s%3d  %s\n", r.Symbol, name[r.Symbol], r.Weather.Emoji,
			dot(l["drop_risk"]), r.DropRisk, dot(l["fear_greed"]), r.FearGreed, dot(l["volatility"]), r.Volatility,
			dot(l["attention"]), r.Attention, dot(l["overbought"]), r.Overbought, strings.Join(r.Details["reasons"].([]string), " · "))
	}
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if _, exists := os.LookupEnv(k); !exists {
			os.Setenv(k, strings.Trim(strings.TrimSpace(v), `"'`))
		}
	}
}
