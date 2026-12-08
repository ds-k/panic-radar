package main

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"stockweather/internal/catalog"
)

// series: 시작가에서 매일 r[i]만큼 움직이는 일봉 (거래량은 vol[i], 없으면 1000)
func series(start float64, rets []float64, vols map[int]float64) []Candle {
	cs := make([]Candle, 0, len(rets)+1)
	p := start
	d := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cs = append(cs, Candle{Date: d.Format("2006-01-02"), Open: p, High: p, Low: p, Close: p, Volume: 1000})
	for i, r := range rets {
		np := p * (1 + r)
		v := 1000.0
		if x, ok := vols[i]; ok {
			v = x
		}
		d = d.AddDate(0, 0, 1)
		cs = append(cs, Candle{Date: d.Format("2006-01-02"), Open: p, High: math.Max(p, np), Low: math.Min(p, np), Close: np, Volume: v})
		p = np
	}
	return cs
}

// calm: 하루 ±0.5% 정도로 잔잔하게 출렁이는 n일
func calm(n int) []float64 {
	r := make([]float64, n)
	for i := range r {
		if i%2 == 0 {
			r[i] = 0.005
		} else {
			r[i] = -0.004
		}
	}
	return r
}

func TestCrashLightsUpDropRisk(t *testing.T) {
	rets := append(calm(80), -0.03, -0.04, -0.05, -0.06, -0.09)
	n := len(rets)
	cs := series(100, rets, map[int]float64{n - 1: 6000, n - 2: 4000})
	p := Features(cs)
	if !p.OK || p.Ret5d > -0.2 || p.VolumeRatio < 4 || p.VolRatio < 3 {
		t.Fatalf("특징 이상: %+v", p)
	}
	s := ComputeSymbol(NewsFeat{Neg: 120, Pos: 0, Sentiment: -0.7, NRecent: 6, NWeek: 8, MaxCoverage: 5}, p)
	l := Lights(s)
	if l["drop_risk"].Color != "red" || l["volatility"].Color != "red" {
		t.Errorf("폭락인데 신호등이 %+v (%+v)", l, s)
	}
	if s.FearGreed >= 25 || s.Overbought > 10 {
		t.Errorf("폭락은 공포 쪽이어야: %+v", s)
	}
	if s.Attention < 50 {
		t.Errorf("기사 폭증인데 과열 낮음: %d", s.Attention)
	}
}

func TestRallyLightsUpOverbought(t *testing.T) {
	rets := append(calm(80), 0.04, 0.05, 0.04, 0.06, 0.07)
	n := len(rets)
	cs := series(100, rets, map[int]float64{n - 1: 5000})
	s := ComputeSymbol(NewsFeat{Pos: 150, Sentiment: 0.7, NRecent: 4, NWeek: 6}, Features(cs))
	if Lights(s)["overbought"].Color != "red" || s.FearGreed < 75 || s.DropRisk > 20 {
		t.Errorf("급등인데 %+v", s)
	}
}

func TestCalmIsGreen(t *testing.T) {
	s := ComputeSymbol(NewsFeat{}, Features(series(100, calm(90), nil)))
	for k, l := range Lights(s) {
		if l.Color != "green" {
			t.Errorf("잔잔한데 %s=%+v (%+v)", k, l, s)
		}
	}
}

func TestNoPriceUsesNewsOnly(t *testing.T) {
	s := ComputeSymbol(NewsFeat{Neg: 200, NRecent: 1, NWeek: 1, Sentiment: -0.8}, PriceFeat{})
	if s.DropRisk < 90 || s.Volatility != 0 {
		t.Errorf("%+v", s)
	}
	if s.Attention > 30 {
		t.Errorf("기사 1건으로 과열 판정: %d", s.Attention)
	}
}

func TestRSI(t *testing.T) {
	up := make([]float64, 30)
	for i := range up {
		up[i] = float64(100 + i)
	}
	if rsi(up, 14) != 100 {
		t.Error("계속 오르면 RSI 100")
	}
	if v := rsi([]float64{1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2}, 14); v < 40 || v > 60 {
		t.Errorf("오르내림 반복 RSI %v", v)
	}
}

func TestKimchi(t *testing.T) {
	k, ok := KimchiPremium(147_000_000, 100_000, 1400)
	if !ok || k != 5 || KimchiLight(k).Color != "yellow" {
		t.Errorf("%v %v", k, KimchiLight(k))
	}
	if KimchiLight(-3.5).Color != "red" || KimchiLight(0.8).Color != "green" {
		t.Error("김프 신호등")
	}
	if _, ok := KimchiPremium(1, 0, 1400); ok {
		t.Error("달러 시세 없으면 계산하면 안 돼요")
	}
}

func TestComputeMarkets(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	crash := series(100, append(calm(80), -0.05, -0.06, -0.08, -0.07, -0.1), map[int]float64{84: 8000})
	candles := map[string][]Candle{
		"000660": crash, "005930": crash, "KOSPI": crash,
		"NVDA": series(100, calm(90), nil), "SPY": series(100, calm(90), nil),
		"BTC": series(147_000_000, calm(90), nil),
	}
	nf := map[string]NewsFeat{"000660": {Neg: 150, NRecent: 5, NWeek: 6, Sentiment: -0.8}}
	mf := []MacroFeat{{Region: "국내", Pressure: 300, Events: []string{"fx_shock"}}}
	btcClose := candles["BTC"][len(candles["BTC"])-1].Close
	quotes := map[string]float64{"VIX": 15, "USDKRW": 1400, "BTC_USD": btcClose / 1400 / 1.02}
	snap := Compute(cat, candles, nf, mf, quotes, nil, time.Now())

	if len(snap.Symbols) != len(cat) || len(snap.Markets) != 4 {
		t.Fatalf("%d %d", len(snap.Symbols), len(snap.Markets))
	}
	m := map[string]MarketRow{}
	for _, r := range snap.Markets {
		m[r.Market] = r
	}
	if m["KR"].DropRisk <= m["US"].DropRisk {
		t.Errorf("국내 폭락인데 KR %d <= US %d", m["KR"].DropRisk, m["US"].DropRisk)
	}
	if m["KR"].Macro < 80 || m["US"].Macro > 20 {
		t.Errorf("거시: KR %d US %d", m["KR"].Macro, m["US"].Macro)
	}
	if m["CRYPTO"].Kimchi == nil || math.Abs(*m["CRYPTO"].Kimchi-2) > 0.01 {
		t.Errorf("김프 %v", m["CRYPTO"].Kimchi)
	}
	top := m["KR"].Details["top_drop_risk"].([]string)
	if top[0] != "000660" {
		t.Errorf("패닉 1위가 하이닉스가 아님: %v", top)
	}
}

func TestBacktestBuckets(t *testing.T) {
	// 급락 뒤 계속 빠지는 패턴을 섞어서, 높은 점수 구간의 급락 비율이 더 높게 나오는지
	var rets []float64
	for k := 0; k < 6; k++ {
		rets = append(rets, calm(60)...)
		rets = append(rets, -0.05, -0.06, -0.07, -0.06, -0.05, -0.04, -0.03, -0.02)
	}
	bs := EvalBacktest(map[string][]Candle{"X": series(100, rets, nil)})
	low, high := bs[0], bs[2]
	high.N += bs[3].N
	high.BigDrop += bs[3].BigDrop
	if low.N == 0 || high.N == 0 {
		t.Fatalf("구간 비어있음: %v", bs)
	}
	if float64(high.BigDrop)/float64(high.N) <= float64(low.BigDrop)/float64(low.N) {
		t.Errorf("높은 점수 구간 급락률이 더 낮음: %v", bs)
	}
}

func TestParsers(t *testing.T) {
	y := `{"chart":{"result":[{"meta":{"gmtoffset":32400},"timestamp":[1764892800,1764979200,1765065600],
	"indicators":{"quote":[{"open":[1,2,null],"high":[1,2,null],"low":[1,2,null],"close":[10,11,null],"volume":[5,6,null]}]}}],"error":null}}`
	cs, err := parseYahoo([]byte(y))
	if err != nil || len(cs) != 2 || cs[1].Close != 11 || cs[0].Date != "2025-12-05" {
		t.Fatalf("yahoo %+v %v", cs, err)
	}
	if _, err := parseYahoo([]byte(`{"chart":{"result":null,"error":{"description":"No data found"}}}`)); err == nil {
		t.Error("야후 에러를 못 잡음")
	}
	u := `[{"candle_date_time_kst":"2026-12-06T09:00:00","opening_price":1,"high_price":2,"low_price":1,"trade_price":2,"candle_acc_trade_volume":9},
	{"candle_date_time_kst":"2026-12-05T09:00:00","opening_price":1,"high_price":1,"low_price":1,"trade_price":1,"candle_acc_trade_volume":3}]`
	cs, err = parseUpbit([]byte(u))
	if err != nil || cs[0].Date != "2026-12-05" || cs[1].Close != 2 {
		t.Fatalf("upbit %+v %v", cs, err)
	}
	if v, err := parseCoinbase([]byte(`{"price":"97123.45"}`)); err != nil || v != 97123.45 {
		t.Fatalf("coinbase %v %v", v, err)
	}
}

func TestQuoteSources(t *testing.T) {
	cat, _ := catalog.Load()
	want := map[string]string{"005930": "yahoo:005930.KS", "247540": "yahoo:247540.KQ", "NVDA": "yahoo:NVDA",
		"BTC": "upbit:KRW-BTC", "BNB": "yahoo:BNB-USD", "KOSPI": "yahoo:^KS11"}
	for _, s := range cat {
		if w, ok := want[s.Symbol]; ok {
			src, id := s.QuoteSource()
			if src+":"+id != w {
				t.Errorf("%s → %s:%s, want %s", s.Symbol, src, id, w)
			}
		}
	}
}

func TestWeather(t *testing.T) {
	cases := []struct {
		s     Scores
		macro int
		want  string
	}{
		{Scores{DropRisk: 90, FearGreed: 10, Volatility: 85}, 70, "storm"},
		{Scores{DropRisk: 65, FearGreed: 35, Volatility: 55}, 50, "rain"},
		{Scores{DropRisk: 45, FearGreed: 45, Volatility: 40}, 40, "cloudy"},
		{Scores{DropRisk: 10, FearGreed: 85, Volatility: 20, Overbought: 80}, 10, "heatwave"},
		{Scores{DropRisk: 5, FearGreed: 55, Volatility: 10}, 5, "sunny"},
	}
	for _, c := range cases {
		if w := WeatherOf(c.s, c.macro); w.Code != c.want {
			t.Errorf("%+v → %s(%d), want %s", c.s, w.Code, w.Risk, c.want)
		}
	}
	if got := WeatherOf(Scores{DropRisk: 80, FearGreed: 50}, 0).Summary; got != "하락 위험이 매우 높아요" {
		t.Errorf("요약 %q", got)
	}
	if got := WeatherOf(Scores{Attention: 60, FearGreed: 50}, 0).Summary; got != "뉴스 관심도가 높아요" {
		t.Errorf("조사 %q", got)
	}
}

func TestCrashWithoutNewsIsRed(t *testing.T) {
	rets := append(calm(80), -0.05, -0.06, -0.08, -0.07, -0.1)
	s := ComputeSymbol(NewsFeat{}, Features(series(100, rets, map[int]float64{84: 8000})))
	if Lights(s)["drop_risk"].Color != "red" {
		t.Errorf("뉴스 없는 -31%% 폭락인데 %d", s.DropRisk)
	}
}

func TestWeatherAlerts(t *testing.T) {
	row := func(mk, code string) MarketRow {
		return MarketRow{Market: mk, Weather: Weather{Code: code, Label: code, Emoji: "x", Summary: "s"}}
	}
	prev := map[string]string{"ALL": "cloudy", "KR": "storm", "US": "rain", "CRYPTO": "sunny"}
	cur := []MarketRow{row("ALL", "rain"), row("KR", "rain"), row("US", "rain"), row("CRYPTO", "heatwave")}
	got := WeatherAlerts(prev, cur, "https://x.app")
	if len(got) != 2 || !strings.Contains(got[0], "전체 시장") || !strings.Contains(got[1], "코인") {
		t.Fatalf("나빠진 시장(전체 흐림→비, 코인 맑음→폭염)만 알려야 해요: %q", got)
	}
	if !strings.Contains(got[0], "투자 권유가 아니에요") || !strings.Contains(got[0], "https://x.app") {
		t.Errorf("고지·링크 누락: %q", got[0])
	}
	if len(WeatherAlerts(map[string]string{}, cur, "")) != 0 {
		t.Error("이전 기록이 없으면(첫 실행) 알리지 않아요")
	}
}

func TestNotifier(t *testing.T) {
	var gotText string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		gotText = r.Form.Get("text")
		if r.URL.Path != "/botTOKEN/sendMessage" || r.Form.Get("chat_id") != "42" {
			w.Write([]byte(`{"ok":false,"description":"bad"}`))
			return
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	n := &Notifier{Token: "TOKEN", ChatID: "42", BaseURL: srv.URL, c: srv.Client()}
	if err := n.Send(context.Background(), "안녕하세요"); err != nil || gotText != "안녕하세요" {
		t.Fatalf("%v %q", err, gotText)
	}
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	if NewNotifierFromEnv() != nil {
		t.Error("키가 없으면 알림이 꺼져 있어야 해요")
	}
}

func TestForecastLongVsShortNews(t *testing.T) {
	calmP := Features(series(100, calm(90), nil))
	// 같은 크기의 악재지만 하나는 오래가고(정책), 하나는 금방 걷혀요(해킹)
	longN := NewsFeat{Neg: 120, NegWeek: 100, NegMonth: 60, NRecent: 3, NWeek: 3, Sentiment: -0.7}
	shortN := NewsFeat{Neg: 120, NegWeek: 2, NegMonth: 0, NRecent: 3, NWeek: 3, Sentiment: -0.7}
	fs := func(n NewsFeat) ForecastSet {
		today := ComputeSymbol(n, calmP)
		per := map[string]Scores{}
		for _, h := range horizons {
			per[h.key] = HorizonScores(n, calmP, today, h)
		}
		return buildForecast(per, nil)
	}
	l, s := fs(longN), fs(shortN)
	if len(l.Items) != 3 || l.Items[0].Label != "오늘" || l.Items[2].Label != "이번 달" {
		t.Fatalf("예보 3칸: %+v", l.Items)
	}
	if l.Items[2].DropRisk <= s.Items[2].DropRisk+30 {
		t.Errorf("이번 달: 장기 악재 %d가 단기 악재 %d보다 훨씬 높아야 해요", l.Items[2].DropRisk, s.Items[2].DropRisk)
	}
	if l.Items[0].DropRisk != s.Items[0].DropRisk {
		t.Errorf("오늘은 같아야 해요: %d vs %d", l.Items[0].DropRisk, s.Items[0].DropRisk)
	}
	if !strings.Contains(s.Note, "옅어") {
		t.Errorf("단기 충격 문구: %q (%v)", s.Note, s.Items)
	}
}

func TestForecastNote(t *testing.T) {
	f := func(a, b, c string) []Forecast {
		return []Forecast{{Weather: Weather{Code: a}}, {Weather: Weather{Code: b}}, {Weather: Weather{Code: c}}}
	}
	cases := map[string][]Forecast{
		"단기 충격":  f("storm", "cloudy", "sunny"),
		"이번 달까지": f("rain", "rain", "rain"),
		"이번 주까지": f("storm", "rain", "cloudy"),
		"장기 악재":  f("partly_cloudy", "cloudy", "rain"),
		"점차 맑아":  f("cloudy", "partly_cloudy", "sunny"),
	}
	for want, items := range cases {
		if got := forecastNote(items); !strings.Contains(got, want) {
			t.Errorf("%v → %q, want %q 포함", items, got, want)
		}
	}
}

func TestOddsFor(t *testing.T) {
	calib := map[string][]CalibRow{
		"KR|week": {{Market: "KR", Horizon: "week", BucketLo: 0, BucketHi: 20, Days: 5, Threshold: -0.05, N: 900, Hits: 45},
			{Market: "KR", Horizon: "week", BucketLo: 40, BucketHi: 60, Days: 5, Threshold: -0.05, N: 120, Hits: 50}},
		"KR|month":    {{Market: "KR", Horizon: "month", BucketLo: 40, BucketHi: 60, Days: 20, Threshold: -0.1, N: 12, Hits: 6}},
		"CRYPTO|week": {{Market: "CRYPTO", Horizon: "week", BucketLo: 40, BucketHi: 60, Days: 5, Threshold: -0.05, N: 300, Hits: 150}},
	}
	o := OddsFor(calib, "KR", 45)
	if len(o) != 1 || o[0].Pct != 42 || o[0].Horizon != "week" {
		t.Fatalf("표본 12일인 이번 달은 빼고 이번 주만: %+v", o)
	}
	if o[0].Text != "시세 흐름이 비슷했던 날 중 42%는 5거래일 안에 5% 넘게 빠졌어요 (표본 120일)" {
		t.Errorf("문구 %q", o[0].Text)
	}
	if c := OddsFor(calib, "CRYPTO", 50); len(c) != 1 || !strings.Contains(c[0].Text, "5일 안에") {
		t.Errorf("코인은 거래일 대신 일: %+v", c)
	}
	if len(OddsFor(nil, "KR", 45)) != 0 {
		t.Error("통계가 없으면 아무 말도 안 해요")
	}
}

func TestCalibrateGroups(t *testing.T) {
	cat, _ := catalog.Load()
	var rets []float64
	for k := 0; k < 4; k++ {
		rets = append(rets, calm(60)...)
		rets = append(rets, -0.05, -0.06, -0.07, -0.06, -0.05, -0.04)
	}
	s := series(100, rets, nil)
	rows := Calibrate(cat, map[string][]Candle{"005930": s, "NVDA": s, "BTC": s})
	got := map[string]int{}
	for _, r := range rows {
		got[r.Market+"|"+r.Horizon] += r.N
	}
	if got["ALL|week"] != got["KR|week"]+got["US|week"]+got["CRYPTO|week"] || got["KR|week"] == 0 || got["CRYPTO|month"] == 0 {
		t.Errorf("시장별 묶음 이상: %v", got)
	}
	if len(rows) != 4*2*4 {
		t.Errorf("4시장 × 2기간 × 4구간 = 32행이어야 해요: %d", len(rows))
	}
}

func TestComputeHasForecast(t *testing.T) {
	cat, _ := catalog.Load()
	snap := Compute(cat[:3], map[string][]Candle{cat[0].Symbol: series(100, calm(90), nil)}, nil, nil, nil, nil, time.Now())
	for _, r := range snap.Symbols {
		if len(r.Forecast.Items) != 3 || r.Forecast.Note == "" {
			t.Errorf("%s 예보 %+v", r.Symbol, r.Forecast)
		}
	}
	for _, m := range snap.Markets {
		if len(m.Forecast.Items) != 3 {
			t.Errorf("%s 시장 예보 %+v", m.Market, m.Forecast)
		}
	}
}

func TestRedDropRiskIsAtLeastRain(t *testing.T) {
	if w := WeatherOf(Scores{DropRisk: 70, FearGreed: 50}, 0); w.Code != "rain" {
		t.Errorf("하락 위험 70인데 %s", w.Code)
	}
	if w := WeatherOf(Scores{DropRisk: 85, FearGreed: 50}, 0); w.Code != "storm" {
		t.Errorf("하락 위험 85인데 %s", w.Code)
	}
}
