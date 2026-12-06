# 패닉레이더 📡

전 세계·국내 뉴스를 싹 긁어서, 주식·코인 종목별 **패닉셀 위험도**를 보여주는 플랫폼.

```
web/prototype.html                   1단계: 토스증권 스타일 화면 프로토타입
collector/                           2단계: Go 뉴스 수집기 (외부 패키지 0개)
analyzer/                            3단계: 뉴스 분석기 (무료 룰 엔진 + 유료 AI 스위치)
risk/                                4단계: 위험도 엔진 (신호등 지표, 무료 시세)
internal/catalog/                    종목 목록 (분석기·위험도 엔진 공용)
internal/supa/                       Supabase REST 클라이언트
supabase/migrations/                 DB 스키마
.github/workflows/collect.yml        10분마다 수집 → 분석 → 신호등 계산
```

## 수집기 빠른 시작

```bash
go test ./collector/          # 테스트
go run ./collector -dry       # DB 없이 수집 결과를 JSON으로 출력 (키 없이도 RSS·구글뉴스·GDELT는 동작)
cp .env.example .env          # 키 채우고
go run ./collector -once      # Supabase에 저장
go run ./collector -every 5m  # 상주 모드
```

## 소스 (collector/sources.json 에서 추가·삭제)

| 종류 | 범위 | 키 |
|---|---|---|
| RSS | 연합·한경·매경·CNBC·MarketWatch·Yahoo·Investing·Fed·SEC·CoinDesk 등 15개 | 없음 |
| 구글 뉴스 검색 RSS | 키워드 9개 × 최근 1시간 (Reuters 등 RSS 없는 매체까지 커버) | 없음 |
| GDELT | 전 세계 매체 영문 기사, 30분 창 (5초당 1회 제한 자동 준수) | 없음 |
| 네이버 뉴스 검색 | 국내 언론사 거의 전부, 키워드 10개 | 필요 (일 25,000회 무료) |
| CryptoPanic | 코인 뉴스 + 관련 티커 | 필요 |

## 동작 방식

1. 모든 소스를 동시에 수집 (실패한 소스는 재시도 후 건너뛰고 로그·`collector_runs`에 기록)
2. 제목·요약 정리 (HTML 제거, 요약은 300자까지만 — 본문은 저장하지 않음)
3. URL 정규화(utm·www·m. 제거) → sha1 → **같은 URL은 버림**
4. 제목 글자 3-gram simhash → **거의 같은 제목은 같은 `cluster_key`로 묶음**
   → `news_clusters` 뷰에서 "한 사건을 몇 개 매체가 보도했나" = 확산 신호
5. Supabase에 일괄 저장 (`url_hash` 충돌은 무시)

## 분석기 (3단계)

```bash
go run ./collector -dry > news.jsonl     # 키 없이 뉴스 받아서
go run ./analyzer -in news.jsonl         # DB 없이 분석 결과 확인
go run ./analyzer -once                  # DB의 미분석 뉴스를 분석해 저장
```

**지금은 비용 0원**인 룰 엔진이 기본이에요.

1. 이벤트 사전(`analyzer/data/events.json`, 31종): 수출규제·금리 매파·해킹·디페깅·파산 등. 각 이벤트에 악재/호재 정도, 심각도, 영향 섹터를 적어둠
2. 종목 사전(`internal/catalog/symbols.json`, 65개): 국내·미국 주요 종목, 코인, 지수. 한글은 부분일치, 영어는 단어 단위(대소문자 구분)라 "메타버스"가 META로 잡히지 않음
3. 점수: 감성(-1~1) = 이벤트 극성 + 어휘 점수, 영향도(0~100) = 가장 심각한 이벤트 + 강한 표현(급락·plunge) × 출처 신뢰도
4. 연결: 직접 언급(hop 1) → 같은 섹터 파급(hop 2) → 거시 이벤트면 시장 지수(hop 3)

결과는 `news_analysis`, `news_links`에 쌓이고, 화면은 `symbol_news` 뷰 하나로 읽으면 돼요.

**나중에 유료 AI 켜기**: `.env`에 `ANALYZER_MODE=hybrid`와 `ANTHROPIC_API_KEY`만 넣으면 돼요. 룰로 전부 돌린 뒤 영향도 50 이상만 Claude로 다시 분석하고, 실행당 30건 한도가 걸려 있어요. 키가 없으면 자동으로 무료 엔진으로 돌아가요.

종목·이벤트는 JSON만 고치면 되고, `go test ./...`로 오탐이 없는지 확인할 수 있어요.

## 위험도 엔진 (4단계) 🚦

```bash
go run ./risk -dry        # DB 없이 지금 시세만으로 신호등 보기
go run ./risk -once       # 시세 + 뉴스 점수 → DB 저장
go run ./risk -backtest   # 최근 2년 시세로 패닉 점수 검증
```

### 종목 신호등 5개 (0~100)

| 지표 | 무엇을 보나 | 🟡 | 🔴 |
|---|---|---|---|
| 패닉셀 위험 | 악재 뉴스 압력 55% + 투매 흔적(급락·고점 대비 하락·변동성·하락 거래량) 45% | 40 | 65 |
| 공포·탐욕 | 뉴스 감성, 호재−악재, 5일 모멘텀, RSI, 변동성의 평균 | 20~40 / 60~80 | 20 미만 / 80 초과 |
| 변동성 경보 | 최근 5일 변동성 ÷ 평소(60일), 오늘 움직임이 평소의 몇 배인지 | 40 | 70 |
| 뉴스 과열 | 24시간 사건 수 ÷ 평소 하루 평균 + 한 사건에 몰린 보도량 | 40 | 70 |
| 추격매수 위험 | RSI 과매수 + 5일 급등 + 호재 쏠림 + 상승 거래량 | 40 | 65 |

### 시장 신호등 (전체·국내·미국·코인)

위 5개를 시장별로 모은 값에 두 가지가 더해져요.

- **거시 리스크**: 금리·전쟁·관세·환율·폭락·디페깅 뉴스 압력. 미국·전체 시장은 VIX도 40% 반영
- **김치 프리미엄** (코인): 업비트 BTC ÷ (코인베이스 BTC × 환율). 6% 이상이면 국내 과열, −3% 이하면 국내 공포

시세는 Yahoo(주식·지수·VIX·환율), Upbit(코인), Coinbase(BTC 달러) 무료 API를 쓰고, 30분에 한 번만 새로 받아요.
결과는 `symbol_indicators`·`market_indicators`(현재), `indicator_history`(1시간 단위 추이)에 쌓이고, 화면은 `symbol_board` 뷰로 읽으면 돼요.

> 투자 판단을 돕는 참고 지표이며, 매수·매도 권유가 아니에요.

## 참고

- 피드 주소는 언론사 사정으로 바뀔 수 있어요. 실행 로그의 `✗` 줄을 보고 sources.json에서 정리하면 돼요.
- EUC-KR 피드는 지원하지 않아요(표준 라이브러리만 쓰기 위해). 해당 피드는 로그에 이유가 찍혀요.
- 뉴스 저작권: 제목·짧은 요약·원문 링크만 저장하고, 화면에서도 원문으로 연결해요.
