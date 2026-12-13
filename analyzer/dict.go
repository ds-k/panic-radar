package main

import (
	"embed"

	"encoding/json"
	"fmt"
	"regexp"
	"stockweather/internal/catalog"
	"strings"
	"unicode"
)

//go:embed data/events.json
var dataFS embed.FS

type Symbol struct {
	Symbol  string   `json:"symbol"`
	Name    string   `json:"name"`
	Market  string   `json:"market"` // KR | US | CRYPTO | INDEX
	Sector  string   `json:"sector"`
	Aliases []string `json:"aliases"`
	Exclude []string `json:"exclude,omitempty"`

	ko []string       // 한글 별칭: 부분일치
	en *regexp.Regexp // 영어 별칭: 단어 단위, 대소문자 구분 (Meta vs meta-analysis)
}

type Event struct {
	ID           string             `json:"id"`
	Label        string             `json:"label"`
	Polarity     float64            `json:"polarity"` // -1(악재) ~ +1(호재)
	Severity     float64            `json:"severity"` // 0 ~ 1
	Macro        bool               `json:"macro"`
	Horizon      string             `json:"horizon"` // short | medium | long
	Region       string             `json:"region"`
	Keywords     []string           `json:"keywords"`
	Sectors      map[string]float64 `json:"sectors"`
	SuppressedBy []string           `json:"suppressed_by"`
	// Exclude: 이 표현이 있으면 이 이벤트가 아니에요 (예: '관세 인하'는 관세 악재가 아님)
	Exclude []string `json:"exclude"`

	m  matcher
	ex matcher
}

type Dict struct {
	Symbols      []*Symbol
	Events       []*Event
	bySymbol     map[string]*Symbol
	bySector     map[string][]*Symbol
	lexNeg       matcher
	lexPos       matcher
	lexIntNeg    matcher
	lexIntPos    matcher
	sourceWeight map[string]float64
	sectorLabel  map[string]string
}

// matcher: 한글은 소문자 부분일치, 영어는 정규식 단어 일치 (대소문자 무시)
type matcher struct {
	ko []string
	en *regexp.Regexp
}

func (m matcher) count(lower, orig string) int {
	n := 0
	for _, k := range m.ko {
		n += strings.Count(lower, k)
	}
	if m.en != nil {
		n += len(m.en.FindAllStringIndex(orig, -1))
	}
	return n
}

func hasHangul(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Hangul, r) {
			return true
		}
	}
	return false
}

// compileEN: "rate hike*"처럼 끝에 *가 있으면 접두어 일치
func compileEN(words []string, caseInsensitive bool) *regexp.Regexp {
	var parts []string
	for _, w := range words {
		prefix := strings.HasSuffix(w, "*")
		w = strings.TrimSuffix(w, "*")
		if w == "" {
			continue
		}
		p := `\b` + regexp.QuoteMeta(w)
		if !prefix {
			p += `\b`
		}
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		return nil
	}
	flags := ""
	if caseInsensitive {
		flags = "(?i)"
	}
	return regexp.MustCompile(flags + "(?:" + strings.Join(parts, "|") + ")")
}

func newMatcher(words []string) matcher {
	var m matcher
	var en []string
	for _, w := range words {
		if hasHangul(w) {
			m.ko = append(m.ko, strings.ToLower(w))
		} else {
			en = append(en, w)
		}
	}
	m.en = compileEN(en, true)
	return m
}

func LoadDict() (*Dict, error) {
	d := &Dict{bySymbol: map[string]*Symbol{}, bySector: map[string][]*Symbol{}}

	cat, err := catalog.Load()
	if err != nil {
		return nil, err
	}
	for _, c := range cat {
		d.Symbols = append(d.Symbols, &Symbol{Symbol: c.Symbol, Name: c.Name, Market: c.Market,
			Sector: c.Sector, Aliases: c.Aliases, Exclude: c.Exclude})
	}
	for _, s := range d.Symbols {
		var en []string
		for _, a := range s.Aliases {
			if hasHangul(a) {
				s.ko = append(s.ko, strings.ToLower(a))
			} else {
				en = append(en, a)
			}
		}
		s.en = compileEN(en, false)
		if _, dup := d.bySymbol[s.Symbol]; dup {
			return nil, fmt.Errorf("종목 중복: %s", s.Symbol)
		}
		d.bySymbol[s.Symbol] = s
		d.bySector[s.Sector] = append(d.bySector[s.Sector], s)
	}

	b, err := dataFS.ReadFile("data/events.json")
	if err != nil {
		return nil, err
	}
	var raw struct {
		Events       []*Event            `json:"events"`
		Lex          map[string][]string `json:"lexicon"`
		SourceWeight map[string]float64  `json:"source_weights"`
		SectorLabel  map[string]string   `json:"sector_labels"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, fmt.Errorf("events.json: %w", err)
	}
	d.Events = raw.Events
	for _, e := range d.Events {
		e.m = newMatcher(e.Keywords)
		e.ex = newMatcher(e.Exclude)
		if _, ok := horizonHours[e.Horizon]; !ok {
			return nil, fmt.Errorf("이벤트 %s의 horizon이 잘못됐어요: %q", e.ID, e.Horizon)
		}
	}
	d.lexNeg = newMatcher(raw.Lex["neg"])
	d.lexPos = newMatcher(raw.Lex["pos"])
	d.lexIntNeg = newMatcher(raw.Lex["intense_neg"])
	d.lexIntPos = newMatcher(raw.Lex["intense_pos"])
	d.sourceWeight = raw.SourceWeight
	d.sectorLabel = raw.SectorLabel
	return d, nil
}

// matchSymbol: 제목/요약에서 종목이 언급됐는지
func (s *Symbol) match(lower, orig string) bool {
	if len(s.Exclude) > 0 {
		for _, x := range s.Exclude {
			lower = strings.ReplaceAll(lower, strings.ToLower(x), " ")
			orig = strings.ReplaceAll(orig, x, " ")
		}
	}
	for _, k := range s.ko {
		if strings.Contains(lower, k) {
			return true
		}
	}
	return s.en != nil && s.en.MatchString(orig)
}

// 영향이 절반으로 줄어드는 시간(시간 단위)
var horizonHours = map[string]float64{"short": 12, "medium": 72, "long": 336}

const defaultHalfLife = 12.0 // 이벤트가 없는 일반 기사는 반나절이면 잊혀요

// HalfLife: 기사에 붙은 이벤트 중 가장 오래가는 것 기준
func (d *Dict) HalfLife(eventIDs []string) float64 {
	hl := defaultHalfLife
	for _, id := range eventIDs {
		for _, e := range d.Events {
			if e.ID == id {
				if h, ok := horizonHours[e.Horizon]; ok && h > hl {
					hl = h
				}
			}
		}
	}
	return hl
}

func (d *Dict) srcWeight(source string) float64 {
	ls := strings.ToLower(source)
	for k, w := range d.sourceWeight {
		if k != "_default" && strings.Contains(ls, k) {
			return w
		}
	}
	if w, ok := d.sourceWeight["_default"]; ok {
		return w
	}
	return 0.85
}

func (d *Dict) label(sector string) string {
	if l, ok := d.sectorLabel[sector]; ok {
		return l
	}
	return sector
}
