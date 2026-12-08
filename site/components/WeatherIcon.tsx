import type { ReactNode } from "react";
import type { WeatherCode } from "@/lib/types";

// 날씨 그림 (SVG, 서버·클라이언트 어디서든 렌더 가능)
function Sun({ cx, cy, r, color }: { cx: number; cy: number; r: number; color: string }) {
  return (
    <g>
      <circle cx={cx} cy={cy} r={r} fill={color} />
      {Array.from({ length: 8 }, (_, i) => {
        const a = (i * Math.PI) / 4;
        const c = Math.cos(a);
        const s = Math.sin(a);
        return (
          <line
            key={i}
            x1={cx + c * (r + 6)}
            y1={cy + s * (r + 6)}
            x2={cx + c * (r + 12)}
            y2={cy + s * (r + 12)}
            stroke={color}
            strokeWidth={5}
            strokeLinecap="round"
          />
        );
      })}
    </g>
  );
}

function Cloud({ x, y, k, fill }: { x: number; y: number; k: number; fill: string }) {
  return (
    <g transform={`translate(${x} ${y}) scale(${k})`} fill={fill}>
      <circle cx={30} cy={40} r={18} />
      <circle cx={52} cy={30} r={24} />
      <circle cx={74} cy={42} r={16} />
      <rect x={30} y={40} width={44} height={18} />
    </g>
  );
}

function Drops() {
  return (
    <g stroke="#3182F6" strokeWidth={4} strokeLinecap="round">
      {[0, 1, 2, 3].map((i) => (
        <line key={i} x1={36 + i * 14} y1={84 + (i % 2) * 4} x2={31 + i * 14} y2={96 + (i % 2) * 4} />
      ))}
    </g>
  );
}

export default function WeatherIcon({ code, size = 120, label }: { code: WeatherCode; size?: number; label?: string }) {
  let body: ReactNode;
  switch (code) {
    case "sunny":
      body = <Sun cx={60} cy={52} r={22} color="#FFB020" />;
      break;
    case "partly_cloudy":
      body = (
        <>
          <Sun cx={44} cy={38} r={16} color="#FFB020" />
          <Cloud x={18} y={22} k={1} fill="var(--cloud)" />
        </>
      );
      break;
    case "cloudy":
      body = (
        <>
          <Cloud x={4} y={10} k={0.9} fill="var(--cloud2)" />
          <Cloud x={22} y={24} k={1} fill="var(--cloud)" />
        </>
      );
      break;
    case "rain":
      body = (
        <>
          <Cloud x={10} y={14} k={1.05} fill="var(--cloud2)" />
          <Drops />
        </>
      );
      break;
    case "storm":
      body = (
        <>
          <Cloud x={10} y={10} k={1.05} fill="var(--cloud3)" />
          <path d="M64 66 L52 88 H62 L56 106 L76 80 H65 L72 66Z" fill="#FFC21A" />
        </>
      );
      break;
    case "heatwave":
      body = (
        <>
          <Sun cx={60} cy={44} r={22} color="#FF6B3D" />
          <path
            d="M24 96q9-6 18 0t18 0 18 0 18 0"
            fill="none"
            stroke="#FF6B3D"
            strokeWidth={4}
            strokeLinecap="round"
            opacity={0.6}
          />
        </>
      );
      break;
    default:
      body = <Cloud x={22} y={24} k={1} fill="var(--cloud)" />;
  }
  return (
    <svg
      viewBox="0 0 120 112"
      width={size}
      height={(size * 112) / 120}
      role={label ? "img" : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
    >
      {body}
    </svg>
  );
}
