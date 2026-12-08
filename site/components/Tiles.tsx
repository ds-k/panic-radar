import type { Light, Scores } from "@/lib/types";
import { INDICATORS, lightOf } from "@/lib/terms";

export function Tile({ name, value, light, desc }: { name: string; value: string; light: Light; desc?: string }) {
  return (
    <div className="tile">
      <div className="tile-top">
        <span className={`dot ${light.color}`} aria-hidden />
        {name}
      </div>
      <b>{value}</b>
      <small className={light.color}>{light.label}</small>
      {desc ? <p>{desc}</p> : null}
    </div>
  );
}

export function ScoreTiles({
  scores,
  levels,
  showDesc = false,
}: {
  scores: Scores;
  levels?: Record<string, Light>;
  showDesc?: boolean;
}) {
  return (
    <>
      {INDICATORS.map((it) => (
        <Tile
          key={it.key}
          name={it.name}
          value={String(scores[it.key])}
          light={levels?.[it.key] ?? lightOf(it.key, scores[it.key])}
          desc={showDesc ? it.desc : undefined}
        />
      ))}
    </>
  );
}

// 종목 행에 붙는 작은 점 5개
export function Dots({ scores, levels }: { scores: Scores; levels?: Record<string, Light> }) {
  return (
    <span className="dots" aria-label="지표 5개">
      {INDICATORS.map((it) => {
        const l = levels?.[it.key] ?? lightOf(it.key, scores[it.key]);
        return <i key={it.key} className={l.color} title={`${it.name} ${scores[it.key]} · ${l.label}`} />;
      })}
    </span>
  );
}
