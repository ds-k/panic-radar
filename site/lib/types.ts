export type Color = "green" | "yellow" | "red";
export type Light = { color: Color; label: string };

export type WeatherCode = "sunny" | "partly_cloudy" | "cloudy" | "rain" | "storm" | "heatwave";
export type Weather = { code: WeatherCode; label: string; emoji: string; risk: number; summary: string };

export type Scores = {
  drop_risk: number;
  fear_greed: number;
  volatility: number;
  attention: number;
  overbought: number;
};

export type MarketKey = "ALL" | "KR" | "US" | "CRYPTO";

export type MarketRow = Scores & {
  market: MarketKey;
  macro: number;
  kimchi: number | null;
  weather: Weather;
  levels: Record<string, Light>;
  details: { top_drop_risk?: string[]; macro_events?: string[] | null; vix?: number; usdkrw?: number };
  computed_at: string;
};

export type PriceFeat = { price_ok: boolean; close: number; ret_1d: number; ret_5d: number; rsi_14: number };

export type BoardRow = Scores & {
  symbol: string;
  name: string;
  market: "KR" | "US" | "CRYPTO" | "INDEX";
  sector: string;
  weather: Weather;
  levels: Record<string, Light>;
  details: { price?: PriceFeat; reasons?: string[] };
  computed_at: string;
};

export type NewsLink = {
  news_id: number;
  title: string;
  url: string;
  source: string;
  published_at: string;
  impact: number;
  sentiment: number;
  symbol: string;
  name: string;
  reason: string | null;
  hop: number;
  direction: number;
  contribution: number;
};

export type HistoryPoint = Scores & { bucket: string; weather: WeatherCode | null };
