-- 패닉레이더 3단계: 분석 결과 테이블

-- 종목 사전 (분석기가 시작할 때 analyzer/data/symbols.json으로 동기화)
create table if not exists public.symbols (
  symbol      text primary key,                 -- 005930, NVDA, BTC, KOSPI ...
  name        text not null,
  market      text not null check (market in ('KR','US','CRYPTO','INDEX')),
  sector      text,
  aliases     text[] not null default '{}',
  updated_at  timestamptz not null default now()
);

-- 기사별 분석 결과
create table if not exists public.news_analysis (
  news_id      bigint primary key references public.news(id) on delete cascade,
  sentiment    real not null check (sentiment between -1 and 1),   -- -1 악재 ~ +1 호재
  impact       smallint not null check (impact between 0 and 100), -- 가격 충격 가능성
  events       text[] not null default '{}',                       -- export_controls, hack ...
  engine       text not null check (engine in ('rule','llm')),
  analyzed_at  timestamptz not null default now()
);
create index if not exists news_analysis_impact_idx on public.news_analysis (impact desc);

-- 기사 → 종목 연결 (hop 1=직접 언급, 2=섹터 파급, 3=시장 전체)
create table if not exists public.news_links (
  news_id    bigint not null references public.news(id) on delete cascade,
  symbol     text   not null references public.symbols(symbol) on delete cascade,
  weight     real   not null check (weight between 0 and 1),
  direction  smallint not null check (direction in (-1, 0, 1)),
  hop        smallint not null check (hop in (1, 2, 3)),
  reason     text,
  primary key (news_id, symbol)
);
create index if not exists news_links_symbol_idx on public.news_links (symbol);

-- 화면용: 종목별로 영향을 준 뉴스 (4·5단계에서 그대로 사용)
create or replace view public.symbol_news with (security_invoker = on) as
select
  l.symbol, s.name, s.market, s.sector,
  n.id as news_id, n.title, n.url, n.source, n.region, n.published_at, n.cluster_key,
  a.impact, a.sentiment, a.events, a.engine,
  l.weight, l.direction, l.hop, l.reason,
  round((a.impact * l.weight)::numeric, 1) as contribution
from public.news_links l
join public.news n           on n.id = l.news_id
join public.news_analysis a  on a.news_id = l.news_id
join public.symbols s        on s.symbol = l.symbol;

alter table public.symbols       enable row level security;
alter table public.news_analysis enable row level security;
alter table public.news_links    enable row level security;
drop policy if exists "symbols는 누구나 읽기" on public.symbols;
drop policy if exists "news_analysis는 누구나 읽기" on public.news_analysis;
drop policy if exists "news_links는 누구나 읽기" on public.news_links;
create policy "symbols는 누구나 읽기"       on public.symbols       for select using (true);
create policy "news_analysis는 누구나 읽기" on public.news_analysis for select using (true);
create policy "news_links는 누구나 읽기"    on public.news_links    for select using (true);
