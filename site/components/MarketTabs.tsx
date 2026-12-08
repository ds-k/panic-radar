"use client";

import { useState } from "react";
import type { MarketKey, MarketRow } from "@/lib/types";
import { EVENT_LABELS, formatMacro, kimchiLight, lightOf, MARKET_NAMES } from "@/lib/terms";
import { ScoreTiles, Tile } from "./Tiles";

const ORDER: MarketKey[] = ["ALL", "KR", "US", "CRYPTO"];

export default function MarketTabs({ markets }: { markets: MarketRow[] }) {
  const [cur, setCur] = useState<MarketKey>("ALL");
  const m = markets.find((x) => x.market === cur) ?? markets[0];
  if (!m) return null;
  const events = (m.details?.macro_events ?? []).map((e) => EVENT_LABELS[e] ?? e);
  const numbers = formatMacro(m.details?.macro_data, m.details?.vix);
  return (
    <>
      <div className="chips" role="tablist">
        {ORDER.filter((k) => markets.some((x) => x.market === k)).map((k) => (
          <button key={k} role="tab" aria-selected={k === cur} aria-pressed={k === cur} onClick={() => setCur(k)}>
            {MARKET_NAMES[k]}
          </button>
        ))}
      </div>
      <div className="tiles">
        <ScoreTiles scores={m} levels={m.levels} showDesc />
        <Tile
          name="매크로 리스크"
          value={String(m.macro)}
          light={m.levels?.macro ?? lightOf("macro", m.macro)}
          desc={[events.join(" · "), numbers].filter(Boolean).join(" / ") || "금리·전쟁·환율 뉴스와 금융 스트레스"}
        />
        {m.kimchi !== null && m.kimchi !== undefined ? (
          <Tile
            name="김치 프리미엄"
            value={(m.kimchi > 0 ? "+" : "") + m.kimchi.toFixed(2) + "%"}
            light={m.levels?.kimchi ?? kimchiLight(m.kimchi)}
            desc="국내 코인 가격의 웃돈"
          />
        ) : null}
      </div>
    </>
  );
}
