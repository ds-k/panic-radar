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

// SyncSymbols: 종목 사전을 DB에 맞춰요 (news_links가 이 표를 참조해요)
func (s *Store) SyncSymbols(ctx context.Context, syms []*Symbol) error {
	type row struct {
		Symbol  string   `json:"symbol"`
		Name    string   `json:"name"`
		Market  string   `json:"market"`
		Sector  string   `json:"sector"`
		Aliases []string `json:"aliases"`
	}
	rows := make([]row, len(syms))
	for i, x := range syms {
		rows[i] = row{x.Symbol, x.Name, x.Market, x.Sector, x.Aliases}
	}
	_, err := s.c.Do(ctx, http.MethodPost, "/symbols?on_conflict=symbol", rows,
		"resolution=merge-duplicates,return=minimal")
	return err
}

// Pending: 아직 분석 안 된 기사. 최신 기사부터 (신선한 뉴스가 더 중요해서)
func (s *Store) Pending(ctx context.Context, limit int) ([]News, error) {
	q := url.Values{
		"select":      {"id,title,summary,source,region,tickers,published_at"},
		"analyzed_at": {"is.null"},
		"order":       {"published_at.desc"},
		"limit":       {strconv.Itoa(limit)},
	}
	b, err := s.c.Do(ctx, http.MethodGet, "/news?"+q.Encode(), nil, "")
	if err != nil {
		return nil, err
	}
	var ns []News
	return ns, json.Unmarshal(b, &ns)
}

// Save: 분석 결과 저장 → 이전 연결 삭제 후 새 연결 → 분석 완료 표시
func (s *Store) Save(ctx context.Context, rs []Result) error {
	if len(rs) == 0 {
		return nil
	}
	ids := make([]int64, len(rs))
	var links []Link
	for i, r := range rs {
		ids[i] = r.NewsID
		links = append(links, r.Links...)
	}
	in := url.QueryEscape(supa.InList(ids))
	if _, err := s.c.Do(ctx, http.MethodPost, "/news_analysis?on_conflict=news_id", rs,
		"resolution=merge-duplicates,return=minimal"); err != nil {
		return err
	}
	if _, err := s.c.Do(ctx, http.MethodDelete, "/news_links?news_id="+in, nil, "return=minimal"); err != nil {
		return err
	}
	if len(links) > 0 {
		if _, err := s.c.Do(ctx, http.MethodPost, "/news_links", links, "return=minimal"); err != nil {
			return err
		}
	}
	_, err := s.c.Do(ctx, http.MethodPatch, "/news?id="+in,
		map[string]string{"analyzed_at": time.Now().UTC().Format(time.RFC3339)}, "return=minimal")
	return err
}
