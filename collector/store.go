package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Store interface {
	Warm(ctx context.Context, d *Deduper) error
	Save(ctx context.Context, arts []Article) (int, error)
	LogRun(ctx context.Context, s RunStats) error
	// RepairDates: 발행 시각 대신 수집 시각이 들어간 최근 기사를 기사 페이지 시각으로 고쳐요
	RepairDates(ctx context.Context) error
}

// ───────── Supabase (PostgREST) — DB 드라이버 없이 REST로 저장 ─────────

type Supabase struct {
	base, key string
	c         *http.Client
}

func NewSupabase(base, key string) (*Supabase, error) {
	if base == "" || key == "" {
		return nil, errors.New("SUPABASE_URL, SUPABASE_SERVICE_ROLE_KEY가 필요해요")
	}
	return &Supabase{base: base + "/rest/v1", key: key, c: &http.Client{Timeout: 30 * time.Second}}, nil
}

func (s *Supabase) do(ctx context.Context, method, path string, body any, prefer string) ([]byte, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.base+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("apikey", s.key)
	// 예전 service_role 키(JWT)만 Authorization에 넣어요. 새 sb_secret_ 키는 apikey 헤더만으로 충분해요
	if strings.HasPrefix(s.key, "eyJ") {
		req.Header.Set("Authorization", "Bearer "+s.key)
	}
	req.Header.Set("Content-Type", "application/json")
	if prefer != "" {
		req.Header.Set("Prefer", prefer)
	}
	resp, err := s.c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 50<<20))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s %s → HTTP %d: %s", method, path, resp.StatusCode, truncateRunes(string(out), 200))
	}
	return out, nil
}

// Warm: 최근 기사들의 해시/지문을 불러와서 재시작해도 중복 판정이 이어지게 해요
func (s *Supabase) Warm(ctx context.Context, d *Deduper) error {
	since := time.Now().Add(-d.window).UTC().Format(time.RFC3339)
	const page = 1000
	total := 0
	for off := 0; ; off += page {
		q := url.Values{
			"select":       {"url_hash,simhash,cluster_key,published_at"},
			"published_at": {"gte." + since},
			"order":        {"published_at.asc"},
			"limit":        {strconv.Itoa(page)},
			"offset":       {strconv.Itoa(off)},
		}
		b, err := s.do(ctx, http.MethodGet, "/news?"+q.Encode(), nil, "")
		if err != nil {
			return err
		}
		var rows []struct {
			URLHash     string    `json:"url_hash"`
			Simhash     int64     `json:"simhash"`
			ClusterKey  string    `json:"cluster_key"`
			PublishedAt time.Time `json:"published_at"`
		}
		if err := json.Unmarshal(b, &rows); err != nil {
			return err
		}
		for _, r := range rows {
			d.Remember(r.URLHash, uint64(r.Simhash), r.ClusterKey, r.PublishedAt)
		}
		total += len(rows)
		if len(rows) < page {
			break
		}
	}
	log.Printf("최근 %s 기사 %d건을 기억했어요", d.window, total)
	return nil
}

// RepairDates: 최근 3일 안에 수집됐는데 발행 시각이 수집 시각과 같은 기사(피드에 시각이 없던 기사)를
// 기사 페이지의 실제 발행 시각으로 고쳐요. 한 번에 최대 maxPageDateFetch건만 열어요.
func (s *Supabase) RepairDates(ctx context.Context) error {
	q := url.Values{
		"select":     {"id,url,published_at,fetched_at"},
		"fetched_at": {"gte." + time.Now().Add(-72*time.Hour).UTC().Format(time.RFC3339)},
		"order":      {"fetched_at.desc"},
		"limit":      {"1000"},
	}
	b, err := s.do(ctx, http.MethodGet, "/news?"+q.Encode(), nil, "")
	if err != nil {
		return err
	}
	var rows []struct {
		ID          int64     `json:"id"`
		URL         string    `json:"url"`
		PublishedAt time.Time `json:"published_at"`
		FetchedAt   time.Time `json:"fetched_at"`
	}
	if err := json.Unmarshal(b, &rows); err != nil {
		return err
	}
	now := time.Now()
	tried, fixed := 0, 0
	for _, r := range rows {
		if tried >= maxPageDateFetch {
			break
		}
		if d := r.PublishedAt.Sub(r.FetchedAt); d > 3*time.Second || d < -3*time.Second {
			continue
		}
		tried++
		t := pageDate(ctx, httpClient, r.URL, now)
		if t.IsZero() {
			continue
		}
		body := map[string]string{"published_at": t.Format(time.RFC3339)}
		if _, err := s.do(ctx, http.MethodPatch, "/news?id=eq."+strconv.FormatInt(r.ID, 10), body, "return=minimal"); err != nil {
			return err
		}
		fixed++
	}
	if tried > 0 {
		log.Printf("저장된 기사 중 발행 시각이 수집 시각으로 들어간 %d건을 확인해 %d건을 고쳤어요", tried, fixed)
	}
	return nil
}

// Save: url_hash가 겹치면 무시하고, 실제로 들어간 행 수를 돌려줘요
func (s *Supabase) Save(ctx context.Context, arts []Article) (int, error) {
	inserted := 0
	for i := 0; i < len(arts); i += 500 {
		end := min(i+500, len(arts))
		b, err := s.do(ctx, http.MethodPost, "/news?on_conflict=url_hash&select=id", arts[i:end],
			"resolution=ignore-duplicates,return=representation")
		if err != nil {
			return inserted, err
		}
		var ids []struct{ ID int64 }
		_ = json.Unmarshal(b, &ids)
		inserted += len(ids)
	}
	return inserted, nil
}

func (s *Supabase) LogRun(ctx context.Context, st RunStats) error {
	_, err := s.do(ctx, http.MethodPost, "/collector_runs", st, "return=minimal")
	return err
}

// ───────── -dry 모드: JSON Lines로 출력 ─────────

type StdoutStore struct{}

func (StdoutStore) Warm(context.Context, *Deduper) error { return nil }

func (StdoutStore) Save(_ context.Context, arts []Article) (int, error) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	for _, a := range arts {
		if err := enc.Encode(a); err != nil {
			return 0, err
		}
	}
	return len(arts), nil
}

func (StdoutStore) LogRun(context.Context, RunStats) error { return nil }

func (StdoutStore) RepairDates(context.Context) error { return nil }
