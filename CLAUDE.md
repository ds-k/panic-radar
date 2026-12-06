# 패닉레이더 — 작업 가이드

뉴스(국내·해외·코인)를 싹 긁어 주식·코인 종목별 **패닉셀 위험도**를 보여주는 웹 플랫폼.
디자인 기준: 토스증권처럼 깔끔하게 (흰 카드, 큰 숫자, #3182F6, Pretendard, 상승=빨강/하락=파랑).

## 진행 단계
- [x] 1단계 화면 프로토타입 — `web/prototype.html` (샘플 데이터)
- [x] 2단계 뉴스 수집기 — `collector/` (Go, 표준 라이브러리만), 스키마 `supabase/migrations/`
- [x] 3단계 분석 엔진 — `analyzer/` 무료 룰 엔진(기본) + Claude 하이브리드 스위치(ANALYZER_MODE, 기본 꺼짐)
- [x] 4단계 위험도 엔진 — `risk/` 신호등 5종(패닉·공포탐욕·변동성·뉴스과열·추격매수) + 시장(거시·김치프리미엄), 무료 시세, `-backtest`
- [ ] 5단계 Next.js 서비스 — 대시보드·관심종목·알림, Vercel 배포
- [ ] 6단계 운영 — 비용·캐싱·저작권·투자권유 아님 고지

## 인프라
- Supabase 프로젝트 `couple-workout` (ref `yjsqlpovzfiokqzetoqz`)의 **`public` 스키마**를 사용.
  같은 프로젝트의 `workout` 스키마와 `public.workout_*` 함수는 다른 앱(corou) 것이니 건드리지 말 것.
- 테이블: `news`, `collector_runs`, `symbols`, `news_analysis`, `news_links`, `price_daily`, `market_quotes`, `symbol_indicators`, `market_indicators`, `indicator_history`
- 뷰: `news_clusters`, `symbol_news`, `symbol_board` / 함수: `risk_news_features`, `risk_macro_features`
- 종목 목록은 `internal/catalog/symbols.json` 한 곳에서 관리
- 수집 주기: `.github/workflows/collect.yml` (10분), Secrets 필요

## 규칙
- 한 단계씩 끝까지 마무리하고(테스트 통과 + README 갱신) 다음 단계로.
- Go 코드는 외부 패키지 없이 유지. `go vet ./... && go test ./...` 통과 필수.
- 비용 원칙: 지금은 무료로 운영. 유료 API는 반드시 환경변수로만 켜지고, 키가 없으면 무료 경로로 동작해야 함.
- 지표는 참고용 신호이며 매수·매도 권유 문구를 쓰지 않음.
- 뉴스 본문은 저장하지 않음 (제목·300자 요약·원문 링크만).
- 코드 주석과 사용자 대상 문구는 한국어, 친절한 존댓말 톤.
