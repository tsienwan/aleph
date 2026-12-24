import { ChevronRight, Dices } from "lucide-react";
import { Link } from "react-router-dom";
import type { Footprints } from "../api";
import { haptic } from "../haptics";
import { t } from "../i18n";
import { today } from "../player";
import { MiniWeek, addDays, dur, streak, sum, weekOf } from "./Footprints";
import { openRandom } from "./RandomPick";

// WeekShelf 是首页上并排的两张小卡片：最近七天看了多久（点进去是足迹），和“随便挑一部”。
// 足迹由首页和别的内容一起读：挂上来再读的话，这张卡总比旁边的晚一拍才有字。
export function WeekShelf({ data, error }: { data: Footprints | null; error: string | null }) {
  const total = data ? weekOf(addDays(new Date(), -6)).reduce((n, d) => n + sum(data.days[today(d)]), 0) : 0;
  const days = data ? streak(data.days) : 0;
  return (
    <section className="home-duo" aria-label={t("足迹")}>
      <Link to="/history" className="card duo-card">
        <span className="duo-text">
          <span>{t("最近 7 天")}</span>
          <strong>{data ? (total > 0 ? dur(total) : t("还没看")) : "\u00a0"}</strong>
          <small>{days > 1 ? t("连着看了 {n} 天", { n: days }) : data || error ? t("看看足迹") : "\u00a0"}</small>
        </span>
        {data && total > 0 && <MiniWeek days={data.days} />}
        <ChevronRight size={18} className="duo-chev" aria-hidden />
      </Link>
      <button
        type="button"
        className="card duo-card"
        aria-haspopup="dialog"
        onClick={() => {
          haptic("tap");
          openRandom();
        }}
      >
        <span className="duo-text">
          <span>{t("不知道看什么？")}</span>
          <strong>{t("随便挑一部")}</strong>
          <small>{t("从没看过的里面抽")}</small>
        </span>
        <Dices size={34} strokeWidth={1.4} className="duo-dice" aria-hidden />
      </button>
    </section>
  );
}
