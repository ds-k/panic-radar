package main

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

//go:embed sources.json
var defaultSources []byte

type RSSSource struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Region string `json:"region"`
	Lang   string `json:"lang"`
}

type GoogleNewsQuery struct {
	Q      string `json:"q"`
	Lang   string `json:"lang"` // ko | en
	Region string `json:"region"`
}

type GDELTQuery struct {
	Query  string `json:"query"`
	Region string `json:"region"`
}

type Sources struct {
	RSS         []RSSSource       `json:"rss"`
	GoogleNews  []GoogleNewsQuery `json:"google_news"`
	GDELT       []GDELTQuery      `json:"gdelt"`
	Naver       []string          `json:"naver"`
	CryptoPanic bool              `json:"cryptopanic"`
}

type Config struct {
	SupabaseURL      string
	SupabaseKey      string
	NaverID          string
	NaverSecret      string
	CryptoPanicToken string
	CryptoPanicURL   string
	DARTKey          string
	MaxAge           time.Duration // 이보다 오래된 기사는 버림
	Concurrency      int
	SimThreshold     int // 제목 simhash 해밍거리 이하면 같은 사건으로 묶음
	Sources          Sources
}

func loadConfig() (Config, error) {
	c := Config{
		SupabaseURL:      strings.TrimRight(os.Getenv("SUPABASE_URL"), "/"),
		SupabaseKey:      os.Getenv("SUPABASE_SERVICE_ROLE_KEY"),
		NaverID:          os.Getenv("NAVER_CLIENT_ID"),
		NaverSecret:      os.Getenv("NAVER_CLIENT_SECRET"),
		CryptoPanicToken: os.Getenv("CRYPTOPANIC_TOKEN"),
		DARTKey:          os.Getenv("DART_API_KEY"),
		CryptoPanicURL:   envOr("CRYPTOPANIC_URL", "https://cryptopanic.com/api/developer/v2/posts/"),
		MaxAge:           48 * time.Hour,
		Concurrency:      8,
		SimThreshold:     8,
	}
	if v := os.Getenv("MAX_AGE"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return c, fmt.Errorf("MAX_AGE: %w", err)
		}
		c.MaxAge = d
	}
	if v := os.Getenv("CONCURRENCY"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return c, fmt.Errorf("CONCURRENCY는 1 이상의 숫자여야 해요")
		}
		c.Concurrency = n
	}
	if v := os.Getenv("SIM_THRESHOLD"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return c, fmt.Errorf("SIM_THRESHOLD: %w", err)
		}
		c.SimThreshold = n
	}

	raw := defaultSources
	if p := os.Getenv("SOURCES_FILE"); p != "" {
		b, err := os.ReadFile(p)
		if err != nil {
			return c, fmt.Errorf("SOURCES_FILE: %w", err)
		}
		raw = b
	}
	if err := json.Unmarshal(raw, &c.Sources); err != nil {
		return c, fmt.Errorf("sources.json 파싱: %w", err)
	}
	return c, nil
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// loadDotEnv: 이미 설정된 환경변수는 덮어쓰지 않는 간단한 .env 로더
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
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if _, exists := os.LookupEnv(k); !exists {
			os.Setenv(k, v)
		}
	}
}
