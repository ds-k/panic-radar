-- 패닉레이더 4단계: 위험도 엔진 (신호등 지표)

-- 일봉 시세 (무료 소스에서 받아 최근 150일 보관)
create table if not exists public.price_daily (
  symbol      text not null references public.symbols(symbol) on delete cascade,
  date        date not null,
  open        double precision,
  high        double precision,
  low         double precision,
  close       double precision not null,
  volume      double precision,
  updated_at  timestamptz not null default now(),
  primary key (symbol, date)
);
create index if not exists price_daily_updated_idx on public.price_daily (updated_at desc);

-- 시장 보조 지표: VIX, USDKRW, BTC_USD
create table if not exists public.market_quotes (
  key         text primary key,
  value       double precision not null,
  updated_at  timestamptz not null default now()
);

-- 종목별 현재 신호등 (0~100)
create table if not exists public.symbol_indicators (
  symbol       text primary key references public.symbols(symbol) on delete cascade,
  panic        smallint not null,  -- 패닉셀 위험
  fear_greed   smallint not null,  -- 0 극도의 공포 ~ 100 극도의 탐욕
  volatility   smallint not null,  -- 변동성 경보
  buzz         smallint not null,  -- 뉴스 과열
  fomo         smallint not null,  -- 추격매수 위험
  levels       jsonb not null,     -- {"panic":{"color":"red","label":"위험"}, ...}
  details      jsonb not null,     -- 시세·뉴스 특징, 이유 문장
  computed_at  timestamptz not null
);

-- 시장별 현재 신호등 (+ 거시 리스크, 김치 프리미엄)
create table if not exists public.market_indicators (
  market       text primary key check (market in ('ALL','KR','US','CRYPTO')),
  panic        smallint not null,
  fear_greed   smallint not null,
  volatility   smallint not null,
  buzz         smallint not null,
  fomo         smallint not null,
  macro        smallint not null,
  kimchi       real,               -- %, 코인 시장만
  levels       jsonb not null,
  details      jsonb not null,
  computed_at  timestamptz not null
);

-- 1시간 단위 기록 (추이 차트·뉴스 백테스트용)
create table if not exists public.indicator_history (
  scope       text not null check (scope in ('symbol','market')),
  key         text not null,
  bucket      timestamptz not null,
  panic       smallint, fear_greed smallint, volatility smallint, buzz smallint, fomo smallint,
  macro       smallint, kimchi real,
  primary key (scope, key, bucket)
);

-- 종목별 뉴스 특징: 악재·호재 압력(반감기 6시간), 감성, 사건 수, 보도 쏠림
create or replace function public.risk_news_features(p_hours int default 24)
returns table (symbol text, neg real, pos real, sentiment real, n_recent int, n_week int, max_coverage int)
language sql stable set search_path = public as $$
  with l as (
    select sn.symbol, sn.impact, sn.weight, sn.direction, sn.sentiment, sn.published_at, sn.cluster_key,
           exp(-extract(epoch from (now() - sn.published_at)) / 3600.0 * ln(2) / 6) as decay,
           sn.published_at > now() - make_interval(hours => p_hours) as recent
    from symbol_news sn
    where sn.published_at > now() - interval '7 days'
  ),
  cov as (
    select cluster_key, count(*) as coverage
    from news where published_at > now() - interval '48 hours'
    group by cluster_key
  )
  select l.symbol,
    coalesce(sum(l.impact * l.weight * l.decay) filter (where l.recent and l.direction < 0), 0)::real,
    coalesce(sum(l.impact * l.weight * l.decay) filter (where l.recent and l.direction > 0), 0)::real,
    coalesce(sum(l.sentiment * l.weight * l.decay) filter (where l.recent)
             / nullif(sum(l.weight * l.decay) filter (where l.recent), 0), 0)::real,
    (count(distinct l.cluster_key) filter (where l.recent))::int,
    count(distinct l.cluster_key)::int,
    coalesce(max(cov.coverage) filter (where l.recent), 0)::int
  from l left join cov on cov.cluster_key = l.cluster_key
  group by l.symbol;
$$;

-- 지역별 거시 악재 압력 (금리·전쟁·관세·환율·폭락·디페깅 등)
create or replace function public.risk_macro_features(p_hours int default 24)
returns table (region text, pressure real, events text[])
language sql stable set search_path = public as $$
  with m as (
    select n.region, a.impact, a.sentiment, a.events,
           exp(-extract(epoch from (now() - n.published_at)) / 3600.0 * ln(2) / 6) as decay
    from news n join news_analysis a on a.news_id = n.id
    where n.published_at > now() - make_interval(hours => p_hours)
      and a.sentiment < 0
      and a.events && array['rate_hawkish','inflation_hot','recession','market_crash','war','tariff',
                            'fx_shock','depeg','liquidation','crypto_regulation']
  )
  select m.region,
         sum(m.impact * m.decay)::real,
         array(select distinct e from m m2, unnest(m2.events) e
               where m2.region = m.region
                 and e in ('rate_hawkish','inflation_hot','recession','market_crash','war','tariff',
                           'fx_shock','depeg','liquidation','crypto_regulation'))
  from m group by m.region;
$$;

-- 화면용: 종목 + 신호등을 한 번에
create or replace view public.symbol_board with (security_invoker = on) as
select s.symbol, s.name, s.market, s.sector,
       i.panic, i.fear_greed, i.volatility, i.buzz, i.fomo, i.levels, i.details, i.computed_at
from public.symbols s join public.symbol_indicators i using (symbol);

alter table public.price_daily       enable row level security;
alter table public.market_quotes     enable row level security;
alter table public.symbol_indicators enable row level security;
alter table public.market_indicators enable row level security;
alter table public.indicator_history enable row level security;
do $$
declare t text;
begin
  foreach t in array array['price_daily','market_quotes','symbol_indicators','market_indicators','indicator_history'] loop
    execute format('drop policy if exists "%s는 누구나 읽기" on public.%I', t, t);
    execute format('create policy "%s는 누구나 읽기" on public.%I for select using (true)', t, t);
  end loop;
end $$;
