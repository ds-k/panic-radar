package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

const rssSample = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom"><channel>
<atom:link href="https://ex.com/rss" rel="self"/>
<item><title><![CDATA[삼성전자, 4분기 영업이익 &quot;10조&quot; 돌파]]></title>
<link>https://www.ex.com/news/1/?utm_source=rss&amp;id=7#top</link>
<description>&lt;p&gt;반도체 회복으로 &lt;b&gt;실적&lt;/b&gt; 개선&lt;/p&gt;</description>
<pubDate>Sun, 6 Dec 2026 15:20:00 +0900</pubDate></item>
<item><title>Fed holds rates steady - Reuters</title><link>https://news.google.com/rss/articles/abc</link>
<source url="https://reuters.com">Reuters</source><pubDate>Sun, 06 Dec 2026 06:00:00 GMT</pubDate></item>
</channel></rss>`

const atomSample = `<feed xmlns="http://www.w3.org/2005/Atom">
<entry><title>Bitcoin slides 5%</title><link rel="alternate" href="https://coin.ex/a"/>
<summary>Exchange outage spooks traders</summary><updated>2026-12-06T05:00:00Z</updated></entry></feed>`

func TestParseRSS(t *testing.T) {
	f := &RSSFetcher{Src: RSSSource{Name: "테스트", Region: "국내", Lang: "ko"}, Type: "rss"}
	arts, err := f.parse([]byte(rssSample))
	if err != nil || len(arts) != 2 {
		t.Fatalf("got %d, %v", len(arts), err)
	}
	a := arts[0]
	if !prepare(&a) {
		t.Fatal("prepare false")
	}
	if a.Title != `삼성전자, 4분기 영업이익 "10조" 돌파` {
		t.Errorf("title %q", a.Title)
	}
	if a.Summary != "반도체 회복으로 실적 개선" {
		t.Errorf("summary %q", a.Summary)
	}
	if a.URL != "https://ex.com/news/1?id=7" {
		t.Errorf("url %q", a.URL)
	}
	want := time.Date(2026, 12, 6, 6, 20, 0, 0, time.UTC)
	if !a.PublishedAt.Equal(want) {
		t.Errorf("time %v", a.PublishedAt)
	}
}

func TestGoogleNewsTitle(t *testing.T) {
	f := &RSSFetcher{Src: RSSSource{Name: "g"}, Type: "google_news", SplitSource: true}
	arts, _ := f.parse([]byte(rssSample))
	if arts[1].Title != "Fed holds rates steady" || arts[1].Source != "Reuters" {
		t.Errorf("%q / %q", arts[1].Title, arts[1].Source)
	}
}

func TestParseAtom(t *testing.T) {
	f := &RSSFetcher{Src: RSSSource{Name: "a", Region: "코인"}, Type: "rss"}
	arts, err := f.parse([]byte(atomSample))
	if err != nil || len(arts) != 1 || arts[0].URL != "https://coin.ex/a" || arts[0].PublishedAt.IsZero() {
		t.Fatalf("%+v %v", arts, err)
	}
}

func TestNormalizeURL(t *testing.T) {
	cases := map[string]string{
		"http://WWW.Example.com/a/b/?utm_medium=x&fbclid=1": "https://example.com/a/b",
		"https://m.mk.co.kr/news/1?b=2&a=1#c":               "https://mk.co.kr/news/1?a=1&b=2",
	}
	for in, want := range cases {
		if got, _ := NormalizeURL(in); got != want {
			t.Errorf("%s → %s, want %s", in, got, want)
		}
	}
	if _, err := NormalizeURL("not a url"); err == nil {
		t.Error("expected error")
	}
}

func TestDeduperClusters(t *testing.T) {
	d := NewDeduper(8, time.Hour)
	mk := func(u, title string) *Article {
		a := &Article{URL: u, Title: title}
		prepare(a)
		return a
	}
	a := mk("https://a.com/1", "SK하이닉스, 美 수출규제 강화 소식에 주가 5% 급락")
	b := mk("https://b.com/9", "SK하이닉스 美 수출규제 강화 소식에 주가 5%급락")
	c := mk("https://c.com/2", "비트코인 거래소 해킹 의심 출금 감지돼 입출금 중단")
	dup := mk("https://a.com/1/?utm_source=x", "다른 제목이어도 같은 URL")

	if d.Check(a) || d.Check(b) || d.Check(c) {
		t.Fatal("새 기사를 중복으로 봤어요")
	}
	if b.ClusterKey != a.URLHash {
		t.Errorf("비슷한 제목인데 다른 클러스터 (거리 %d)", Hamming(uint64(a.Simhash), uint64(b.Simhash)))
	}
	if c.ClusterKey == a.URLHash {
		t.Error("다른 사건인데 같은 클러스터")
	}
	if !d.Check(dup) {
		t.Error("같은 URL(추적 파라미터만 다름)을 못 걸렀어요")
	}
}

func TestParseAPIs(t *testing.T) {
	g, err := parseGDELT([]byte(`{"articles":[{"url":"https://x.com/a","title":"Stocks fall","seendate":"20261206T061500Z","domain":"x.com","language":"English"}]}`), "해외")
	if err != nil || len(g) != 1 || g[0].Lang != "en" || g[0].PublishedAt.Hour() != 6 {
		t.Fatalf("gdelt %+v %v", g, err)
	}
	if _, err := parseGDELT([]byte("Please limit requests to one every 5 seconds"), "해외"); err == nil {
		t.Error("gdelt 제한 문구를 못 잡았어요")
	}
	n, err := parseNaver([]byte(`{"items":[{"title":"<b>코스피</b> 2% 하락","originallink":"https://www.yna.co.kr/view/1","link":"https://n.news.naver.com/1","description":"외국인 매도","pubDate":"Sun, 06 Dec 2026 15:00:00 +0900"}]}`))
	if err != nil || n[0].Source != "yna.co.kr" || n[0].PublishedAt.IsZero() {
		t.Fatalf("naver %+v %v", n, err)
	}
	c, err := parseCryptoPanic([]byte(`{"results":[{"id":5,"slug":"eth-drop","title":"ETH drops","published_at":"2026-12-06T05:00:00Z","source":{"title":"CoinDesk"},"instruments":[{"code":"eth"}]}]}`))
	if err != nil || c[0].Tickers[0] != "ETH" || c[0].URL == "" {
		t.Fatalf("cp %+v %v", c, err)
	}
}

// 가짜 서버로 수집 → 정리 → 중복제거 전체 흐름 확인
func TestRunOnceEndToEnd(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/broken" {
			w.WriteHeader(404)
			return
		}
		w.Write([]byte(rssSample))
	}))
	defer srv.Close()
	cfg := Config{Concurrency: 2, MaxAge: 100000 * time.Hour, Sources: Sources{RSS: []RSSSource{
		{Name: "ok1", URL: srv.URL + "/a", Region: "국내"},
		{Name: "ok2", URL: srv.URL + "/b", Region: "국내"},
		{Name: "bad", URL: srv.URL + "/broken"},
	}}}
	st := &memStore{}
	s := runOnce(context.Background(), cfg, st, NewDeduper(8, 100000*time.Hour))
	if s.SourcesOK != 2 || s.SourcesErr != 1 || s.Fetched != 4 || s.Fresh != 2 {
		t.Fatalf("%+v", s)
	}
}

type memStore struct{ saved []Article }

func (m *memStore) Warm(context.Context, *Deduper) error { return nil }
func (m *memStore) Save(_ context.Context, a []Article) (int, error) {
	m.saved = append(m.saved, a...)
	return len(a), nil
}
func (m *memStore) LogRun(context.Context, RunStats) error { return nil }

func TestParseDART(t *testing.T) {
	now := time.Date(2026, 12, 8, 14, 30, 0, 0, seoul)
	body := `{"status":"000","message":"정상","page_no":1,"page_count":100,"total_count":3,"total_page":2,"list":[
	 {"corp_code":"00164779","corp_name":"SK하이닉스","stock_code":"000660","corp_cls":"Y","report_nm":"유상증자결정","rcept_no":"20261208000123","flr_nm":"SK하이닉스","rcept_dt":"20261208"},
	 {"corp_code":"1","corp_name":"에코프로","stock_code":"086520","corp_cls":"K","report_nm":"단일판매ㆍ공급계약체결   ","rcept_no":"20261207000456","flr_nm":"에코프로","rcept_dt":"20261207"},
	 {"corp_code":"2","corp_name":"비상장사","stock_code":"","corp_cls":"E","report_nm":"감사보고서","rcept_no":"3","flr_nm":"x","rcept_dt":"20261208"}]}`
	arts, pages, err := parseDART([]byte(body), now)
	if err != nil || pages != 2 || len(arts) != 2 {
		t.Fatalf("%v %d %+v", err, pages, arts)
	}
	a := arts[0]
	if a.Title != "[공시] SK하이닉스 유상증자결정" || a.Tickers[0] != "000660" || !a.PublishedAt.Equal(now) ||
		a.URL != "https://dart.fss.or.kr/dsaf001/main.do?rcpNo=20261208000123" || a.SourceType != "dart" {
		t.Errorf("%+v", a)
	}
	if arts[1].Title != "[공시] 에코프로 단일판매ㆍ공급계약체결" || arts[1].PublishedAt.Hour() != 18 {
		t.Errorf("어제 공시는 18시로: %+v", arts[1])
	}
	if _, _, err := parseDART([]byte(`{"status":"013","message":"조회된 데이타가 없습니다."}`), now); err != nil {
		t.Error("데이터 없음은 오류가 아니에요")
	}
	if _, _, err := parseDART([]byte(`{"status":"010","message":"등록되지 않은 키입니다."}`), now); err == nil {
		t.Error("키 오류는 알려줘야 해요")
	}
}

func TestDARTFetcherPages(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Query().Get("crtfc_key") != "K" {
			w.Write([]byte(`{"status":"010","message":"키"}`))
			return
		}
		w.Write([]byte(`{"status":"000","total_page":5,"list":[{"corp_name":"A","stock_code":"005930","corp_cls":"Y","report_nm":"x","rcept_no":"` +
			r.URL.Query().Get("page_no") + `","rcept_dt":"20000101"}]}`))
	}))
	defer srv.Close()
	arts, err := (&DARTFetcher{Key: "K", BaseURL: srv.URL, Pages: 3}).Fetch(context.Background(), srv.Client())
	if err != nil || calls != 3 || len(arts) != 3 {
		t.Fatalf("페이지 3장까지만: calls=%d arts=%d err=%v", calls, len(arts), err)
	}
}

func TestFixPublishedKSTMislabel(t *testing.T) {
	now := time.Date(2026, 12, 13, 16, 37, 0, 0, time.UTC)
	// 한국 시간 금요일 15:30을 GMT로 잘못 적은 경우 → 미래가 아니니 그대로
	fri := time.Date(2026, 12, 11, 15, 30, 0, 0, time.UTC)
	if got := fixPublished(fri, "ko", now); !got.Equal(fri) {
		t.Errorf("과거 시각을 바꿈 %v", got)
	}
	// 한국 시간 01:20(=UTC 16:20)을 +0000으로 적어 9시간 미래로 보이는 경우
	mis := time.Date(2026, 12, 14, 1, 20, 0, 0, time.UTC)
	if got := fixPublished(mis, "ko", now); !got.Equal(mis.Add(-9 * time.Hour)) {
		t.Errorf("KST 보정 실패 %v", got)
	}
	if got := fixPublished(time.Time{}, "ko", now); !got.Equal(now) {
		t.Errorf("날짜 없는 기사 %v", got)
	}
	if got := fixPublished(now.Add(48*time.Hour), "en", now); !got.Equal(now) {
		t.Errorf("말이 안 되는 미래 %v", got)
	}
}
