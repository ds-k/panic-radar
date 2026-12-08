// 증시날씨 3단계: 뉴스 분석기
//
//	go run ./analyzer -in news.jsonl   # DB 없이 파일로 분석 (수집기 -dry 출력 그대로)
//	go run ./analyzer -once            # DB의 미분석 뉴스를 분석하고 종료
//	go run ./analyzer -every 5m        # 상주 모드
//
// 기본은 무료 룰 엔진. 유료 LLM은 llm.go 맨 위 설명대로 .env로만 켜요.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"stockweather/internal/supa"
)

func main() {
	in := flag.String("in", "", "JSON Lines 파일을 분석해 표준출력으로 (DB 안 씀)")
	once := flag.Bool("once", false, "한 번만 분석하고 종료")
	every := flag.Duration("every", 5*time.Minute, "반복 주기")
	flag.Parse()
	loadDotEnv(".env")

	d, err := LoadDict()
	if err != nil {
		log.Fatal(err)
	}
	eng := buildEngine(d)
	log.Printf("분석 엔진: %s · 종목 %d개 · 이벤트 %d종", eng.Name(), len(d.Symbols), len(d.Events))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *in != "" {
		if err := analyzeFile(ctx, eng, *in); err != nil {
			log.Fatal(err)
		}
		return
	}

	c, err := supa.New(os.Getenv("SUPABASE_URL"), os.Getenv("SUPABASE_SERVICE_ROLE_KEY"))
	if err != nil {
		log.Fatalf("%v (DB 없이 보려면 -in 파일)", err)
	}
	st := &Store{c: c}
	if err := st.SyncSymbols(ctx, d.Symbols); err != nil {
		log.Fatalf("종목 사전 동기화 실패: %v", err)
	}

	run := func() {
		if h, ok := eng.(*HybridEngine); ok {
			h.ResetBudget()
		}
		total := 0
		for batch := 0; batch < 10; batch++ { // 한 번에 최대 3,000건
			ns, err := st.Pending(ctx, 300)
			if err != nil {
				log.Printf("미분석 뉴스 조회 실패: %v", err)
				return
			}
			if len(ns) == 0 {
				break
			}
			rs, err := eng.Analyze(ctx, ns)
			if err != nil {
				log.Printf("분석 실패: %v", err)
				return
			}
			if err := st.Save(ctx, rs); err != nil {
				log.Printf("저장 실패: %v", err)
				return
			}
			total += len(rs)
			if len(ns) < 300 {
				break
			}
		}
		log.Printf("뉴스 %d건 분석 완료", total)
	}
	run()
	if *once {
		return
	}
	t := time.NewTicker(*every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}

// buildEngine: ANALYZER_MODE에 따라 엔진 선택. 키가 없으면 항상 무료 룰 엔진
func buildEngine(d *Dict) Engine {
	rule := &RuleEngine{D: d}
	mode := strings.ToLower(os.Getenv("ANALYZER_MODE"))
	if mode == "" || mode == "rule" {
		return rule
	}
	key := os.Getenv("ANTHROPIC_API_KEY")
	if key == "" {
		log.Printf("ANALYZER_MODE=%s 이지만 ANTHROPIC_API_KEY가 없어서 무료 룰 엔진으로 돌아요", mode)
		return rule
	}
	llm := NewClaudeEngine(key, envOr("ANTHROPIC_MODEL", "claude-haiku-5-5"), os.Getenv("ANTHROPIC_BASE_URL"), d)
	if mode == "llm" {
		return llm
	}
	return &HybridEngine{Base: rule, LLM: llm,
		MinImpact: envInt("LLM_MIN_IMPACT", 50), MaxPerRun: envInt("LLM_MAX_PER_RUN", 30)}
}

// analyzeFile: 수집기 -dry 출력(JSON Lines)을 읽어서 사람이 보기 좋게 출력
func analyzeFile(ctx context.Context, eng Engine, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var ns []News
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var n News
		if json.Unmarshal(sc.Bytes(), &n) != nil || n.Title == "" {
			continue
		}
		if n.ID == 0 {
			n.ID = int64(len(ns) + 1)
		}
		ns = append(ns, n)
	}
	rs, err := eng.Analyze(ctx, ns)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	for i, r := range rs {
		if r.Links == nil {
			r.Links = []Link{}
		}
		_ = enc.Encode(map[string]any{"title": ns[i].Title, "impact": r.Impact, "sentiment": r.Sentiment,
			"events": r.Events, "links": r.Links})
	}
	fmt.Fprintf(os.Stderr, "뉴스 %d건 분석 완료\n", len(rs))
	return nil
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(k)); err == nil {
		return n
	}
	return def
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if _, exists := os.LookupEnv(k); !exists {
			os.Setenv(k, strings.Trim(strings.TrimSpace(v), `"'`))
		}
	}
}
