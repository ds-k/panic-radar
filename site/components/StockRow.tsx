import Link from "next/link";
import type { BoardRow } from "@/lib/types";
import { formatPct, formatPrice, lightOf } from "@/lib/terms";
import WeatherIcon from "./WeatherIcon";
import { Dots } from "./Tiles";

export default function StockRow({ row }: { row: BoardRow }) {
  const p = row.details?.price;
  const l = row.levels?.drop_risk ?? lightOf("drop_risk", row.drop_risk);
  return (
    <Link href={`/s/${encodeURIComponent(row.symbol)}`} className="srow">
      <span className="srow-ico" title={row.weather?.label}>
        <WeatherIcon code={row.weather?.code ?? "cloudy"} size={40} />
      </span>
      <span className="srow-main">
        <span className="sname">{row.name}</span>
        <span className="ssub">
          {p?.price_ok ? (
            <>
              {formatPrice(row.market, p.close)}{" "}
              <span className={p.ret_1d < 0 ? "down" : p.ret_1d > 0 ? "up" : ""}>{formatPct(p.ret_1d)}</span>
            </>
          ) : (
            <span>{row.weather?.label}</span>
          )}
          <Dots scores={row} levels={row.levels} />
        </span>
      </span>
      <span className="srow-right">
        <b className={l.color}>{row.drop_risk}</b>
        <small>하락 위험</small>
      </span>
    </Link>
  );
}
