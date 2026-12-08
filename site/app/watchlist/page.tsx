import type { Metadata } from "next";
import WatchlistView from "@/components/WatchlistView";

export const metadata: Metadata = { title: "관심종목" };

export default function WatchlistPage() {
  return (
    <section className="card">
      <h1 style={{ fontSize: 20 }}>관심종목</h1>
      <div className="muted">내가 고른 종목의 날씨와 지표를 모아봐요 · 로그인 없이 이 브라우저에만 저장돼요</div>
      <WatchlistView />
    </section>
  );
}
