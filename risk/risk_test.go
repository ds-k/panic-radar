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
	mf := []MacroFeat{{Region: "국내", Pressure: 450, Events: []string{"fx_shock"}}}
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

func TestParseDataGoKR(t *testing.T) {
	stock := `{"response":{"header":{"resultCode":"00","resultMsg":"NORMAL SERVICE."},"body":{"numOfRows":3,"items":{"item":[
	 {"basDt":"20261204","srtnCd":"005930","itmsNm":"삼성전자","clpr":"58900","mkp":"59500","hipr":"59800","lopr":"58700","trqu":"12345678"},
	 {"basDt":"20261203","srtnCd":"005930","itmsNm":"삼성전자","clpr":"59400","mkp":"59000","hipr":"59600","lopr":"58800","trqu":"9000000"},
	 {"basDt":"20261204","srtnCd":"0059300","itmsNm":"다른 종목","clpr":"1","mkp":"1","hipr":"1","lopr":"1","trqu":"1"}]}}}}`
	cs, err := parseDataGoKR([]byte(stock), func(it map[string]string) bool { return it["srtnCd"] == "005930" })
	if err != nil || len(cs) != 2 || cs[0].Date != "2026-12-03" || cs[1].Close != 58900 || cs[1].Volume != 12345678 {
		t.Fatalf("%+v %v", cs, err)
	}
	one := `{"response":{"header":{"resultCode":"00"},"body":{"items":{"item":{"basDt":"20261204","idxNm":"코스피","clpr":"2,480.12","mkp":"2470","hipr":"2490","lopr":"2460","trqu":"400000000"}}}}}`
	cs, err = parseDataGoKR([]byte(one), func(it map[string]string) bool { return it["idxNm"] == "코스피" })
	if err != nil || len(cs) != 1 || cs[0].Close != 2480.12 {
		t.Fatalf("한 건짜리 응답: %+v %v", cs, err)
	}
	empty := `{"response":{"header":{"resultCode":"00"},"body":{"items":""}}}`
	if cs, err := parseDataGoKR([]byte(empty), func(map[string]string) bool { return true }); err != nil || len(cs) != 0 {
		t.Errorf("빈 응답: %v %v", cs, err)
	}
	if _, err := parseDataGoKR([]byte(`<OpenAPI_ServiceResponse><cmmMsgHeader>SERVICE KEY IS NOT REGISTERED</cmmMsgHeader></OpenAPI_ServiceResponse>`), nil); err == nil {
		t.Error("키 오류(XML 응답)를 알려줘야 해요")
	}
}

func TestParseFREDandECOS(t *testing.T) {
	fred := `{"observations":[{"date":"2026-12-07","value":"4.40"},{"date":"2026-12-06","value":"."},{"date":"2026-12-05","value":"4.35"},
	 {"date":"2026-12-04","value":"4.30"},{"date":"2026-12-03","value":"4.25"},{"date":"2026-12-02","value":"4.20"},{"date":"2026-11-29","value":"4.10"}]}`
	l, c, err := parseFRED([]byte(fred))
	if err != nil || l != 4.40 || math.Abs(c-0.30) > 1e-9 {
		t.Fatalf("FRED %v %v %v (결측 '.'은 건너뛰고 5개 전과 비교)", l, c, err)
	}
	if _, _, err := parseFRED([]byte(`{"error_code":400,"error_message":"Bad Request.  The value for variable api_key is not registered."}`)); err == nil {
		t.Error("FRED 키 오류")
	}
	ecos := `{"StatisticSearch":{"list_total_count":6,"row":[{"TIME":"20261201","DATA_VALUE":"2.60"},{"TIME":"20261202","DATA_VALUE":"2.62"},
	 {"TIME":"20261203","DATA_VALUE":"2.65"},{"TIME":"20261204","DATA_VALUE":"2.70"},{"TIME":"20261205","DATA_VALUE":"2.75"},{"TIME":"20261208","DATA_VALUE":"2.80"}]}}`
	l, c, err = parseECOS([]byte(ecos))
	if err != nil || l != 2.80 || math.Abs(c-0.20) > 1e-9 {
		t.Fatalf("ECOS %v %v %v", l, c, err)
	}
	if _, _, err := parseECOS([]byte(`{"RESULT":{"CODE":"INFO-200","MESSAGE":"해당하는 데이터가 없습니다."}}`)); err == nil {
		t.Error("ECOS 오류")
	}
}

func TestStressAndMacro(t *testing.T) {
	calmQ := map[string]float64{"HY_SPREAD": 3.2, "US10Y_CHG5": -0.05, "USDKRW_CHG5": 0.001, "KR3Y_CHG5": 0}
	hotQ := map[string]float64{"HY_SPREAD": 6.8, "US10Y_CHG5": 0.35, "USDKRW_CHG5": 0.025, "KR3Y_CHG5": 0.3}
	if s, ok := Stress(calmQ, "US"); !ok || s > 0.05 {
		t.Errorf("평온한 미국 %v", s)
	}
	if s, ok := Stress(hotQ, "KR"); !ok || s < 0.99 {
		t.Errorf("원화 급락·금리 급등 %v", s)
	}
	if _, ok := Stress(map[string]float64{}, "US"); ok {
		t.Error("데이터가 없으면 ok=false")
	}
	if _, ok := Stress(hotQ, "CRYPTO"); ok {
		t.Error("코인은 금융 스트레스를 쓰지 않아요")
	}
	noNews := MacroScoreWith(0, 0, false, 1, true)
	if noNews < 30 {
		t.Errorf("뉴스가 없어도 숫자 스트레스가 크면 매크로 리스크가 올라야 해요: %d", noNews)
	}
	if MacroScoreWith(300, 0, false, 0, false) != MacroScore(300, 0, false) {
		t.Error("스트레스 데이터가 없으면 예전과 같은 값")
	}
	md := macroData(hotQ, "KR")
	if _, ok := md["usdkrw_chg5"]; !ok || len(md) != 2 {
		t.Errorf("화면용 숫자 %v", md)
	}
}

// 실데이터 보정(2026-12-13): 금리·관세 같은 거시 뉴스가 섹터로 번진 것만으로는 폭풍이 되면 안 돼요
func TestSpillAloneIsNotStorm(t *testing.T) {
	p := Features(series(100, calm(90), nil))
	s := ComputeSymbol(NewsFeat{SpillNeg: 400, Sentiment: -0.4}, p)
	if s.DropRisk >= 65 {
		t.Errorf("파급만으로 빨간불: 하락 위험 %d", s.DropRisk)
	}
	if w := WeatherOf(s, 0); weatherRank[w.Code] >= weatherRank["storm"] {
		t.Errorf("파급만으로 %s", w.Label)
	}
	// 직접 악재가 있으면 파급이 더해져 더 높아져야 해요
	direct := ComputeSymbol(NewsFeat{Neg: 60, NRecent: 3, NWeek: 3}, p)
	both := ComputeSymbol(NewsFeat{Neg: 60, SpillNeg: 120, NRecent: 3, NWeek: 3}, p)
	if both.DropRisk <= direct.DropRisk {
		t.Errorf("파급이 더해지지 않음: %d <= %d", both.DropRisk, direct.DropRisk)
	}
}

// 수집 첫날엔 '평소 기사 수'를 몰라서 관심도가 전부 급증으로 보이던 문제
func TestAttentionWarmup(t *testing.T) {
	fresh := ComputeSymbol(NewsFeat{NRecent: 3, NWeek: 3, MaxCoverage: 1, HistoryH: 0.5}, PriceFeat{})
	if fresh.Attention >= 40 {
		t.Errorf("수집 첫날 기사 3건이 관심 증가로 보임: %d", fresh.Attention)
	}
	// 일주일 넘게 모았고 평소 하루 1건이던 종목에 하루 6건이면 급증
	busy := ComputeSymbol(NewsFeat{NRecent: 6, NWeek: 12, MaxCoverage: 3, HistoryH: 24 * 8}, PriceFeat{})
	if busy.Attention < 70 {
		t.Errorf("평소의 6배인데 관심도 %d", busy.Attention)
	}
}

func TestMacroThemeScale(t *testing.T) {
	// 사건 종류 한 개(영향도 80)만으로는 빨간불이 아니고, 서너 종류가 겹치면 빨간불
	if v := MacroScore(80, 0, false); v >= 40 {
		t.Errorf("금리 기사 하나로 매크로 %d", v)
	}
	if v := MacroScore(320, 0, false); v < 65 {
		t.Errorf("금리·관세·전쟁·급락이 겹쳤는데 매크로 %d", v)
	}
}
