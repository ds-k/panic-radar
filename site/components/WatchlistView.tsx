"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import type { BoardRow } from "@/lib/types";
import { SUPABASE_KEY, SUPABASE_URL } from "@/lib/supa";
import { SAMPLE_BOARD } from "@/lib/sample";
import { readWatchlist, writeWatchlist } from "./StarButton";
import StockRow from "./StockRow";

type State = { status: "loading" } | { status: "ready"; rows: BoardRow[]; sample: boolean };

export default function WatchlistView() {
  const [list, setList] = useState<string[] | null>(null);
  const [state, setState] = useState<State>({ status: "loading" });

  useEffect(() => setList(readWatchlist()), []);

  useEffect(() => {
    if (list === null) return;
    if (list.length === 0) {
      setState({ status: "ready", rows: [], sample: false });
      return;
    }
    const inList = list.map((s) => `"${s.replace(/"/g, "")}"`).join(",");
    fetch(`${SUPABASE_URL}/rest/v1/symbol_board?select=*&symbol=in.(${encodeURIComponent(inList)})`, {
      headers: { apikey: SUPABASE_KEY },
    })
      .then((r) => (r.ok ? r.json() : []))
      .then((rows: BoardRow[]) => {
        if (rows.length > 0) {
          setState({ status: "ready", rows: sortBy(rows, list), sample: false });
        } else {
          setState({ status: "ready", rows: sortBy(SAMPLE_BOARD.filter((r) => list.includes(r.symbol)), list), sample: true });
        }
      })
      .catch(() => setState({ status: "ready", rows: [], sample: false }));
  }, [list]);

  const remove = (sym: string) => {
    const next = (list ?? []).filter((s) => s !== sym);
    writeWatchlist(next);
    setList(next);
  };

  if (state.status === "loading") return <p className="muted pad">관심종목을 불러오는 중이에요…</p>;
  if (state.rows.length === 0) {
    return (
      <div className="empty">
        <p>아직 관심종목이 없어요.</p>
        <p className="muted">종목 화면에서 ☆ 관심 추가를 누르면 여기에 모여요. 이 브라우저에만 저장돼요.</p>
        <Link href="/" className="btn">
          종목 둘러보기
        </Link>
      </div>
    );
  }
  return (
    <>
      {state.sample ? <p className="sample-note">실제 데이터가 쌓이기 전이라 예시 값으로 보여드려요</p> : null}
      <div className="list">
        {state.rows.map((r) => (
          <div key={r.symbol} className="wrow">
            <StockRow row={r} />
            <button className="ghost" onClick={() => remove(r.symbol)} aria-label={`${r.name} 관심종목 해제`}>
              해제
            </button>
          </div>
        ))}
      </div>
    </>
  );
}

function sortBy(rows: BoardRow[], order: string[]) {
  return [...rows].sort((a, b) => order.indexOf(a.symbol) - order.indexOf(b.symbol));
}
