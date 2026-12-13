# 증시날씨 — 작업 가이드

뉴스(국내·해외·코인)를 모아 종목과 연결하고, 투자 지표와 **오늘의 증시 날씨**로 보여주는 웹 플랫폼.
(예전 이름: 패닉레이더)
디자인 기준: 토스증권처럼 깔끔하게 (흰 카드, 큰 숫자, #3182F6, Pretendard, 상승=빨강/하락=파랑).

## 진행 단계
- [x] 1단계 화면 프로토타입 — `web/prototype.html` (샘플 데이터)
- [x] 2단계 뉴스 수집기 — `collector/` (Go, 표준 라이브러리만), 스키마 `supabase/migrations/`
- [x] 3단계 분석 엔진 — `analyzer/` 무료 룰 엔진(기본) + Claude 하이브리드 스위치(ANALYZER_MODE, 기본 꺼짐)
- [x] 4단계 지표 엔진 — `risk/` 지표 5종(하락 위험·공포탐욕 지수·변동성·뉴스 관심도·과매수 위험) + 시장(매크로 리스크·김치 프리미엄) + 종합 날씨, 무료 시세, `-backtest`
- [x] 5단계 Next.js 서비스 — `site/` 홈·종목 상세·관심종목, Vercel `stock-weather` 프로젝트(rootDirectory `site`, 무료) → https://stock-weather-ten.vercel.app, 텔레그램 알림(기본 꺼짐)
- [x] 5.5 시계열 예보 — 이벤트별 영향 기간(short 12h·medium 3d·long 14d), 오늘·이번 주·이번 달 날씨, `risk -calibrate`로 "비슷한 날 과거 결과" 통계(주 1회)
- [x] 5.6 데이터 소스 추가 — DART 공시(수집기, 이벤트 dilution·bonus_issue·price_inquiry), 공공데이터 국내 시세 백업, FRED·ECOS 금융 스트레스 → 매크로 리스크 (모두 키 있을 때만)
- [x] 5.7 실데이터 보정 — 직접/파급 뉴스 분리(테마별 상한), 관심도 워밍업, 사전 오탐(`exclude`, `tariff_relief`), 국내 피드 발행 시각 보정
- [ ] 6단계 운영 — 오래된 데이터 정리(`cleanup_old_data`)·캐싱 완료 / 남음: 수집 주기 지연(GitHub 크론), 저작권·투자권유 아님 고지 점검

## 인프라
- Supabase 프로젝트 `couple-workout` (ref `yjsqlpovzfiokqzetoqz`)의 **`public` 스키마**를 사용.
  같은 프로젝트의 `workout` 스키마와 `public.workout_*` 함수는 다른 앱(corou) 것이니 건드리지 말 것.
- 테이블: `news`, `collector_runs`, `symbols`, `news_analysis`, `news_links`, `price_daily`, `market_quotes`, `symbol_indicators`, `market_indicators`, `indicator_history`, `risk_calibration`
- 뷰: `news_clusters`, `symbol_news`, `symbol_board` / 함수: `risk_news_features`, `risk_macro_features`
- 종목 목록은 `internal/catalog/symbols.json` 한 곳에서 관리
- 수집 주기: `.github/workflows/collect.yml` (10분), Secrets 필요
- 웹은 Supabase 공개 키(sb_publishable_)로 읽기 전용 조회. 비밀 키는 절대 site/에 넣지 않음
- 요금: Supabase Free, Vercel Hobby. 유료 플랜·유료 기능을 켜기 전엔 반드시 사용자에게 먼저 물어볼 것

## 이름 규칙
- 날씨는 맨 위 종합 한 줄(맑음·구름 조금·흐림·비·폭풍·폭염)에만 쓰고, 지표 이름은 은유 없이 증시 용어로.
- DB/코드 키: drop_risk(하락 위험), fear_greed(공포·탐욕 지수), volatility(변동성), attention(뉴스 관심도), overbought(과매수 위험), macro(매크로 리스크), kimchi(김치 프리미엄), weather(종합 날씨)

## 규칙
- 한 단계씩 끝까지 마무리하고(테스트 통과 + README 갱신) 다음 단계로.
- Go 코드는 외부 패키지 없이 유지. `go vet ./... && go test ./...` 통과 필수.
- 비용 원칙: 지금은 무료로 운영. 유료 API는 반드시 환경변수로만 켜지고, 키가 없으면 무료 경로로 동작해야 함.
- 지표는 참고용 신호이며 매수·매도 권유 문구를 쓰지 않음.
- 확률은 과거 실제 기록(표본 수와 함께, 30일 미만이면 비표시)으로만 말하고 "~할 것이다" 식 예언은 쓰지 않음.
- 실시간 호가는 표시하지 않음 (증권사 실시간 API 제3자 제공은 제휴 필요). 시세는 지표 재료 + 일 단위 종가·등락률만.
- 뉴스 본문은 저장하지 않음 (제목·300자 요약·원문 링크만).
- 코드 주석과 사용자 대상 문구는 한국어, 친절한 존댓말 톤.
