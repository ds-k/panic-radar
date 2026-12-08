package main

// 무료 시세 소스 (키 필요 없음)
//   Yahoo Finance 차트 API: 국내·미국 주식, 지수, VIX, 환율(KRW=X)
//   Upbit: 원화 코인 일봉
//   Coinbase: 비트코인 달러 시세 (김치 프리미엄 계산용)

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"time"
)

type Candle struct {
	Date   string  `json:"date"` // 거래소 현지 날짜 2006-01-02
	Open   float64 `json:"open"`
	High   float64 `json:"high"`
	Low    float64 `json:"low"`
	Close  float64 `json:"close"`
	Volume float64 `json:"volume"`
}

var httpClient = &http.Client{Timeout: 20 * time.Second}

const userAgent = "Mozilla/5.0 (compatible; StockWeatherBot/0.1)"

func httpGet(ctx context.Context, rawURL string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt*attempt) * 2 * time.Second):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", userAgent)
		req.Header.Set("Accept", "application/json")
		resp, err := httpClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
		resp.Body.Close()
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode == 429 || resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		return body, nil
	}
	return nil, lastErr
}

// fetchCandles: 출처별 일봉. rng는 Yahoo 기간("6mo", "2y")
func fetchCandles(ctx context.Context, src, id, rng string) ([]Candle, error) {
	switch src {
	case "yahoo":
		u := "https://query1.finance.yahoo.com/v8/finance/chart/" + url.PathEscape(id) +
			"?interval=1d&range=" + rng
		b, err := httpGet(ctx, u)
		if err != nil {
			return nil, err
		}
		return parseYahoo(b)
	case "upbit":
		b, err := httpGet(ctx, "https://api.upbit.com/v1/candles/days?market="+url.QueryEscape(id)+"&count=200")
		if err != nil {
			return nil, err
		}
		return parseUpbit(b)
	}
	return nil, fmt.Errorf("모르는 시세 출처: %s", src)
}

func parseYahoo(b []byte) ([]Candle, error) {
	var r struct {
		Chart struct {
			Result []struct {
				Meta struct {
					GMTOffset int64 `json:"gmtoffset"`
				} `json:"meta"`
				Timestamp  []int64 `json:"timestamp"`
				Indicators struct {
					Quote []struct {
						Open, High, Low, Close, Volume []*float64
					} `json:"quote"`
				} `json:"indicators"`
			} `json:"result"`
			Error *struct {
				Description string `json:"description"`
			} `json:"error"`
		} `json:"chart"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("yahoo JSON: %w", err)
	}
	if r.Chart.Error != nil {
		return nil, errors.New("yahoo: " + r.Chart.Error.Description)
	}
	if len(r.Chart.Result) == 0 || len(r.Chart.Result[0].Indicators.Quote) == 0 {
		return nil, errors.New("yahoo: 데이터 없음")
	}
	res := r.Chart.Result[0]
	q := res.Indicators.Quote[0]
	val := func(a []*float64, i int) float64 {
		if i < len(a) && a[i] != nil {
			return *a[i]
		}
		return 0
	}
	var out []Candle
	seen := map[string]int{}
	for i, ts := range res.Timestamp {
		c := val(q.Close, i)
		if c == 0 {
			continue // 휴장·결측
		}
		d := time.Unix(ts+res.Meta.GMTOffset, 0).UTC().Format("2006-01-02")
		cd := Candle{Date: d, Open: val(q.Open, i), High: val(q.High, i), Low: val(q.Low, i), Close: c, Volume: val(q.Volume, i)}
		if j, ok := seen[d]; ok { // 같은 날짜가 두 번 오면 마지막 값
			out[j] = cd
			continue
		}
		seen[d] = len(out)
		out = append(out, cd)
	}
	return out, nil
}

func parseUpbit(b []byte) ([]Candle, error) {
	var rows []struct {
		KST    string  `json:"candle_date_time_kst"`
		Open   float64 `json:"opening_price"`
		High   float64 `json:"high_price"`
		Low    float64 `json:"low_price"`
		Close  float64 `json:"trade_price"`
		Volume float64 `json:"candle_acc_trade_volume"`
	}
	if err := json.Unmarshal(b, &rows); err != nil {
		return nil, fmt.Errorf("upbit JSON: %w", err)
	}
	out := make([]Candle, 0, len(rows))
	for _, r := range rows {
		if len(r.KST) < 10 || r.Close == 0 {
			continue
		}
		out = append(out, Candle{Date: r.KST[:10], Open: r.Open, High: r.High, Low: r.Low, Close: r.Close, Volume: r.Volume})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date }) // 업비트는 최신순으로 줘요
	return out, nil
}

func fetchCoinbaseSpot(ctx context.Context, product string) (float64, error) {
	b, err := httpGet(ctx, "https://api.exchange.coinbase.com/products/"+url.PathEscape(product)+"/ticker")
	if err != nil {
		return 0, err
	}
	return parseCoinbase(b)
}

func parseCoinbase(b []byte) (float64, error) {
	var r struct {
		Price string `json:"price"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return 0, err
	}
	return strconv.ParseFloat(r.Price, 64)
}

// lastClose: 일봉의 마지막 종가 (VIX, 환율용)
func lastClose(ctx context.Context, yahooID string) (float64, error) {
	cs, err := fetchCandles(ctx, "yahoo", yahooID, "5d")
	if err != nil {
		return 0, err
	}
	if len(cs) == 0 {
		return 0, errors.New("데이터 없음")
	}
	return cs[len(cs)-1].Close, nil
}
