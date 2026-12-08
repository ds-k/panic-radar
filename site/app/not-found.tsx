import Link from "next/link";

export default function NotFound() {
  return (
    <section className="card empty">
      <h1 style={{ fontSize: 20 }}>찾는 종목이 없어요</h1>
      <p className="muted">아직 증시날씨가 지켜보는 종목이 아니거나 주소가 바뀌었을 수 있어요.</p>
      <Link href="/" className="btn">
        오늘의 증시 날씨 보기
      </Link>
    </section>
  );
}
