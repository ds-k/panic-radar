-- 패닉레이더 2단계: 뉴스 수집 테이블

create table if not exists public.news (
  id            bigint generated always as identity primary key,
  url           text        not null,
  url_hash      text        not null unique,          -- 정규화 URL의 sha1 (중복 방지 키)
  title         text        not null,
  summary       text,                                  -- 300자 이내 요약만 (본문 저장 X)
  source        text        not null,
  source_type   text        not null check (source_type in ('rss','google_news','gdelt','naver','cryptopanic')),
  lang          text,
  region        text        not null default '해외' check (region in ('국내','해외','코인')),
  tickers       text[]      not null default '{}',     -- 소스가 알려준 티커 (3단계 AI가 보강)
  simhash       bigint      not null,                  -- 제목 지문
  cluster_key   text        not null,                  -- 같은 사건끼리 같은 값
  published_at  timestamptz not null,
  fetched_at    timestamptz not null default now(),
  analyzed_at   timestamptz                            -- 3단계 AI 분석이 끝나면 채움
);

create index if not exists news_published_idx  on public.news (published_at desc);
create index if not exists news_cluster_idx    on public.news (cluster_key);
create index if not exists news_unanalyzed_idx on public.news (published_at) where analyzed_at is null;
create index if not exists news_tickers_idx    on public.news using gin (tickers);

-- 같은 사건을 몇 개 매체가 보도했는지 = 확산 속도 (위험도 핵심 신호)
create or replace view public.news_clusters with (security_invoker = on) as
select
  cluster_key,
  count(*)                                        as coverage,
  count(distinct source)                          as source_count,
  min(published_at)                               as first_seen,
  max(published_at)                               as last_seen,
  (array_agg(title order by published_at))[1]     as headline,
  array_agg(distinct region)                      as regions
from public.news
where published_at > now() - interval '48 hours'
group by cluster_key;

-- 수집기 실행 기록 (어떤 소스가 자주 죽는지 확인용)
create table if not exists public.collector_runs (
  id              bigint generated always as identity primary key,
  started_at      timestamptz not null,
  duration_ms     bigint,
  sources_ok      int,
  sources_failed  int,
  fetched         int,
  fresh           int,
  inserted        int,
  errors          jsonb
);

-- 보안: 읽기는 누구나(웹 화면용), 쓰기는 service_role(수집기)만
alter table public.news           enable row level security;
alter table public.collector_runs enable row level security;
drop policy if exists "news는 누구나 읽기" on public.news;
create policy "news는 누구나 읽기" on public.news for select using (true);

-- (선택) pg_cron 확장을 켰다면: 30일 지난 뉴스 매일 정리
-- select cron.schedule('purge-old-news', '0 4 * * *',
--   $$delete from public.news where published_at < now() - interval '30 days'$$);
