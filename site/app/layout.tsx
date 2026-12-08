import type { Metadata, Viewport } from "next";
import type { ReactNode } from "react";
import Link from "next/link";
import "./globals.css";

export const metadata: Metadata = {
  title: { default: "증시날씨 — 오늘의 증시 날씨", template: "%s · 증시날씨" },
  description: "국내외 뉴스를 모아 주식·코인 종목별 지표와 오늘의 증시 날씨로 보여드려요.",
};

export const viewport: Viewport = {
  width: "device-width",
  initialScale: 1,
  themeColor: [
    { media: "(prefers-color-scheme: light)", color: "#F2F4F6" },
    { media: "(prefers-color-scheme: dark)", color: "#101013" },
  ],
};

export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="ko">
      <head>
        <link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/pretendard@1.3.9/dist/web/static/pretendard.min.css" />
      </head>
      <body>
        <header className="top">
          <div className="top-in">
            <Link href="/" className="logo">
              <i aria-hidden>
                <svg width="14" height="14" viewBox="0 0 14 14">
                  <circle cx="5" cy="5" r="3" fill="#FFD25A" />
                  <path d="M4 12h6.5a2.5 2.5 0 0 0 0-5 3.5 3.5 0 0 0-6.6 1A2 2 0 0 0 4 12z" fill="#fff" />
                </svg>
              </i>
              증시날씨
            </Link>
            <nav className="nav">
              <Link href="/">오늘</Link>
              <Link href="/#stocks">종목</Link>
              <Link href="/#news">뉴스</Link>
              <Link href="/watchlist">관심종목</Link>
            </nav>
          </div>
        </header>
        <main className="wrap">{children}</main>
        <footer className="foot">
          <p>
            증시날씨의 지표와 날씨는 공개된 뉴스와 시세로 계산한 참고 정보이며, 투자 권유나 매수·매도 추천이 아니에요. 투자
            판단과 책임은 투자자 본인에게 있어요.
          </p>
          <p>뉴스는 제목과 짧은 요약만 보여드리고, 전문은 원문 링크에서 확인하실 수 있어요.</p>
        </footer>
      </body>
    </html>
  );
}
