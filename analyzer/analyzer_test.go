package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func dict(t *testing.T) *Dict {
	t.Helper()
	d, err := LoadDict()
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func one(t *testing.T, n News) Result {
	t.Helper()
	rs, _ := (&RuleEngine{D: dict(t)}).Analyze(context.Background(), []News{n})
	return rs[0]
}

func link(r Result, sym string) *Link {
	for i := range r.Links {
		if r.Links[i].Symbol == sym {
			return &r.Links[i]
		}
	}
	return nil
}

func hasEvent(r Result, id string) bool {
	for _, e := range r.Events {
		if e == id {
			return true
		}
	}
	return false
}

func TestExportControlsHitsSemis(t *testing.T) {
	r := one(t, News{ID: 1, Region: "국내", Source: "연합뉴스",
		Title: "SK하이닉스, 美 반도체 수출규제 강화 소식에 주가 급락"})
	if !hasEvent(r, "export_controls") || r.Sentiment >= 0 || r.Impact < 70 {
		t.Fatalf("%+v", r)
	}
	if l := link(r, "000660"); l == nil || l.Hop != 1 || l.Direction != -1 {
		t.Errorf("하이닉스 직접 연결 %+v", l)
	}
	if l := link(r, "005930"); l == nil || l.Hop != 2 || l.Direction != -1 {
		t.Errorf("삼성전자 섹터 파급 %+v", l)
	}
}

func TestFedHawkishIsMacro(t *testing.T) {
	r := one(t, News{ID: 2, Region: "해외", Source: "Reuters",
		Title: "Fed official says no rush to cut rates as inflation stays sticky"})
	if !hasEvent(r, "rate_hawkish") || hasEvent(r, "rate_dovish") || r.Sentiment >= 0 {
		t.Fatalf("%+v", r)
	}
	for _, s := range []string{"SPY", "QQQ", "BTC", "KOSPI"} {
		if l := link(r, s); l == nil || l.Hop != 3 || l.Direction != -1 {
			t.Errorf("%s 시장 연결 %+v", s, l)
		}
	}
}

func TestKoreanSuppression(t *testing.T) {
	r := one(t, News{ID: 3, Region: "해외", Title: "연준 위원 \"금리 인하 서두를 이유 없다\" 매파 발언"})
	if !hasEvent(r, "rate_hawkish") || hasEvent(r, "rate_dovish") {
		t.Fatalf("금리 인하 지연인데 인하 호재로 봄: %v", r.Events)
	}
}

func TestCryptoHack(t *testing.T) {
	r := one(t, News{ID: 4, Region: "코인", Source: "CoinDesk",
		Title: "Major exchange hacked, withdrawals halted as $200M drained", Tickers: []string{"eth"}})
	if !hasEvent(r, "hack") || !hasEvent(r, "exchange_halt") || r.Impact < 70 {
		t.Fatalf("%+v", r)
	}
	if l := link(r, "ETH"); l == nil || l.Hop != 1 {
		t.Errorf("출처 티커 ETH %+v", l)
	}
	if l := link(r, "SOL"); l == nil || l.Hop != 2 {
		t.Errorf("가상자산 섹터 파급 %+v", l)
	}
}

func TestPositiveNews(t *testing.T) {
	r := one(t, News{ID: 5, Region: "해외", Source: "CNBC",
		Title: "Nvidia shares surge to record high after earnings beat estimates"})
	if r.Sentiment <= 0 || !hasEvent(r, "earnings_beat") {
		t.Fatalf("%+v", r)
	}
	if l := link(r, "NVDA"); l == nil || l.Direction != 1 {
		t.Errorf("엔비디아 호재 %+v", l)
	}
}

func TestNoFalseMatches(t *testing.T) {
	cases := map[string]string{
		"META":   "메타버스 관련주, 기대감에 meta-analysis 결과도 화제",
		"035720": "카카오뱅크, 신규 대출 상품 출시",
		"086520": "에코프로비엠 공장 증설",
		"AAPL":   "pineapple prices rise",
	}
	for sym, title := range cases {
		r := one(t, News{ID: 6, Region: "국내", Title: title})
		if l := link(r, sym); l != nil {
			t.Errorf("%q 에서 %s 가 잘못 잡힘", title, sym)
		}
	}
}

func TestBoringNewsLowImpact(t *testing.T) {
	r := one(t, News{ID: 7, Region: "국내", Title: "지역 축제 성황리에 마무리"})
	if r.Impact > 15 || len(r.Links) != 0 {
		t.Fatalf("%+v", r)
	}
}

// ── LLM 보일러플레이트: 가짜 Claude 서버로 확인 (실제 비용 0원) ──

func fakeClaude(t *testing.T, calls *int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls++
		if r.Header.Get("x-api-key") != "test" || r.URL.Path != "/v1/messages" {
			w.WriteHeader(401)
			return
		}
		var req struct {
			Messages []struct{ Content string } `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		// 요청에 들어온 첫 뉴스 id를 그대로 돌려줘요
		id := "1"
		if strings.Contains(req.Messages[0].Content, `"id":2`) {
			id = "2"
		}
		text := "분석 결과입니다:\n[{\"id\":" + id + ",\"sentiment\":-0.9,\"impact\":95,\"events\":[\"hack\",\"made_up\"]," +
			"\"links\":[{\"symbol\":\"eth\",\"weight\":0.9,\"direction\":-1,\"hop\":1,\"reason\":\"직접 피해\"}," +
			"{\"symbol\":\"FAKE\",\"weight\":1,\"direction\":-1,\"hop\":1,\"reason\":\"없는 종목\"}]}]"
		json.NewEncoder(w).Encode(map[string]any{"content": []map[string]string{{"type": "text", "text": text}}})
	}))
}

func TestClaudeEngineParsesAndFilters(t *testing.T) {
	calls := 0
	srv := fakeClaude(t, &calls)
	defer srv.Close()
	c := NewClaudeEngine("test", "claude-haiku-5-5", srv.URL, dict(t))
	rs, err := c.Analyze(context.Background(), []News{{ID: 1, Title: "x"}})
	if err != nil || len(rs) != 1 {
		t.Fatalf("%v %v", rs, err)
	}
	r := rs[0]
	if r.Engine != "llm" || r.Impact != 95 || len(r.Events) != 1 || len(r.Links) != 1 || r.Links[0].Symbol != "ETH" {
		t.Fatalf("없는 이벤트/종목이 걸러지지 않음: %+v", r)
	}
}

func TestHybridOnlySendsImportantNewsWithinBudget(t *testing.T) {
	calls := 0
	srv := fakeClaude(t, &calls)
	defer srv.Close()
	d := dict(t)
	h := &HybridEngine{Base: &RuleEngine{D: d}, LLM: NewClaudeEngine("test", "m", srv.URL, d), MinImpact: 50, MaxPerRun: 1}
	ns := []News{
		{ID: 1, Region: "코인", Title: "Exchange hacked, withdrawals halted"},
		{ID: 2, Region: "코인", Title: "Another exchange hacked and drained"},
		{ID: 3, Region: "국내", Title: "지역 축제 성황리에 마무리"},
	}
	rs, _ := h.Analyze(context.Background(), ns)
	if calls != 1 || rs[0].Engine != "llm" || rs[1].Engine != "rule" || rs[2].Engine != "rule" {
		t.Fatalf("calls=%d engines=%s,%s,%s", calls, rs[0].Engine, rs[1].Engine, rs[2].Engine)
	}
}

func TestNoKeyFallsBackToRule(t *testing.T) {
	t.Setenv("ANALYZER_MODE", "hybrid")
	t.Setenv("ANTHROPIC_API_KEY", "")
	if e := buildEngine(dict(t)); e.Name() != "rule" {
		t.Fatalf("키 없는데 %s", e.Name())
	}
}

func TestSubsidyCutAndDepeg(t *testing.T) {
	r := one(t, News{ID: 8, Region: "해외", Source: "연합뉴스", Title: "테슬라, 美 전기차 보조금 축소 법안에 하락"})
	if !hasEvent(r, "subsidy_cut") || link(r, "373220") == nil {
		t.Errorf("보조금 축소 → 2차전지 파급 %+v", r)
	}
	r = one(t, News{ID: 9, Region: "코인", Source: "CoinDesk", Title: "Stablecoin loses its peg, crypto market tumbles"})
	if !hasEvent(r, "depeg") || r.Impact < 80 || link(r, "BTC") == nil {
		t.Errorf("디페깅 %+v", r)
	}
}

func TestHalfLifeByEvent(t *testing.T) {
	cases := map[string]float64{
		"Major exchange hacked, withdrawals halted":                12,  // 단기
		"삼성전자 4분기 어닝쇼크…영업손실 전환":                                    72,  // 중기
		"SK하이닉스, 美 반도체 수출규제 강화 소식에 주가 급락":                          336, // 장기
		"지역 축제 성황리에 마무리":                                           12,  // 이벤트 없음
		"Fed says no rush to cut rates; exchange hacked overnight": 336, // 여러 개면 가장 긴 것
	}
	for title, want := range cases {
		if got := one(t, News{ID: 1, Region: "해외", Title: title}).HalfLifeH; got != want {
			t.Errorf("%q → %v, want %v", title, got, want)
		}
	}
}

func TestDARTFilings(t *testing.T) {
	cases := []struct {
		title, event string
		positive     bool
	}{
		{"[공시] SK하이닉스 유상증자결정", "dilution", false},
		{"[공시] 에코프로 전환사채권발행결정", "dilution", false},
		{"[공시] 삼성전자 자기주식취득결정", "buyback", true},
		{"[공시] 한미반도체 단일판매ㆍ공급계약체결", "contract_win", true},
		{"[공시] 알테오젠 무상증자결정", "bonus_issue", true},
		{"[공시] 셀트리온 조회공시요구(현저한시세변동)", "price_inquiry", false},
	}
	for _, c := range cases {
		r := one(t, News{ID: 1, Region: "국내", Source: "DART 전자공시", Title: c.title})
		if !hasEvent(r, c.event) || (r.Sentiment > 0) != c.positive {
			t.Errorf("%q → %v (감성 %.2f)", c.title, r.Events, r.Sentiment)
		}
		if hasEvent(r, "bonus_issue") && hasEvent(r, "dilution") {
			t.Errorf("무상증자를 유상증자로 착각: %q", c.title)
		}
	}
	r := one(t, News{ID: 2, Region: "국내", Source: "DART 전자공시", Title: "[공시] SK하이닉스 유상증자결정", Tickers: []string{"000660"}})
	if l := link(r, "000660"); l == nil || l.Hop != 1 || l.Direction != -1 || r.Impact < 55 {
		t.Errorf("하이닉스 직접 악재 연결: %+v impact=%d", l, r.Impact)
	}
}

// 첫 실데이터(2026-12-13)에서 악재로 잘못 읽힌 제목들
func TestRealDataFalseNegatives(t *testing.T) {
	cases := []struct {
		title string
		notEv string
	}{
		{"Vietnam to cut tariffs on US industrial goods to zero, US trade chief says", "tariff"},
		{"캐나다·인도, 교역 95% 이상 관세 인하·철폐…관계복원 본격화", "tariff"},
		{"Canada clinches India trade deal with farm tariff concessions, investment pledges", "tariff"},
		{"더베버르 벨기에 총리, 긴축 예산안 갈등 끝 사임", "rate_hawkish"},
	}
	for _, c := range cases {
		r := one(t, News{ID: 90, Region: "해외", Title: c.title})
		if hasEvent(r, c.notEv) {
			t.Errorf("%q → %s로 봄 %v", c.title, c.notEv, r.Events)
		}
		if r.Sentiment < -0.15 {
			t.Errorf("%q 감성 %.2f", c.title, r.Sentiment)
		}
	}
	if r := one(t, News{ID: 91, Region: "해외", Title: "Vietnam to cut tariffs on US industrial goods to zero"}); !hasEvent(r, "tariff_relief") {
		t.Errorf("관세 완화를 못 잡음 %v", r.Events)
	}
	// 진짜 관세 악재와 통화 긴축은 그대로 잡아야 해요
	if r := one(t, News{ID: 92, Region: "해외", Title: "美, 수입 배터리 추가 관세 검토"}); !hasEvent(r, "tariff") {
		t.Errorf("관세 악재를 놓침 %v", r.Events)
	}
	if r := one(t, News{ID: 93, Region: "국내", Title: "\"美 추가 긴축 가능성\"…채권시장 긴장"}); !hasEvent(r, "rate_hawkish") {
		t.Errorf("추가 긴축을 놓침 %v", r.Events)
	}
}
