// 지표 추이 (값 0~100). viewBox를 늘려 쓰지 않고 점 좌표만 계산해요
export default function Sparkline({ values, color = "var(--red)", label }: { values: number[]; color?: string; label: string }) {
  if (values.length < 2) return <p className="muted">추이를 그리기엔 아직 기록이 부족해요</p>;
  const W = 600;
  const H = 120;
  const pad = 8;
  const x = (i: number) => pad + (i * (W - 2 * pad)) / (values.length - 1);
  const y = (v: number) => H - pad - (Math.max(0, Math.min(100, v)) / 100) * (H - 2 * pad);
  const d = values.map((v, i) => `${i ? "L" : "M"}${x(i).toFixed(1)} ${y(v).toFixed(1)}`).join(" ");
  const last = values[values.length - 1];
  return (
    <svg className="spark" viewBox={`0 0 ${W} ${H}`} role="img" aria-label={`${label} 추이, 최근 값 ${last}`}>
      <line x1={pad} x2={W - pad} y1={y(65)} y2={y(65)} stroke="var(--red)" strokeDasharray="4 6" opacity={0.35} />
      <line x1={pad} x2={W - pad} y1={y(40)} y2={y(40)} stroke="var(--amber)" strokeDasharray="4 6" opacity={0.35} />
      <path d={`${d} L${x(values.length - 1)} ${H - pad} L${x(0)} ${H - pad}Z`} fill={color} opacity={0.08} />
      <path d={d} fill="none" stroke={color} strokeWidth={3} strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
      <circle cx={x(values.length - 1)} cy={y(last)} r={6} fill={color} stroke="var(--card)" strokeWidth={2} />
    </svg>
  );
}
