"use client";

import { useEffect, useState } from "react";

const KEY = "sw:watchlist";

// 관심종목은 로그인 없이 이 브라우저에만 저장해요
export function readWatchlist(): string[] {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? "[]");
    return Array.isArray(v) ? v.filter((x) => typeof x === "string") : [];
  } catch {
    return [];
  }
}

export function writeWatchlist(list: string[]) {
  try {
    localStorage.setItem(KEY, JSON.stringify(list));
  } catch {
    /* 저장이 막힌 브라우저면 조용히 넘어가요 */
  }
}

export default function StarButton({ symbol, name }: { symbol: string; name: string }) {
  const [on, setOn] = useState(false);
  useEffect(() => setOn(readWatchlist().includes(symbol)), [symbol]);
  const toggle = () => {
    const list = readWatchlist().filter((s) => s !== symbol);
    if (!on) list.unshift(symbol);
    writeWatchlist(list);
    setOn(!on);
  };
  return (
    <button className={`star ${on ? "on" : ""}`} onClick={toggle} aria-pressed={on} aria-label={`${name} 관심종목 ${on ? "해제" : "추가"}`}>
      <svg viewBox="0 0 24 24" width={22} height={22} aria-hidden>
        <path
          d="M12 3.5l2.6 5.3 5.9.9-4.3 4.1 1 5.8L12 16.9l-5.2 2.7 1-5.8-4.3-4.1 5.9-.9z"
          fill={on ? "#FFC21A" : "none"}
          stroke={on ? "#FFC21A" : "currentColor"}
          strokeWidth={1.8}
          strokeLinejoin="round"
        />
      </svg>
      {on ? "관심종목" : "관심 추가"}
    </button>
  );
}
