-- 첫 실데이터 보정 (2026-12-13)
--
-- 1) 거시 뉴스 중복 누적 막기
--    금리·관세 기사 10건이 반도체 섹터 전체에 10번 더해지면서 대부분 종목이 '폭풍'이 됐어요.
--    직접 언급(hop 1)은 그대로 더하고, 섹터·시장 파급(hop 2·3)은 "같은 이유"끼리 묶어
--    가장 센 기사 1건 + 나머지의 15%만 더해요. 파급 압력은 spill_* 로 따로 돌려줘요.
-- 2) 뉴스 관심도는 그 종목을 직접 다룬 기사만 세요 (거시 기사 파급은 관심도가 아니에요)
-- 3) 수집을 시작한 지 얼마 안 됐을 때 '평소'를 판단할 수 있도록 history_h(수집 기간)를 돌려줘요
-- 4) 매크로 압력도 같은 사건 종류(금리·관세…)끼리 묶어서 누적을 줄여요
-- 5) 오래된 데이터 정리 함수 (무료 플랜 500MB 안에서 오래 쓰기)

drop function if exists public.risk_news_features(int);
create function public.risk_news_features(p_hours int default 24)
returns table (symbol text,
               neg real, pos real, neg_week real, pos_week real, neg_month real, pos_month real,
               spill_neg real, spill_pos real, spill_neg_week real, spill_pos_week real,
               spill_neg_month real, spill_pos_month real,
               sentiment real, n_recent int, n_week int, max_coverage int, history_h real)
language sql stable set search_path = public as $$
  with l as (
    select sn.symbol, sn.impact * sn.weight as w, sn.weight, sn.direction, sn.sentiment, sn.published_at,
           sn.cluster_key, sn.hop, sn.reason,
           extract(epoch from (now() - sn.published_at)) / 3600.0 as age_h,
           greatest(coalesce(sn.half_life_h, 12), 1) as hl,
           sn.published_at > now() - make_interval(hours => p_hours) as recent
    from symbol_news sn
    where sn.published_at > now() - interval '30 days'
  ),
  d as (
    select l.*,
           l.w * exp(-ln(2) * age_h / hl)         as p0,
           l.w * exp(-ln(2) * (age_h + 72) / hl)  as p1,
           l.w * exp(-ln(2) * (age_h + 336) / hl) as p2
    from l
  ),
  -- 파급: (종목, 이유, 방향)별로 가장 센 1건 + 나머지 15%
  sp as (
    select d.symbol, d.direction,
           max(p0) + 0.15 * (sum(p0) - max(p0)) as s0,
           max(p1) + 0.15 * (sum(p1) - max(p1)) as s1,
           max(p2) + 0.15 * (sum(p2) - max(p2)) as s2
    from d where d.hop >= 2 and d.direction <> 0
    group by d.symbol, d.reason, d.direction
  ),
  spill as (
    select symbol,
      coalesce(sum(s0) filter (where direction < 0), 0) as neg0,
      coalesce(sum(s0) filter (where direction > 0), 0) as pos0,
      coalesce(sum(s1) filter (where direction < 0), 0) as neg1,
      coalesce(sum(s1) filter (where direction > 0), 0) as pos1,
      coalesce(sum(s2) filter (where direction < 0), 0) as neg2,
      coalesce(sum(s2) filter (where direction > 0), 0) as pos2
    from sp group by symbol
  ),
  cov as (
    select cluster_key, count(*) as coverage
    from news where published_at > now() - interval '48 hours'
    group by cluster_key
  ),
  direct as (
    select d.symbol,
      coalesce(sum(d.p0) filter (where d.hop = 1 and d.direction < 0), 0) as neg0,
      coalesce(sum(d.p0) filter (where d.hop = 1 and d.direction > 0), 0) as pos0,
      coalesce(sum(d.p1) filter (where d.hop = 1 and d.direction < 0), 0) as neg1,
      coalesce(sum(d.p1) filter (where d.hop = 1 and d.direction > 0), 0) as pos1,
      coalesce(sum(d.p2) filter (where d.hop = 1 and d.direction < 0), 0) as neg2,
      coalesce(sum(d.p2) filter (where d.hop = 1 and d.direction > 0), 0) as pos2,
      coalesce(sum(d.sentiment * d.weight * exp(-ln(2) * d.age_h / d.hl))
               / nullif(sum(d.weight * exp(-ln(2) * d.age_h / d.hl)), 0), 0) as sent,
      count(distinct d.cluster_key) filter (where d.hop = 1 and d.recent) as n_recent,
      count(distinct d.cluster_key) filter (where d.hop = 1 and d.published_at > now() - interval '7 days') as n_week,
      coalesce(max(cov.coverage) filter (where d.hop = 1 and d.recent), 0) as max_cov
    from d left join cov on cov.cluster_key = d.cluster_key
    group by d.symbol
  ),
  hist as (
    select greatest(extract(epoch from (now() - min(fetched_at))) / 3600.0, 0) as h from news
  )
  select x.symbol,
    x.neg0::real, x.pos0::real, x.neg1::real, x.pos1::real, x.neg2::real, x.pos2::real,
    coalesce(s.neg0, 0)::real, coalesce(s.pos0, 0)::real, coalesce(s.neg1, 0)::real,
    coalesce(s.pos1, 0)::real, coalesce(s.neg2, 0)::real, coalesce(s.pos2, 0)::real,
    x.sent::real, x.n_recent::int, x.n_week::int, x.max_cov::int, (select h from hist)::real
  from direct x left join spill s on s.symbol = x.symbol;
$$;

drop function if exists public.risk_macro_features(int);
create function public.risk_macro_features(p_hours int default 24)
returns table (region text, pressure real, pressure_week real, pressure_month real, events text[])
language sql stable set search_path = public as $$
  with m as (
    select n.region, a.impact, e as event, n.published_at,
           extract(epoch from (now() - n.published_at)) / 3600.0 as age_h,
           greatest(a.half_life_h, 1) as hl
    from news n join news_analysis a on a.news_id = n.id, unnest(a.events) e
    where n.published_at > now() - interval '30 days'
      and a.sentiment < 0
      and e in ('rate_hawkish','inflation_hot','recession','market_crash','war','tariff',
                'fx_shock','depeg','liquidation','crypto_regulation')
  ),
  p as (
    select m.*,
           impact * exp(-ln(2) * age_h / hl)         as p0,
           impact * exp(-ln(2) * (age_h + 72) / hl)  as p1,
           impact * exp(-ln(2) * (age_h + 336) / hl) as p2
    from m
  ),
  -- 같은 사건 종류(금리·관세…)는 가장 센 기사 1건 + 나머지 15%
  t as (
    select region, event,
           max(p0) + 0.15 * (sum(p0) - max(p0)) as t0,
           max(p1) + 0.15 * (sum(p1) - max(p1)) as t1,
           max(p2) + 0.15 * (sum(p2) - max(p2)) as t2,
           bool_or(published_at > now() - make_interval(hours => p_hours)) as recent
    from p group by region, event
  )
  select region, sum(t0)::real, sum(t1)::real, sum(t2)::real,
         coalesce(array_agg(event order by event) filter (where recent), '{}')
  from t group by region;
$$;

-- 오래된 데이터 정리: 뉴스 45일(연결·분석은 함께 지워져요), 지표 기록 120일, 수집 로그 30일,
-- 일봉은 2년 반만 남겨요(백테스트·통계는 2년 시세를 써요). 지운 행 수를 돌려줘요.
create or replace function public.cleanup_old_data()
returns jsonb
language plpgsql security definer set search_path = public as $$
declare a int; b int; c int; d int;
begin
  delete from news where published_at < now() - interval '45 days';
  get diagnostics a = row_count;
  delete from indicator_history where bucket < now() - interval '120 days';
  get diagnostics b = row_count;
  delete from collector_runs where started_at < now() - interval '30 days';
  get diagnostics c = row_count;
  delete from price_daily where date < (now() - interval '30 months')::date;
  get diagnostics d = row_count;
  return jsonb_build_object('news', a, 'indicator_history', b, 'collector_runs', c, 'price_daily', d);
end $$;
revoke all on function public.cleanup_old_data() from public, anon, authenticated;
grant execute on function public.cleanup_old_data() to service_role;
