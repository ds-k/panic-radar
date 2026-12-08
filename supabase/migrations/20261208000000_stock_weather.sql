-- 증시날씨 리브랜딩: 지표 이름을 증시 용어로 + 종합 날씨 추가
--   panic → drop_risk(하락 위험), buzz → attention(뉴스 관심도), fomo → overbought(과매수 위험)

drop view if exists public.symbol_board;

alter table public.symbol_indicators rename column panic to drop_risk;
alter table public.symbol_indicators rename column buzz  to attention;
alter table public.symbol_indicators rename column fomo  to overbought;
alter table public.symbol_indicators add column if not exists weather jsonb not null default '{}';

alter table public.market_indicators rename column panic to drop_risk;
alter table public.market_indicators rename column buzz  to attention;
alter table public.market_indicators rename column fomo  to overbought;
alter table public.market_indicators add column if not exists weather jsonb not null default '{}';

alter table public.indicator_history rename column panic to drop_risk;
alter table public.indicator_history rename column buzz  to attention;
alter table public.indicator_history rename column fomo  to overbought;
alter table public.indicator_history add column if not exists weather text; -- sunny | partly_cloudy | cloudy | rain | storm | heatwave

comment on column public.symbol_indicators.drop_risk  is '하락 위험 0~100';
comment on column public.symbol_indicators.fear_greed is '공포·탐욕 지수 0(극도의 공포)~100(극도의 탐욕)';
comment on column public.symbol_indicators.volatility is '변동성 0~100';
comment on column public.symbol_indicators.attention  is '뉴스 관심도 0~100';
comment on column public.symbol_indicators.overbought is '과매수 위험 0~100';
comment on column public.symbol_indicators.weather    is '종합 날씨 {code,label,emoji,risk,summary}';
comment on column public.market_indicators.macro      is '매크로 리스크 0~100';
comment on column public.market_indicators.kimchi     is '김치 프리미엄 %';

create view public.symbol_board with (security_invoker = on) as
select s.symbol, s.name, s.market, s.sector,
       i.weather, i.drop_risk, i.fear_greed, i.volatility, i.attention, i.overbought,
       i.levels, i.details, i.computed_at
from public.symbols s join public.symbol_indicators i using (symbol);
