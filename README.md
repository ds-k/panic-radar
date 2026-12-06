# 패닉레이더 📡

전 세계·국내 뉴스를 싹 긁어서, 주식·코인 종목별 **패닉셀 위험도**를 보여주는 플랫폼.

```
web/prototype.html                   1단계: 토스증권 스타일 화면 프로토타입
collector/                           2단계: Go 뉴스 수집기 (외부 패키지 0개)
supabase/migrations/                 DB 스키마
.github/workflows/collect.yml        10분마다 자동 수집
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

## 참고

- 피드 주소는 언론사 사정으로 바뀔 수 있어요. 실행 로그의 `✗` 줄을 보고 sources.json에서 정리하면 돼요.
- EUC-KR 피드는 지원하지 않아요(표준 라이브러리만 쓰기 위해). 해당 피드는 로그에 이유가 찍혀요.
- 뉴스 저작권: 제목·짧은 요약·원문 링크만 저장하고, 화면에서도 원문으로 연결해요.
