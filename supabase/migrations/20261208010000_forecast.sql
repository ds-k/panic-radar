-- 시계열 예보: 뉴스마다 영향이 이어지는 기간이 달라요
--   short(해킹·장애 등) 반감기 12시간 / medium(실적 등) 3일 / long(금리·규제·관세 등) 14일
-- 같은 뉴스라도 "오늘·이번 주(+3일)·이번 달(+14일)"에 남아 있을 압력을 따로 계산해요.

alter table public.news_analysis add column if not exists half_life_h real not null default 12;
comment on column public.news_analysis.half_life_h is '시장 영향이 절반으로 줄어드는 시간(시간)';

-- 화면·함수가 반감기를 함께 쓰도록 뷰 끝에 컬럼 추가
create or replace view public.symbol_news with (security_invoker = on) as
select
  l.symbol, s.name, s.market, s.sector,
  n.id as news_id, n.title, n.url, n.source, n.region, n.published_at, n.cluster_key,
  a.impact, a.sentiment, a.events, a.engine,
  l.weight, l.direction, l.hop, l.reason,
  round((a.impact * l.weight)::numeric, 1) as contribution,
  a.half_life_h
from public.news_links l
join public.news n           on n.id = l.news_id
join public.news_analysis a  on a.news_id = l.news_id
join public.symbols s        on s.symbol = l.symbol;

-- 종목별 뉴스 압력: 지금 / 3일 뒤 / 14일 뒤
drop function if exists public.risk_news_features(int);
create function public.risk_news_features(p_hours int default 24)
returns table (symbol text, neg real, pos real, neg_week real, pos_week real, neg_month real, pos_month real,
               sentiment real, n_recent int, n_week int, max_coverage int)
language sql stable set search_path = public as $$
  with l as (
    select sn.symbol, sn.impact * sn.weight as w, sn.weight, sn.direction, sn.sentiment, sn.published_at, sn.cluster_key,
           extract(epoch from (now() - sn.published_at)) / 3600.0 as age_h,
           greatest(coalesce(sn.half_life_h, 12), 1) as hl,
           sn.published_at > now() - make_interval(hours => p_hours) as recent
    from symbol_news sn
    where sn.published_at > now() - interval '30 days'
  ),
  d as (
    select l.*,
           exp(-ln(2) * age_h / hl)         as d0,
           exp(-ln(2) * (age_h + 72) / hl)  as d1,
           exp(-ln(2) * (age_h + 336) / hl) as d2
    from l
  ),
  cov as (
    select cluster_key, count(*) as coverage
    from news where published_at > now() - interval '48 hours'
    group by cluster_key
  )
  select d.symbol,
    coalesce(sum(d.w * d.d0) filter (where d.direction < 0), 0)::real,
    coalesce(sum(d.w * d.d0) filter (where d.direction > 0), 0)::real,
    coalesce(sum(d.w * d.d1) filter (where d.direction < 0), 0)::real,
    coalesce(sum(d.w * d.d1) filter (where d.direction > 0), 0)::real,
    coalesce(sum(d.w * d.d2) filter (where d.direction < 0), 0)::real,
    coalesce(sum(d.w * d.d2) filter (where d.direction > 0), 0)::real,
    coalesce(sum(d.sentiment * d.weight * d.d0) / nullif(sum(d.weight * d.d0), 0), 0)::real,
    (count(distinct d.cluster_key) filter (where d.recent))::int,
    (count(distinct d.cluster_key) filter (where d.published_at > now() - interval '7 days'))::int,
    coalesce(max(cov.coverage) filter (where d.recent), 0)::int
  from d left join cov on cov.cluster_key = d.cluster_key
  group by d.symbol;
$$;

-- 지역별 매크로 압력: 지금 / 3일 뒤 / 14일 뒤
drop function if exists public.risk_macro_features(int);
create function public.risk_macro_features(p_hours int default 24)
returns table (region text, pressure real, pressure_week real, pressure_month real, events text[])
language sql stable set search_path = public as $$
  with m as (
    select n.region, a.impact, a.events, n.published_at,
           extract(epoch from (now() - n.published_at)) / 3600.0 as age_h,
           greatest(a.half_life_h, 1) as hl
    from news n join news_analysis a on a.news_id = n.id
    where n.published_at > now() - interval '30 days'
      and a.sentiment < 0
      and a.events && array['rate_hawkish','inflation_hot','recession','market_crash','war','tariff',
                            'fx_shock','depeg','liquidation','crypto_regulation']
  )
  select m.region,
         sum(m.impact * exp(-ln(2) * m.age_h / m.hl))::real,
         sum(m.impact * exp(-ln(2) * (m.age_h + 72) / m.hl))::real,
         sum(m.impact * exp(-ln(2) * (m.age_h + 336) / m.hl))::real,
         array(select distinct e from m m2, unnest(m2.events) e
               where m2.region = m.region
                 and m2.published_at > now() - make_interval(hours => p_hours)
                 and e in ('rate_hawkish','inflation_hot','recession','market_crash','war','tariff',
                           'fx_shock','depeg','liquidation','crypto_regulation'))
  from m group by m.region;
$$;

-- 기간별 예보 (오늘·이번 주·이번 달 날씨)
alter table public.symbol_indicators add column if not exists forecast jsonb not null default '{}';
alter table public.market_indicators add column if not exists forecast jsonb not null default '{}';
comment on column public.symbol_indicators.forecast is '{"items":[{horizon,label,weather,drop_risk}],"note":...}';

-- "시세 흐름이 비슷했던 날"의 과거 결과 (risk -calibrate가 2년 시세로 매주 갱신)
create table if not exists public.risk_calibration (
  market      text not null check (market in ('ALL','KR','US','CRYPTO')),
  horizon     text not null check (horizon in ('week','month')),
  bucket_lo   smallint not null,           -- 시세 기반 하락 점수 구간 (이상)
  bucket_hi   smallint not null,           -- (미만)
  days        smallint not null,           -- 며칠 안에
  threshold   real not null,               -- 몇 % 넘게 빠졌나 (예: -0.05)
  n           int not null,                -- 표본(일)
  hits        int not null,                -- 그중 실제로 빠진 날
  avg_ret     real not null,               -- 기간 뒤 평균 수익률
  updated_at  timestamptz not null default now(),
  primary key (market, horizon, bucket_lo)
);
alter table public.risk_calibration enable row level security;
drop policy if exists "risk_calibration는 누구나 읽기" on public.risk_calibration;
create policy "risk_calibration는 누구나 읽기" on public.risk_calibration for select using (true);

drop view if exists public.symbol_board;
create view public.symbol_board with (security_invoker = on) as
select s.symbol, s.name, s.market, s.sector,
       i.weather, i.forecast, i.drop_risk, i.fear_greed, i.volatility, i.attention, i.overbought,
       i.levels, i.details, i.computed_at
from public.symbols s join public.symbol_indicators i using (symbol);
