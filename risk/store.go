package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"stockweather/internal/supa"
)

type Store struct{ c *supa.Client }

type priceRow struct {
	Symbol string `json:"symbol"`
	Candle
}

func (s *Store) LastPriceUpdate(ctx context.Context) (time.Time, error) {
	b, err := s.c.Do(ctx, http.MethodGet, "/price_daily?select=updated_at&order=updated_at.desc&limit=1", nil, "")
	if err != nil {
		return time.Time{}, err
	}
	var rows []struct {
		UpdatedAt time.Time `json:"updated_at"`
	}
	if err := json.Unmarshal(b, &rows); err != nil || len(rows) == 0 {
		return time.Time{}, err
	}
	return rows[0].UpdatedAt, nil
}

func (s *Store) UpsertPrices(ctx context.Context, rows []priceRow) error {
	type withTime struct {
		priceRow
		UpdatedAt string `json:"updated_at"`
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for i := 0; i < len(rows); i += 1000 {
		end := min(i+1000, len(rows))
		batch := make([]withTime, 0, end-i)
		for _, r := range rows[i:end] {
			batch = append(batch, withTime{r, now})
		}
		if _, err := s.c.Do(ctx, http.MethodPost, "/price_daily?on_conflict=symbol,date", batch,
			"resolution=merge-duplicates,return=minimal"); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) LoadPrices(ctx context.Context, since string) (map[string][]Candle, error) {
	out := map[string][]Candle{}
	for off := 0; ; off += 1000 {
		q := url.Values{
			"select": {"symbol,date,open,high,low,close,volume"},
			"date":   {"gte." + since},
			"order":  {"symbol.asc,date.asc"},
			"limit":  {"1000"},
			"offset": {strconv.Itoa(off)},
		}
		b, err := s.c.Do(ctx, http.MethodGet, "/price_daily?"+q.Encode(), nil, "")
		if err != nil {
			return nil, err
		}
		var rows []priceRow
		if err := json.Unmarshal(b, &rows); err != nil {
			return nil, err
		}
		for _, r := range rows {
			out[r.Symbol] = append(out[r.Symbol], r.Candle)
		}
		if len(rows) < 1000 {
			return out, nil
		}
	}
}

func (s *Store) NewsFeatures(ctx context.Context) (map[string]NewsFeat, error) {
	b, err := s.c.Do(ctx, http.MethodPost, "/rpc/risk_news_features", map[string]int{"p_hours": 24}, "")
	if err != nil {
		return nil, err
	}
	var rows []NewsFeat
	if err := json.Unmarshal(b, &rows); err != nil {
		return nil, err
	}
	out := make(map[string]NewsFeat, len(rows))
	for _, r := range rows {
		out[r.Symbol] = r
	}
	return out, nil
}

// Cleanup: 오래된 뉴스·지표 기록·수집 로그를 정리해요 (무료 플랜 용량 안에서 오래 쓰기)
func (s *Store) Cleanup(ctx context.Context) (string, error) {
	b, err := s.c.Do(ctx, http.MethodPost, "/rpc/cleanup_old_data", map[string]any{}, "")
	return string(b), err
}

func (s *Store) MacroFeatures(ctx context.Context) ([]MacroFeat, error) {
	b, err := s.c.Do(ctx, http.MethodPost, "/rpc/risk_macro_features", map[string]int{"p_hours": 24}, "")
	if err != nil {
		return nil, err
	}
	var rows []MacroFeat
	return rows, json.Unmarshal(b, &rows)
}

func (s *Store) SaveQuotes(ctx context.Context, q map[string]float64) error {
	type row struct {
		Key       string  `json:"key"`
		Value     float64 `json:"value"`
		UpdatedAt string  `json:"updated_at"`
	}
	now := time.Now().UTC().Format(time.RFC3339)
	var rows []row
	for k, v := range q {
		rows = append(rows, row{k, v, now})
	}
	if len(rows) == 0 {
		return nil
	}
	_, err := s.c.Do(ctx, http.MethodPost, "/market_quotes?on_conflict=key", rows, "resolution=merge-duplicates,return=minimal")
	return err
}

func (s *Store) LoadQuotes(ctx context.Context) (map[string]float64, error) {
	b, err := s.c.Do(ctx, http.MethodGet, "/market_quotes?select=key,value", nil, "")
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Key   string  `json:"key"`
		Value float64 `json:"value"`
	}
	if err := json.Unmarshal(b, &rows); err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for _, r := range rows {
		out[r.Key] = r.Value
	}
	return out, nil
}

type historyRow struct {
	Scope  string    `json:"scope"` // symbol | market
	Key    string    `json:"key"`
	Bucket time.Time `json:"bucket"` // 1시간 단위
	Scores
	Weather string   `json:"weather"` // 날씨 코드
	Macro   *int     `json:"macro"`
	Kimchi  *float64 `json:"kimchi"`
}

func (s *Store) SaveCalibration(ctx context.Context, rows []CalibRow) error {
	_, err := s.c.Do(ctx, http.MethodPost, "/risk_calibration?on_conflict=market,horizon,bucket_lo", rows,
		"resolution=merge-duplicates,return=minimal")
	return err
}

// LoadCalibration: "시장|기간" → 점수 구간들
func (s *Store) LoadCalibration(ctx context.Context) (map[string][]CalibRow, error) {
	b, err := s.c.Do(ctx, http.MethodGet, "/risk_calibration?select=*", nil, "")
	if err != nil {
		return nil, err
	}
	var rows []CalibRow
	if err := json.Unmarshal(b, &rows); err != nil {
		return nil, err
	}
	out := map[string][]CalibRow{}
	for _, r := range rows {
		k := r.Market + "|" + r.Horizon
		out[k] = append(out[k], r)
	}
	return out, nil
}

// MarketWeather: 직전에 저장된 시장별 날씨 코드 (알림 비교용)
func (s *Store) MarketWeather(ctx context.Context) (map[string]string, error) {
	b, err := s.c.Do(ctx, http.MethodGet, "/market_indicators?select=market,weather", nil, "")
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Market  string  `json:"market"`
		Weather Weather `json:"weather"`
	}
	if err := json.Unmarshal(b, &rows); err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, r := range rows {
		if r.Weather.Code != "" {
			out[r.Market] = r.Weather.Code
		}
	}
	return out, nil
}

func (s *Store) Save(ctx context.Context, snap Snapshot) error {
	if _, err := s.c.Do(ctx, http.MethodPost, "/symbol_indicators?on_conflict=symbol", snap.Symbols,
		"resolution=merge-duplicates,return=minimal"); err != nil {
		return err
	}
	if _, err := s.c.Do(ctx, http.MethodPost, "/market_indicators?on_conflict=market", snap.Markets,
		"resolution=merge-duplicates,return=minimal"); err != nil {
		return err
	}
	bucket := time.Now().UTC().Truncate(time.Hour)
	var hist []historyRow
	for _, r := range snap.Symbols {
		hist = append(hist, historyRow{Scope: "symbol", Key: r.Symbol, Bucket: bucket, Scores: r.Scores, Weather: r.Weather.Code})
	}
	for _, r := range snap.Markets {
		m := r.Macro
		hist = append(hist, historyRow{Scope: "market", Key: r.Market, Bucket: bucket, Scores: r.Scores, Weather: r.Weather.Code, Macro: &m, Kimchi: r.Kimchi})
	}
	_, err := s.c.Do(ctx, http.MethodPost, "/indicator_history?on_conflict=scope,key,bucket", hist,
		"resolution=merge-duplicates,return=minimal")
	return err
}
