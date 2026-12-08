package main

// ─────────────────────────────────────────────────────────────
// 유료 LLM 분석 (보일러플레이트) — 기본은 꺼져 있어요.
//
// 켜는 법 (.env):
//   ANALYZER_MODE=hybrid        # rule(기본·무료) | hybrid(추천) | llm
//   ANTHROPIC_API_KEY=sk-ant-...
//   ANTHROPIC_MODEL=claude-haiku-5-5   # 저렴한 모델 권장
//   LLM_MIN_IMPACT=50           # hybrid: 룰 점수가 이 이상인 기사만 LLM으로 재분석
//   LLM_MAX_PER_RUN=30          # 비용 안전장치: 한 번 실행에 LLM으로 보낼 최대 기사 수
//
// 키가 없으면 자동으로 무료 룰 엔진으로 돌아가요.
// ─────────────────────────────────────────────────────────────

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

type ClaudeEngine struct {
	Key, Model, BaseURL string
	D                   *Dict
	http                *http.Client
}

func NewClaudeEngine(key, model, baseURL string, d *Dict) *ClaudeEngine {
	if baseURL == "" {
		baseURL = "https://api.anthropic.com"
	}
	return &ClaudeEngine{Key: key, Model: model, BaseURL: strings.TrimRight(baseURL, "/"), D: d,
		http: &http.Client{Timeout: 60 * time.Second}}
}

func (c *ClaudeEngine) Name() string { return "llm" }

const llmSystem = `너는 금융 뉴스 리스크 분석가야. 각 뉴스가 주식·코인 가격에 줄 영향을 분석해서 JSON 배열로만 답해.
형식: [{"id":숫자,"sentiment":-1~1,"impact":0~100,"events":["이벤트ID"],"links":[{"symbol":"종목코드","weight":0~1,"direction":-1|0|1,"hop":1|2|3,"reason":"한국어 한 줄"}]}]
- symbol은 반드시 제공된 종목 목록에서만 골라.
- hop: 1=직접 언급, 2=같은 섹터/공급망 파급, 3=시장 전체.
- impact는 실제 가격 충격 가능성. 루머·소규모 매체는 낮게.
- JSON 외의 글은 쓰지 마.`

func (c *ClaudeEngine) Analyze(ctx context.Context, ns []News) ([]Result, error) {
	var out []Result
	for i := 0; i < len(ns); i += 10 { // 10건씩 묶어서 요청 → 호출 수 절약
		end := min(i+10, len(ns))
		rs, err := c.analyzeBatch(ctx, ns[i:end])
		if err != nil {
			return out, err
		}
		out = append(out, rs...)
	}
	return out, nil
}

func (c *ClaudeEngine) analyzeBatch(ctx context.Context, ns []News) ([]Result, error) {
	type item struct {
		ID      int64  `json:"id"`
		Title   string `json:"title"`
		Summary string `json:"summary,omitempty"`
		Region  string `json:"region"`
	}
	items := make([]item, len(ns))
	for i, n := range ns {
		items[i] = item{n.ID, n.Title, n.Summary, n.Region}
	}
	var syms, evs []string
	for _, s := range c.D.Symbols {
		syms = append(syms, s.Symbol+"="+s.Name)
	}
	for _, e := range c.D.Events {
		evs = append(evs, e.ID)
	}
	newsJSON, _ := json.Marshal(items)
	user := fmt.Sprintf("종목 목록: %s\n이벤트ID 목록: %s\n뉴스:\n%s",
		strings.Join(syms, ", "), strings.Join(evs, ", "), newsJSON)

	reqBody := map[string]any{
		"model":      c.Model,
		"max_tokens": 4000,
		"system":     llmSystem,
		"messages":   []map[string]string{{"role": "user", "content": user}},
	}
	b, _ := json.Marshal(reqBody)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/v1/messages", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-api-key", c.Key)
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("content-type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 5<<20))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Claude API HTTP %d: %s", resp.StatusCode, truncate(string(body), 200))
	}
	var msg struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(body, &msg); err != nil {
		return nil, err
	}
	var text strings.Builder
	for _, c := range msg.Content {
		if c.Type == "text" {
			text.WriteString(c.Text)
		}
	}
	return c.parse(text.String(), ns)
}

// parse: 모델 답에서 JSON 배열만 꺼내고, 모르는 종목·범위 밖 값은 걸러요
func (c *ClaudeEngine) parse(text string, ns []News) ([]Result, error) {
	i, j := strings.Index(text, "["), strings.LastIndex(text, "]")
	if i < 0 || j <= i {
		return nil, errors.New("LLM 응답에 JSON 배열이 없어요")
	}
	var raw []struct {
		ID        int64    `json:"id"`
		Sentiment float64  `json:"sentiment"`
		Impact    int      `json:"impact"`
		Events    []string `json:"events"`
		Links     []Link   `json:"links"`
	}
	if err := json.Unmarshal([]byte(text[i:j+1]), &raw); err != nil {
		return nil, fmt.Errorf("LLM JSON: %w", err)
	}
	asked := map[int64]bool{}
	for _, n := range ns {
		asked[n.ID] = true
	}
	knownEvent := map[string]bool{}
	for _, e := range c.D.Events {
		knownEvent[e.ID] = true
	}
	var out []Result
	for _, r := range raw {
		if !asked[r.ID] {
			continue
		}
		res := Result{NewsID: r.ID, Engine: "llm", Events: []string{},
			Sentiment: round2(clamp(r.Sentiment, -1, 1)),
			Impact:    int(clamp(float64(r.Impact), 0, 100))}
		for _, e := range r.Events {
			if knownEvent[e] {
				res.Events = append(res.Events, e)
			}
		}
		res.HalfLifeH = c.D.HalfLife(res.Events)
		seen := map[string]bool{}
		for _, l := range r.Links {
			sym := strings.ToUpper(strings.TrimSpace(l.Symbol))
			if _, ok := c.D.bySymbol[sym]; !ok {
				if _, ok := c.D.bySymbol[l.Symbol]; !ok { // 국내 6자리 코드는 그대로
					continue
				}
				sym = l.Symbol
			}
			if seen[sym] {
				continue
			}
			seen[sym] = true
			hop := l.Hop
			if hop < 1 || hop > 3 {
				hop = 2
			}
			dir := l.Direction
			if dir > 1 || dir < -1 {
				dir = 0
			}
			res.Links = append(res.Links, Link{NewsID: r.ID, Symbol: sym, Weight: round2(clamp(l.Weight, 0.1, 1)),
				Direction: dir, Hop: hop, Reason: truncate(l.Reason, 120)})
		}
		out = append(out, res)
	}
	return out, nil
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// ───────── 하이브리드: 룰로 전부 → 중요한 것만 LLM ─────────

type HybridEngine struct {
	Base, LLM Engine
	MinImpact int
	MaxPerRun int
	used      int
}

func (h *HybridEngine) Name() string { return "hybrid" }

// ResetBudget: 실행(run)마다 한도를 새로 채워요
func (h *HybridEngine) ResetBudget() { h.used = 0 }

func (h *HybridEngine) Analyze(ctx context.Context, ns []News) ([]Result, error) {
	res, err := h.Base.Analyze(ctx, ns)
	if err != nil {
		return nil, err
	}
	var pick []News
	idx := map[int64]int{}
	for i, r := range res {
		idx[r.NewsID] = i
		if r.Impact >= h.MinImpact && h.used < h.MaxPerRun {
			pick = append(pick, ns[i])
			h.used++
		}
	}
	if len(pick) == 0 {
		return res, nil
	}
	better, err := h.LLM.Analyze(ctx, pick)
	if err != nil {
		log.Printf("LLM 분석 실패 → 룰 결과 유지: %v", err)
	}
	for _, b := range better { // 실패해도 성공한 배치까지는 반영
		if i, ok := idx[b.NewsID]; ok {
			res[i] = b
		}
	}
	return res, nil
}
