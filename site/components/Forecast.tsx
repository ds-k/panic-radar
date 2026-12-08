import type { ForecastSet, Odds } from "@/lib/types";
import { lightOf } from "@/lib/terms";
import WeatherIcon from "./WeatherIcon";

// 오늘 → 이번 주 → 이번 달 예보 띠 (날씨 앱의 주간 예보처럼)
export function ForecastStrip({ forecast, compact = false }: { forecast?: ForecastSet; compact?: boolean }) {
  const items = forecast?.items ?? [];
  if (items.length === 0) return null;
  return (
    <div className={`fc ${compact ? "fc-compact" : ""}`}>
      <ol className="fc-row" aria-label="기간별 예보">
        {items.map((f, i) => (
          <li key={f.horizon} className="fc-item">
            <span className="fc-when">{f.label}</span>
            <WeatherIcon code={f.weather.code} size={compact ? 36 : 52} label={f.weather.label} />
            <b>{f.weather.label}</b>
            {compact ? null : (
              <small className={lightOf("drop_risk", f.drop_risk).color}>하락 위험 {f.drop_risk}</small>
            )}
            {i < items.length - 1 ? <span className="fc-arrow" aria-hidden>→</span> : null}
          </li>
        ))}
      </ol>
      {forecast?.note && !compact ? <p className="fc-note">{forecast.note}</p> : null}
    </div>
  );
}

// "시세 흐름이 비슷했던 날"의 과거 결과 (표본이 충분할 때만)
export function OddsNote({ odds, sample }: { odds?: Odds[]; sample?: boolean }) {
  if (!odds || odds.length === 0) {
    return (
      <p className="odds odds-empty">
        과거 통계는 2년 시세로 매주 계산해요. 아직 계산 전이라 곧 보여드릴게요.
      </p>
    );
  }
  return (
    <div className="odds">
      <b>비슷한 날, 과거엔 어땠을까요{sample ? " (예시)" : ""}</b>
      <ul>
        {odds.map((o) => (
          <li key={o.horizon}>
            <span className="odds-pct">{o.pct}%</span> {o.text.replace(/^시세 흐름이 비슷했던 날 중 \d+%는 /, "")}
          </li>
        ))}
      </ul>
      <p className="muted">시세 흐름이 오늘과 비슷했던 과거 날들의 실제 결과예요. 미래를 약속하는 숫자는 아니에요.</p>
    </div>
  );
}
