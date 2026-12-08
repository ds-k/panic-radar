import type { Light, MarketKey, Scores } from "./types";

// 지표 이름은 은유 없이 증시 용어로 (날씨는 맨 위 종합 한 줄에만)
export const INDICATORS: { key: keyof Scores; name: string; desc: string }[] = [
  { key: "drop_risk", name: "하락 위험", desc: "악재 뉴스 압력과 투매 흔적" },
  { key: "fear_greed", name: "공포·탐욕 지수", desc: "0 극도의 공포 ~ 100 극도의 탐욕" },
  { key: "volatility", name: "변동성", desc: "평소(60일) 대비 출렁임" },
  { key: "attention", name: "뉴스 관심도", desc: "평소 대비 기사 수" },
  { key: "overbought", name: "과매수 위험", desc: "RSI·단기 급등·호재 쏠림" },
];

export const MARKET_NAMES: Record<MarketKey, string> = { ALL: "전체", KR: "국내", US: "미국", CRYPTO: "코인" };

export const MARKET_LONG: Record<MarketKey, string> = { ALL: "전체 시장", KR: "국내주식", US: "미국주식", CRYPTO: "코인" };

// DB에 levels가 없을 때를 대비한 같은 기준 (Go risk/indicators.go와 동일)
export function lightOf(key: string, v: number): Light {
  if (key === "fear_greed") {
    if (v < 20) return { color: "red", label: "극도의 공포" };
    if (v < 40) return { color: "yellow", label: "공포" };
    if (v <= 60) return { color: "green", label: "중립" };
    if (v <= 80) return { color: "yellow", label: "탐욕" };
    return { color: "red", label: "극도의 탐욕" };
  }
  const t: Record<string, [number, number, string, string, string]> = {
    drop_risk: [40, 65, "안정", "주의", "위험"],
    volatility: [40, 70, "낮음", "확대", "급등"],
    attention: [40, 70, "평소", "증가", "급증"],
    overbought: [40, 65, "낮음", "주의", "과매수"],
    macro: [40, 65, "낮음", "주의", "높음"],
  };
  const [y, r, g, ym, rm] = t[key] ?? [40, 65, "낮음", "주의", "높음"];
  if (v >= r) return { color: "red", label: rm };
  if (v >= y) return { color: "yellow", label: ym };
  return { color: "green", label: g };
}

export function kimchiLight(p: number): Light {
  if (p >= 6) return { color: "red", label: "국내 과열" };
  if (p >= 3) return { color: "yellow", label: "프리미엄 높음" };
  if (p <= -3) return { color: "red", label: "역프리미엄(국내 공포)" };
  if (p <= -1) return { color: "yellow", label: "역프리미엄" };
  return { color: "green", label: "정상" };
}

export const EVENT_LABELS: Record<string, string> = {
  rate_hawkish: "금리 인하 지연",
  inflation_hot: "물가 재상승",
  recession: "경기 침체 우려",
  market_crash: "증시 급락",
  war: "전쟁·지정학",
  tariff: "관세",
  fx_shock: "환율 급등",
  depeg: "스테이블코인 디페깅",
  liquidation: "대규모 청산",
  crypto_regulation: "가상자산 규제",
};

// 매크로 숫자를 한 줄로: "미 10년물 4.40%(+0.30%p) · 하이일드 3.4%p · 원/달러 5일 +1.2%"
export function formatMacro(md?: Record<string, number>, vix?: number): string {
  if (!md && !vix) return "";
  const p = (v: number, d = 2) => (v > 0 ? "+" : "") + v.toFixed(d);
  const parts: string[] = [];
  if (md?.us10y !== undefined) parts.push(`미 10년물 ${md.us10y.toFixed(2)}%` + (md.us10y_chg5 ? `(${p(md.us10y_chg5)}%p)` : ""));
  if (md?.hy_spread !== undefined) parts.push(`하이일드 ${md.hy_spread.toFixed(1)}%p`);
  if (md?.kr3y !== undefined) parts.push(`국고채 3년 ${md.kr3y.toFixed(2)}%` + (md.kr3y_chg5 ? `(${p(md.kr3y_chg5)}%p)` : ""));
  if (md?.kr_base_rate !== undefined) parts.push(`기준금리 ${md.kr_base_rate.toFixed(2)}%`);
  if (md?.usdkrw_chg5 !== undefined) parts.push(`원/달러 5일 ${p(md.usdkrw_chg5 * 100, 1)}%`);
  if (vix) parts.push(`VIX ${vix.toFixed(1)}`);
  return parts.join(" · ");
}

const kst = new Intl.DateTimeFormat("ko-KR", {
  timeZone: "Asia/Seoul",
  month: "numeric",
  day: "numeric",
  hour: "2-digit",
  minute: "2-digit",
  hour12: false,
});

export function kstTime(iso: string): string {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? "" : kst.format(d);
}

export function formatPrice(market: string, close: number): string {
  if (!close) return "";
  if (market === "US") return "$" + close.toLocaleString("en-US", { maximumFractionDigits: 2 });
  if (market === "INDEX") return close.toLocaleString("ko-KR", { maximumFractionDigits: 2 });
  return Math.round(close).toLocaleString("ko-KR") + "원";
}

export function formatPct(r: number): string {
  const v = Math.round(r * 1000) / 10;
  return (v > 0 ? "+" : "") + v.toFixed(1) + "%";
}
