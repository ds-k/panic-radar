// Package catalog: 분석기와 위험도 엔진이 함께 쓰는 종목 목록
package catalog

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed symbols.json
var raw []byte

type Symbol struct {
	Symbol  string   `json:"symbol"`
	Name    string   `json:"name"`
	Market  string   `json:"market"` // KR | US | CRYPTO | INDEX
	Sector  string   `json:"sector"`
	Aliases []string `json:"aliases"`
	Exclude []string `json:"exclude,omitempty"`
	// Quote: 시세 출처 "yahoo:247540.KQ" / "upbit:KRW-BTC". 비우면 시장별 기본값
	Quote string `json:"quote,omitempty"`
}

func Load() ([]Symbol, error) {
	var ss []Symbol
	if err := json.Unmarshal(raw, &ss); err != nil {
		return nil, fmt.Errorf("symbols.json: %w", err)
	}
	seen := map[string]bool{}
	for _, s := range ss {
		if seen[s.Symbol] {
			return nil, fmt.Errorf("종목 중복: %s", s.Symbol)
		}
		seen[s.Symbol] = true
	}
	return ss, nil
}

// QuoteSource: 무료 시세 출처와 그 출처에서의 코드
//
//	KR(코스피) → yahoo 005930.KS, US → yahoo NVDA, CRYPTO → upbit KRW-BTC
func (s Symbol) QuoteSource() (src, id string) {
	if s.Quote != "" {
		if a, b, ok := strings.Cut(s.Quote, ":"); ok {
			return a, b
		}
	}
	switch s.Market {
	case "KR":
		return "yahoo", s.Symbol + ".KS"
	case "CRYPTO":
		return "upbit", "KRW-" + s.Symbol
	default:
		return "yahoo", s.Symbol
	}
}

// Region: 시장 코드 → 뉴스 지역 이름
func (s Symbol) Region() string {
	switch s.Market {
	case "KR":
		return "KR"
	case "CRYPTO":
		return "CRYPTO"
	case "INDEX":
		if strings.HasPrefix(s.Sector, "index_kr") {
			return "KR"
		}
		return "US"
	}
	return "US"
}
