import type { BoardRow, HistoryPoint, MarketRow, NewsLink } from "./types";
import { SAMPLE_BOARD, SAMPLE_HISTORY, SAMPLE_MARKETS, SAMPLE_NEWS } from "./sample";

// 공개(publishable) 키는 브라우저에 노출돼도 되는 읽기 전용 키예요. 쓰기는 RLS가 막아요.
export const SUPABASE_URL = process.env.NEXT_PUBLIC_SUPABASE_URL ?? "https://yjsqlpovzfiokqzetoqz.supabase.co";
export const SUPABASE_KEY =
  process.env.NEXT_PUBLIC_SUPABASE_PUBLISHABLE_KEY ?? "sb_publishable_oospVnUzRJmLjaBmrrnjMA_xXV9mYeL";

export async function rest<T>(path: string, revalidate = 300): Promise<T | null> {
  try {
    const res = await fetch(`${SUPABASE_URL}/rest/v1/${path}`, {
      headers: { apikey: SUPABASE_KEY },
      next: { revalidate },
    });
    if (!res.ok) return null;
    return (await res.json()) as T;
  } catch {
    return null;
  }
}

export type Dashboard = {
  sample: boolean; // 아직 실제 데이터가 없어서 예시를 보여주는 중
  markets: MarketRow[];
  board: BoardRow[];
  news: NewsLink[];
};

export async function getDashboard(): Promise<Dashboard> {
  const [markets, board, news] = await Promise.all([
    rest<MarketRow[]>("market_indicators?select=*"),
    rest<BoardRow[]>("symbol_board?select=*&order=drop_risk.desc"),
    rest<NewsLink[]>(
      "symbol_news?select=news_id,title,url,source,published_at,impact,sentiment,symbol,name,reason,hop,direction,contribution" +
        "&impact=gte.30&order=published_at.desc&limit=300",
    ),
  ]);
  if (!markets || markets.length === 0) {
    return { sample: true, markets: SAMPLE_MARKETS, board: SAMPLE_BOARD, news: SAMPLE_NEWS };
  }
  return { sample: false, markets, board: board ?? [], news: news ?? [] };
}

export type SymbolPage = {
  sample: boolean;
  row: BoardRow | null;
  news: NewsLink[];
  history: HistoryPoint[];
};

export async function getSymbol(symbol: string): Promise<SymbolPage> {
  const s = encodeURIComponent(symbol);
  const since = new Date(Date.now() - 7 * 24 * 3600 * 1000).toISOString();
  const [rows, news, history] = await Promise.all([
    rest<BoardRow[]>(`symbol_board?select=*&symbol=eq.${s}`),
    rest<NewsLink[]>(
      `symbol_news?select=news_id,title,url,source,published_at,impact,sentiment,symbol,name,reason,hop,direction,contribution` +
        `&symbol=eq.${s}&order=published_at.desc&limit=30`,
    ),
    rest<HistoryPoint[]>(
      `indicator_history?select=bucket,drop_risk,fear_greed,volatility,attention,overbought,weather` +
        `&scope=eq.symbol&key=eq.${s}&bucket=gte.${encodeURIComponent(since)}&order=bucket.asc`,
    ),
  ]);
  if (rows && rows.length > 0) {
    return { sample: false, row: rows[0], news: news ?? [], history: history ?? [] };
  }
  const sample = SAMPLE_BOARD.find((r) => r.symbol === symbol) ?? null;
  return {
    sample: true,
    row: sample,
    news: SAMPLE_NEWS.filter((n) => n.symbol === symbol),
    history: sample ? SAMPLE_HISTORY(sample.drop_risk) : [],
  };
}
