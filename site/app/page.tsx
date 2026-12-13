import Link from "next/link";
import { getDashboard } from "@/lib/supa";
import { kimchiLight, kstTime, lightOf, MARKET_LONG } from "@/lib/terms";
import type { MarketKey, MarketRow, NewsLink } from "@/lib/types";
import WeatherIcon from "@/components/WeatherIcon";
import MarketTabs from "@/components/MarketTabs";
import StockRow from "@/components/StockRow";
import { ForecastStrip, OddsNote } from "@/components/Forecast";

export const revalidate = 300; // 5분마다 새로 계산된 값을 반영해요

const barColor = { green: "var(--green)", yellow: "var(--amber)", red: "var(--red)" } as const;

export default async function Home() {
  const { sample, markets, board, news } = await getDashboard();
  const all = markets.find((m) => m.market === "ALL") ?? markets[0];
  const sub = (["KR", "US", "CRYPTO"] as MarketKey[])
    .map((k) => markets.find((m) => m.market === k))
    .filter((m): m is MarketRow => Boolean(m));
  const stocks = board.filter((r) => r.market !== "INDEX").slice(0, 10);
  const grouped = groupNews(news).slice(0, 8);

  return (
    <>
      {sample ? <p className="sample-note">아직 실제 데이터를 모으는 중이라 예시 데이터로 보여드리고 있어요</p> : null}

      {all ? (
        <section className="hero">
          <div className="card">
            <h1 style={{ fontSize: 20 }}>오늘의 증시 날씨</h1>
            <div className="muted">{kstTime(all.computed_at)} 기준 · 국내외 뉴스와 시세로 판단했어요</div>
            <div className="wx">
              <div className="wx-art">
                <WeatherIcon code={all.weather.code} size={240} label={all.weather.label} />
              </div>
              <div>
                <b className="wx-label">{all.weather.label}</b>
                <p className="wx-sum">{all.weather.summary}</p>
                <div className="wx-meta">
                  하락 위험 <b>{all.drop_risk}</b> · 공포·탐욕 <b>{all.fear_greed}</b>
                </div>
              </div>
            </div>
            <ForecastStrip forecast={all.forecast} />
            <OddsNote odds={all.details?.odds} sample={sample} />
          </div>
          <div className="card">
            <h2>시장별 날씨</h2>
            {sub.map((m) => {
              const l = m.levels?.drop_risk ?? lightOf("drop_risk", m.drop_risk);
              return (
                <div className="mrow" key={m.market}>
                  <WeatherIcon code={m.weather.code} size={40} label={m.weather.label} />
                  <span>
                    {MARKET_LONG[m.market]}
                    <small>{m.weather.label}</small>
                    {m.kimchi !== null && m.kimchi !== undefined ? (
                      <span className={`pill ${kimchiLight(m.kimchi).color}`}>
                        김프 {(m.kimchi > 0 ? "+" : "") + m.kimchi.toFixed(1)}%
                      </span>
                    ) : null}
                  </span>
                  <div className="bar" aria-hidden>
                    <i style={{ width: `${m.drop_risk}%`, background: barColor[l.color] }} />
                  </div>
                  <b className={l.color} title="하락 위험">
                    {m.drop_risk}
                  </b>
                  {m.forecast?.items?.length ? (
                    <div className="mfc" style={{ gridColumn: "1 / -1" }}>
                      <ForecastStrip forecast={m.forecast} compact />
                    </div>
                  ) : null}
                </div>
              );
            })}
            <p className="muted" style={{ marginTop: 10 }}>
              막대는 하락 위험(0~100)이에요
            </p>
          </div>
        </section>
      ) : null}

      <section className="card" id="indicators">
        <h2>시장 지표</h2>
        <div className="muted">날씨를 만든 지표들이에요 · 🟢 낮음 🟡 주의 🔴 높음</div>
        <MarketTabs markets={markets} />
      </section>

      <section className="card" id="stocks">
        <h2>하락 위험 높은 종목</h2>
        <div className="muted">하락 위험 높은 순 · 눌러서 이유와 관련 뉴스 보기</div>
        <div className="list">
          {stocks.map((r) => (
            <StockRow key={r.symbol} row={r} />
          ))}
        </div>
        {stocks.length === 0 ? <p className="muted pad">아직 계산된 종목이 없어요</p> : null}
      </section>

      <section className="card" id="news">
        <h2>지금 시장을 움직이는 뉴스</h2>
        <div className="muted">영향이 큰 뉴스와 연결된 종목이에요</div>
        {grouped.map((g) => (
          <article className="nitem" key={g.news_id}>
            <div className="nmeta">
              <span className={`imp ${lightOf("drop_risk", g.impact).color}`}>영향도 {g.impact}</span>
              <span>{g.source}</span>
              <span>· {kstTime(g.published_at)}</span>
            </div>
            <a className="nt" href={g.url} target="_blank" rel="noreferrer">
              {g.title}
            </a>
            <div className="tks">
              {g.links.slice(0, 5).map((l) => (
                <Link key={l.symbol} className="tk" href={`/s/${encodeURIComponent(l.symbol)}`} title={l.reason ?? ""}>
                  {l.name}{" "}
                  <span className={l.direction < 0 ? "down" : l.direction > 0 ? "up" : ""}>
                    {l.direction < 0 ? "악재" : l.direction > 0 ? "호재" : "중립"}
                  </span>
                </Link>
              ))}
            </div>
          </article>
        ))}
        {grouped.length === 0 ? <p className="muted pad">아직 영향이 큰 뉴스가 없어요</p> : null}
      </section>
    </>
  );
}

type Group = NewsLink & { links: NewsLink[] };

function groupNews(rows: NewsLink[]): Group[] {
  const m = new Map<number, Group>();
  for (const r of rows) {
    const g = m.get(r.news_id);
    if (g) g.links.push(r);
    else m.set(r.news_id, { ...r, links: [r] });
  }
  const all = [...m.values()].map((g) => ({
    ...g,
    links: [...g.links].sort((a, b) => a.hop - b.hop || b.contribution - a.contribution),
  }));
  // "지금" 움직이는 뉴스라서 최근 24시간 기사를 먼저 보여드려요. 너무 적으면 3일까지 넓혀요
  const recent = (hours: number) => all.filter((g) => Date.now() - Date.parse(g.published_at) <= hours * 3600_000);
  const pick = recent(24).length >= 3 ? recent(24) : recent(72).length > 0 ? recent(72) : all;
  return pick.sort((a, b) => b.impact - a.impact || Date.parse(b.published_at) - Date.parse(a.published_at));
}
