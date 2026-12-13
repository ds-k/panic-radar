package main

// 추가 무료 소스 (키가 있을 때만 켜져요)
//
//	DATA_GO_KR_KEY  공공데이터포털 금융위원회 주식·지수 시세 — 국내 시세 공식 백업 (Yahoo가 막힐 때)
//	FRED_API_KEY    미 연준 FRED — 미 국채 10년물, 하이일드 스프레드
//	ECOS_API_KEY    한국은행 ECOS — 국고채 3년물, 기준금리

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"stockweather/internal/catalog"
)

// ───────── 공공데이터포털: 금융위원회 시세 (하루 1번, 영업일 다음날 오후에 갱신) ─────────

var dataGoBase = "https://apis.data.go.kr/1160100/service"

var krIndexName = map[string]string{"KOSPI": "코스피", "KOSDAQ": "코스닥"}

// fetchDataGoKR: 국내 종목·지수 일봉. 국내가 아니면 (nil, nil)
func fetchDataGoKR(ctx context.Context, key string, s catalog.Symbol) ([]Candle, error) {
	begin := time.Now().AddDate(0, -7, 0).Format("20060102")
	q := url.Values{"serviceKey": {key}, "resultType": {"json"}, "numOfRows": {"300"}, "pageNo": {"1"}, "beginBasDt": {begin}}
	var u string
	var match func(map[string]string) bool
	switch {
	case s.Market == "KR":
		q.Set("likeSrtnCd", s.Symbol)
		u = dataGoBase + "/GetStockSecuritiesInfoService/getStockPriceInfo?" + q.Encode()
		match = func(it map[string]string) bool { return it["srtnCd"] == s.Symbol }
	case krIndexName[s.Symbol] != "":
		q.Set("idxNm", krIndexName[s.Symbol])
		u = dataGoBase + "/GetMarketIndexInfoService/getStockMarketIndex?" + q.Encode()
		match = func(it map[string]string) bool { return it["idxNm"] == krIndexName[s.Symbol] }
	default:
		return nil, nil
	}
	b, err := httpGet(ctx, u)
	if err != nil {
		return nil, err
	}
	return parseDataGoKR(b, match)
}

func parseDataGoKR(b []byte, match func(map[string]string) bool) ([]Candle, error) {
	var r struct {
		Response struct {
			Header struct {
				ResultCode string `json:"resultCode"`
				ResultMsg  string `json:"resultMsg"`
			} `json:"header"`
			Body struct {
				Items json.RawMessage `json:"items"`
			} `json:"body"`
		} `json:"response"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("공공데이터 응답을 읽지 못했어요(키 확인): %.80s", string(b))
	}
	if c := r.Response.Header.ResultCode; c != "" && c != "00" {
		return nil, fmt.Errorf("공공데이터 %s: %s", c, r.Response.Header.ResultMsg)
	}
	// items는 {"item":[...]} 이거나 한 건이면 {"item":{...}}, 비면 "" 으로 와요
	var wrap struct {
		Item json.RawMessage `json:"item"`
	}
	if len(r.Response.Body.Items) == 0 || json.Unmarshal(r.Response.Body.Items, &wrap) != nil || len(wrap.Item) == 0 {
		return nil, nil
	}
	var items []map[string]any
	if wrap.Item[0] == '{' {
		var one map[string]any
		if err := json.Unmarshal(wrap.Item, &one); err != nil {
			return nil, err
		}
		items = []map[string]any{one}
	} else if err := json.Unmarshal(wrap.Item, &items); err != nil {
		return nil, err
	}
	num := func(v any) float64 {
		switch x := v.(type) {
		case float64:
			return x
		case string:
			f, _ := strconv.ParseFloat(strings.ReplaceAll(x, ",", ""), 64)
			return f
		}
		return 0
	}
	var out []Candle
	for _, raw := range items {
		it := map[string]string{}
		for k, v := range raw {
			it[k] = fmt.Sprint(v)
		}
		if !match(it) || len(it["basDt"]) != 8 {
			continue
		}
		d := it["basDt"]
		c := Candle{Date: d[:4] + "-" + d[4:6] + "-" + d[6:], Open: num(raw["mkp"]), High: num(raw["hipr"]),
			Low: num(raw["lopr"]), Close: num(raw["clpr"]), Volume: num(raw["trqu"])}
		if c.Close > 0 {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

// ───────── FRED: 미국 금리·신용 스트레스 ─────────

var fredBase = "https://api.stlouisfed.org/fred"

// fetchFRED: 최근 값과 5개 관측치 전 대비 변화
func fetchFRED(ctx context.Context, key, series string) (last, chg5 float64, err error) {
	u := fredBase + "/series/observations?" + url.Values{
		"series_id": {series}, "api_key": {key}, "file_type": {"json"}, "sort_order": {"desc"}, "limit": {"20"},
	}.Encode()
	b, err := httpGet(ctx, u)
	if err != nil {
		return 0, 0, err
	}
	return parseFRED(b)
}

func parseFRED(b []byte) (last, chg5 float64, err error) {
	var r struct {
		Observations []struct {
			Value string `json:"value"`
		} `json:"observations"`
		ErrorMessage string `json:"error_message"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return 0, 0, err
	}
	if r.ErrorMessage != "" {
		return 0, 0, errors.New("FRED: " + r.ErrorMessage)
	}
	var vals []float64 // 최신순
	for _, o := range r.Observations {
		if v, err := strconv.ParseFloat(o.Value, 64); err == nil { // "." 는 결측
			vals = append(vals, v)
		}
	}
	return latestAndChange(vals)
}

func latestAndChange(newestFirst []float64) (float64, float64, error) {
	if len(newestFirst) == 0 {
		return 0, 0, errors.New("값이 없어요")
	}
	if len(newestFirst) < 6 {
		return newestFirst[0], 0, nil
	}
	return newestFirst[0], newestFirst[0] - newestFirst[5], nil
}

// ───────── ECOS: 한국 금리 ─────────

var ecosBase = "https://ecos.bok.or.kr/api"

// ecosSeries: "통계표코드/주기/항목코드" (환경변수로 바꿀 수 있어요)
func ecosSeries(env, def string) (stat, cycle, item string) {
	v := os.Getenv(env)
	if v == "" {
		v = def
	}
	p := strings.Split(v, "/")
	if len(p) != 3 {
		p = strings.Split(def, "/")
	}
	return p[0], p[1], p[2]
}

func fetchECOS(ctx context.Context, key, stat, cycle, item string) (last, chg5 float64, err error) {
	end := time.Now().In(seoul)
	start := end.AddDate(0, 0, -40)
	f := "20060102"
	u := fmt.Sprintf("%s/StatisticSearch/%s/json/kr/1/100/%s/%s/%s/%s/%s", ecosBase,
		url.PathEscape(key), stat, cycle, start.Format(f), end.Format(f), item)
	b, err := httpGet(ctx, u)
	if err != nil {
		return 0, 0, err
	}
	return parseECOS(b)
}

func parseECOS(b []byte) (last, chg5 float64, err error) {
	var r struct {
		StatisticSearch struct {
			Row []struct {
				Time  string `json:"TIME"`
				Value string `json:"DATA_VALUE"`
			} `json:"row"`
		} `json:"StatisticSearch"`
		Result *struct {
			Code    string `json:"CODE"`
			Message string `json:"MESSAGE"`
		} `json:"RESULT"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return 0, 0, err
	}
	if r.Result != nil {
		return 0, 0, fmt.Errorf("ECOS %s: %s", r.Result.Code, r.Result.Message)
	}
	rows := r.StatisticSearch.Row
	sort.Slice(rows, func(i, j int) bool { return rows[i].Time > rows[j].Time }) // 최신순
	var vals []float64
	for _, row := range rows {
		if v, err := strconv.ParseFloat(strings.ReplaceAll(row.Value, ",", ""), 64); err == nil {
			vals = append(vals, v)
		}
	}
	return latestAndChange(vals)
}

// fetchMacroData: 키가 있는 것만 받아서 quotes에 넣을 값으로
func fetchMacroData(ctx context.Context) map[string]float64 {
	out := map[string]float64{}
	put := func(name string, last, chg float64, err error) {
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s 실패: %v\n", name, err)
			return
		}
		out[name] = last
		out[name+"_CHG5"] = chg
	}
	if k := os.Getenv("FRED_API_KEY"); k != "" {
		l, c, err := fetchFRED(ctx, k, "DGS10") // 미 국채 10년물(%)
		put("US10Y", l, c, err)
		l, c, err = fetchFRED(ctx, k, "BAMLH0A0HYM2") // 미 하이일드 스프레드(%p)
		put("HY_SPREAD", l, c, err)
	}
	if k := os.Getenv("ECOS_API_KEY"); k != "" {
		st, cy, it := ecosSeries("ECOS_KR3Y", "817Y002/D/010200000") // 국고채 3년(%)
		l, c, err := fetchECOS(ctx, k, st, cy, it)
		put("KR3Y", l, c, err)
		st, cy, it = ecosSeries("ECOS_BASE_RATE", "722Y001/D/0101000") // 한국은행 기준금리(%)
		l, c, err = fetchECOS(ctx, k, st, cy, it)
		put("KR_BASE_RATE", l, c, err)
	}
	return out
}

// ───────── 금융 스트레스: 숫자로 보는 매크로 ─────────

// Stress: 0~1. 값이 하나도 없으면 ok=false (뉴스만으로 판단)
func Stress(q map[string]float64, market string) (float64, bool) {
	var parts []float64
	has := func(k string) bool { _, ok := q[k]; return ok }
	us := func() {
		if has("HY_SPREAD") {
			parts = append(parts, c01((q["HY_SPREAD"]-3.5)/3)) // 3.5%p 평온 ~ 6.5%p 위기
		}
		if has("US10Y_CHG5") {
			parts = append(parts, c01(q["US10Y_CHG5"]/0.30)) // 5영업일 +30bp 급등이면 최대
		}
	}
	kr := func() {
		if has("USDKRW_CHG5") {
			parts = append(parts, c01(q["USDKRW_CHG5"]/0.02)) // 5일 +2% 원화 약세면 최대
		}
		if has("KR3Y_CHG5") {
			parts = append(parts, c01(q["KR3Y_CHG5"]/0.25))
		}
	}
	switch market {
	case "US":
		us()
	case "KR":
		kr()
	case "ALL":
		us()
		kr()
	default:
		return 0, false
	}
	if len(parts) == 0 {
		return 0, false
	}
	var s float64
	for _, p := range parts {
		s += p
	}
	return s / float64(len(parts)), true
}

// MacroScoreWith: 뉴스 압력 + VIX + 금융 스트레스 (없는 재료는 빼고 비중을 다시 나눠요)
func MacroScoreWith(pressure, vix float64, useVIX bool, stress float64, hasStress bool) int {
	type part struct{ v, w float64 }
	parts := []part{{sat(pressure, macroK), 0.5}}
	if useVIX && vix > 0 {
		parts = append(parts, part{c01((vix - 14) / 20), 0.25})
	}
	if hasStress {
		parts = append(parts, part{stress, 0.25})
	}
	if len(parts) == 1 {
		return pct(parts[0].v)
	}
	var s, w float64
	for _, p := range parts {
		s += p.v * p.w
		w += p.w
	}
	return pct(s / w)
}

// macroData: 화면에 보여줄 숫자들 (있는 것만)
func macroData(q map[string]float64, market string) map[string]float64 {
	keys := map[string][]string{
		"US":  {"US10Y", "US10Y_CHG5", "HY_SPREAD"},
		"KR":  {"KR3Y", "KR3Y_CHG5", "KR_BASE_RATE", "USDKRW", "USDKRW_CHG5"},
		"ALL": {"US10Y", "US10Y_CHG5", "HY_SPREAD", "KR3Y", "USDKRW_CHG5"},
	}[market]
	out := map[string]float64{}
	for _, k := range keys {
		if v, ok := q[k]; ok {
			out[strings.ToLower(k)] = math.Round(v*10000) / 10000
		}
	}
	return out
}
