// 아직 DB에 실제 데이터가 없을 때 보여주는 예시 데이터 (화면에 "예시"라고 표시돼요)
import type { BoardRow, HistoryPoint, Light, MarketRow, NewsLink, Weather, WeatherCode } from "./types";
import { kimchiLight, lightOf } from "./terms";

const LABEL: Record<WeatherCode, [string, string]> = {
  sunny: ["맑음", "☀️"],
  partly_cloudy: ["구름 조금", "⛅"],
  cloudy: ["흐림", "☁️"],
  rain: ["비", "🌧️"],
  storm: ["폭풍", "⛈️"],
  heatwave: ["폭염", "🥵"],
};
const wx = (code: WeatherCode, risk: number, summary: string): Weather => ({
  code,
  label: LABEL[code][0],
  emoji: LABEL[code][1],
  risk,
  summary,
});
const NOW = "2026-12-08T06:20:00Z";

function levels(s: Record<string, number>): Record<string, Light> {
  const out: Record<string, Light> = {};
  for (const [k, v] of Object.entries(s)) out[k] = lightOf(k, v);
  return out;
}

function market(
  market: MarketRow["market"],
  s: [number, number, number, number, number],
  macro: number,
  w: Weather,
  kimchi: number | null = null,
): MarketRow {
  const [drop_risk, fear_greed, volatility, attention, overbought] = s;
  const lv = levels({ drop_risk, fear_greed, volatility, attention, overbought, macro });
  if (kimchi !== null) lv.kimchi = kimchiLight(kimchi);
  return {
    market, drop_risk, fear_greed, volatility, attention, overbought, macro, kimchi, weather: w, levels: lv,
    details: { macro_events: ["rate_hawkish", "fx_shock"], vix: 22.4 }, computed_at: NOW,
  };
}

export const SAMPLE_MARKETS: MarketRow[] = [
  market("ALL", [66, 31, 58, 72, 18], 61, wx("rain", 60, "하락 위험이 높아요")),
  market("KR", [62, 34, 49, 64, 15], 68, wx("rain", 58, "매크로 리스크가 높아요")),
  market("US", [71, 28, 61, 70, 22], 58, wx("storm", 71, "하락 위험이 매우 높아요")),
  market("CRYPTO", [78, 17, 83, 81, 12], 52, wx("storm", 79, "변동성이 매우 높아요"), -1.8),
];

function stock(
  symbol: string, name: string, mk: BoardRow["market"], sector: string,
  close: number, r1: number, r5: number,
  s: [number, number, number, number, number], w: Weather, reasons: string[],
): BoardRow {
  const [drop_risk, fear_greed, volatility, attention, overbought] = s;
  return {
    symbol, name, market: mk, sector, drop_risk, fear_greed, volatility, attention, overbought, weather: w,
    levels: levels({ drop_risk, fear_greed, volatility, attention, overbought }),
    details: { price: { price_ok: true, close, ret_1d: r1, ret_5d: r5, rsi_14: 35 }, reasons },
    computed_at: NOW,
  };
}

export const SAMPLE_BOARD: BoardRow[] = [
  stock("000660", "SK하이닉스", "KR", "semis", 178400, -0.032, -0.098, [84, 22, 71, 78, 8], wx("storm", 74, "하락 위험이 매우 높아요"),
    ["최근 24시간 악재 뉴스 압력이 높아요 (152)", "5일간 -9.8% 빠졌어요", "거래량이 평소의 3.1배예요"]),
  stock("ETH", "이더리움", "CRYPTO", "crypto", 4920000, -0.051, -0.12, [81, 14, 88, 85, 5], wx("storm", 77, "변동성이 매우 높아요"),
    ["오늘 -5.1% 하락했어요", "변동성이 평소의 2.6배예요", "평소보다 관련 기사가 확 늘었어요"]),
  stock("TSLA", "테슬라", "US", "ev", 312.4, -0.028, -0.084, [79, 25, 66, 61, 10], wx("storm", 70, "하락 위험이 매우 높아요"),
    ["최근 24시간 악재 뉴스 압력이 높아요 (118)", "5일간 -8.4% 빠졌어요"]),
  stock("005930", "삼성전자", "KR", "semis", 58900, -0.019, -0.051, [74, 30, 52, 58, 9], wx("rain", 63, "하락 위험이 매우 높아요"),
    ["최근 24시간 악재 뉴스 압력이 높아요 (96)", "외국인 매도와 같은 섹터 파급이 겹쳤어요"]),
  stock("NVDA", "엔비디아", "US", "semis", 171.2, -0.021, -0.043, [72, 33, 48, 44, 26], wx("rain", 58, "하락 위험이 매우 높아요"),
    ["금리 뉴스로 성장주 전반이 눌리고 있어요"]),
  stock("SOL", "솔라나", "CRYPTO", "crypto", 268000, -0.044, -0.09, [70, 19, 79, 52, 7], wx("rain", 66, "하락 위험이 매우 높아요"),
    ["변동성이 평소의 2.2배예요", "거래소 보안 이슈의 2차 영향권이에요"]),
  stock("BTC", "비트코인", "CRYPTO", "crypto", 138200000, -0.023, -0.061, [66, 24, 62, 73, 11], wx("rain", 59, "뉴스 관심도가 매우 높아요"),
    ["평소보다 관련 기사가 확 늘었어요", "RSI 29로 과매도 구간이에요"]),
  stock("373220", "LG에너지솔루션", "KR", "battery", 362000, -0.026, -0.04, [63, 36, 41, 38, 12], wx("cloudy", 52, "하락 위험이 높아요"),
    ["보조금 축소 → 2차전지 섹터 파급이에요"]),
  stock("QQQ", "나스닥100", "INDEX", "index_us", 498.1, -0.014, -0.022, [58, 35, 44, 30, 19], wx("cloudy", 48, "하락 위험이 높아요"),
    ["금리·유가 같은 매크로 뉴스에 반응하고 있어요"]),
  stock("035420", "NAVER", "KR", "internet", 201500, -0.008, 0.01, [41, 48, 22, 18, 31], wx("partly_cloudy", 31, "하락 위험이 높아요"),
    ["눈에 띄는 위험 신호는 없어요"]),
];

let id = 0;
function news(
  title: string, source: string, minsAgo: number, impact: number, sentiment: number,
  links: [string, string, number, number, string][],
): NewsLink[] {
  id++;
  const published_at = new Date(Date.parse(NOW) - minsAgo * 60000).toISOString();
  return links.map(([symbol, name, weight, hop, reason]) => ({
    news_id: id, title, url: "#", source, published_at, impact, sentiment, symbol, name, reason, hop,
    direction: sentiment < -0.15 ? -1 : sentiment > 0.15 ? 1 : 0, contribution: Math.round(impact * weight * 10) / 10,
  }));
}

export const SAMPLE_NEWS: NewsLink[] = [
  ...news("연준 위원 \"금리 인하 서두를 이유 없다\" 매파 발언", "Reuters", 12, 86, -0.62, [
    ["QQQ", "나스닥100", 0.6, 3, "금리 인하 지연·매파 → 시장 전체"],
    ["NVDA", "엔비디아", 0.3, 2, "금리 인하 지연·매파 → 반도체 섹터"],
    ["BTC", "비트코인", 0.6, 3, "금리 인하 지연·매파 → 시장 전체"],
  ]),
  ...news("SK하이닉스, 美 반도체 수출규제 강화 소식에 주가 급락", "연합뉴스", 34, 95, -0.58, [
    ["000660", "SK하이닉스", 1, 1, "제목에 직접 언급"],
    ["005930", "삼성전자", 0.5, 2, "수출 규제 → 반도체 섹터"],
    ["NVDA", "엔비디아", 0.5, 2, "수출 규제 → 반도체 섹터"],
  ]),
  ...news("대형 거래소 해킹 의심 출금 감지, 입출금 일시 중단", "CoinDesk", 61, 90, -0.7, [
    ["ETH", "이더리움", 0.9, 1, "출처가 지정한 관련 종목"],
    ["SOL", "솔라나", 0.3, 2, "해킹·보안사고 → 가상자산 섹터"],
    ["BTC", "비트코인", 0.3, 2, "해킹·보안사고 → 가상자산 섹터"],
  ]),
  ...news("테슬라, 美 전기차 보조금 축소 법안에 하락", "Bloomberg", 120, 60, -0.51, [
    ["TSLA", "테슬라", 1, 1, "제목에 직접 언급"],
    ["373220", "LG에너지솔루션", 0.35, 2, "보조금·세제혜택 축소 → 2차전지 섹터"],
  ]),
  ...news("원·달러 환율 1,450원 돌파, 외국인 순매도 확대", "한국경제", 180, 55, -0.36, [
    ["005930", "삼성전자", 0.52, 3, "환율 급등·외국인 이탈 → 시장 전체"],
    ["035420", "NAVER", 0.25, 3, "환율 급등·외국인 이탈 → 시장 전체"],
  ]),
];

export function SAMPLE_HISTORY(end: number): HistoryPoint[] {
  const pts: HistoryPoint[] = [];
  for (let i = 27; i >= 0; i--) {
    const v = Math.max(5, Math.min(95, Math.round(end - i * 0.9 + Math.sin(i) * 6)));
    pts.push({
      bucket: new Date(Date.parse(NOW) - i * 6 * 3600 * 1000).toISOString(),
      drop_risk: v, fear_greed: 100 - v, volatility: v - 10, attention: v - 5, overbought: 100 - v - 40, weather: null,
    });
  }
  return pts;
}
