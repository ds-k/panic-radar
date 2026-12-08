import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { getSymbol } from "@/lib/supa";
import { formatPct, formatPrice, kstTime, lightOf, MARKET_LONG } from "@/lib/terms";
import type { MarketKey } from "@/lib/types";
import WeatherIcon from "@/components/WeatherIcon";
import { ScoreTiles } from "@/components/Tiles";
import Sparkline from "@/components/Sparkline";
import StarButton from "@/components/StarButton";
import { ForecastStrip, OddsNote } from "@/components/Forecast";

export const revalidate = 300;

type Props = { params: Promise<{ symbol: string }> };

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { symbol } = await params;
  const { row } = await getSymbol(decodeURIComponent(symbol));
  return { title: row ? `${row.name} 날씨` : "종목" };
}

const marketName = (m: string) => (m === "INDEX" ? "지수" : MARKET_LONG[m as MarketKey] ?? m);

export default async function SymbolPage({ params }: Props) {
  const { symbol } = await params;
  const { sample, row, news, history } = await getSymbol(decodeURIComponent(symbol));
  if (!row) notFound();
  const p = row.details?.price;
  const reasons = row.details?.reasons ?? [];

  return (
    <>
      {sample ? <p className="sample-note">아직 실제 데이터를 모으는 중이라 예시 데이터로 보여드리고 있어요</p> : null}

      <section className="card">
        <div className="dhead">
          <div>
            <div className="muted">
              {marketName(row.market)} · {row.symbol}
            </div>
            <h1>{row.name}</h1>
            {p?.price_ok ? (
              <div>
                <span className="dprice">{formatPrice(row.market, p.close)}</span>{" "}
                <span className={p.ret_1d < 0 ? "down" : p.ret_1d > 0 ? "up" : ""}>{formatPct(p.ret_1d)}</span>
                <span className="muted"> · 5일 {formatPct(p.ret_5d)}</span>
              </div>
            ) : null}
          </div>
          <StarButton symbol={row.symbol} name={row.name} />
        </div>

        <div className="dwx">
          <WeatherIcon code={row.weather.code} size={84} label={row.weather.label} />
          <div>
            <div className="muted">이 종목의 날씨</div>
            <b>{row.weather.label}</b>
            <div>{row.weather.summary}</div>
          </div>
        </div>

        <ForecastStrip forecast={row.forecast} />
        <OddsNote odds={row.details?.odds} sample={sample} />

        <div className="tiles">
          <ScoreTiles scores={row} levels={row.levels} showDesc />
        </div>

        <div className="why">
          <b>왜 이런 날씨일까요</b>
          <ul>
            {reasons.map((r) => (
              <li key={r}>{r}</li>
            ))}
          </ul>
        </div>
        <p className="muted" style={{ marginTop: 10 }}>
          {kstTime(row.computed_at)} 기준
        </p>
      </section>

      <section className="card">
        <h2>하락 위험 추이</h2>
        <div className="muted">최근 7일 · 점선은 주의(40)·위험(65) 기준선</div>
        <Sparkline values={history.map((h) => h.drop_risk)} label="하락 위험" />
      </section>

      <section className="card">
        <h2>이 뉴스들이 영향을 줬어요</h2>
        <div className="muted">어떤 경로로 이 종목에 이어졌는지 함께 보여드려요</div>
        {news.length === 0 ? <p className="muted pad">최근 연결된 뉴스가 없어요</p> : null}
        {news.map((n) => (
          <article className="nitem" key={n.news_id}>
            <div className="nmeta">
              <span className={`imp ${lightOf("drop_risk", n.contribution).color}`}>기여 {Math.round(n.contribution)}</span>
              <span>{n.source}</span>
              <span>· {kstTime(n.published_at)}</span>
            </div>
            <a className="nt" href={n.url} target="_blank" rel="noreferrer">
              {n.title}
            </a>
            <div className="path">
              <span>{n.reason ?? "관련 뉴스"}</span>
              <span>→</span>
              <span className={n.direction < 0 ? "down" : n.direction > 0 ? "up" : ""}>
                {row.name} {n.direction < 0 ? "악재" : n.direction > 0 ? "호재" : "중립"}
              </span>
            </div>
          </article>
        ))}
      </section>

      <p style={{ textAlign: "center", marginTop: 16 }}>
        <Link href="/" className="muted">
          ← 오늘의 증시 날씨로
        </Link>
      </p>
    </>
  );
}
