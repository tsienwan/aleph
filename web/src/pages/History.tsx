import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { ChevronLeft, ChevronRight, Ellipsis, EyeOff, Footprints as FootIcon, Info, MoreHorizontal, Pause, Play, Trash2 } from "lucide-react";
import { send, useGet } from "../api";
import type { Footprints } from "../api";
import { Act, Acts } from "../components/Acts";
import { PageBack } from "../components/Back";
import { Cover, detailPath } from "../components/Cover";
import { Heat, Week, addDays, dur, kindName, monday, shortDay, streak, sum, weekTotal } from "../components/Footprints";
import { Loading } from "../components/Loading";
import { Sheet, ask, toast } from "../components/Sheet";
import { Empty, Section, Segments } from "../components/ui";
import { haptic } from "../haptics";
import { ago, t } from "../i18n";
import { today } from "../player";

type Work = Footprints["works"][number];

// History 是足迹：这一周每天看了多久、最近半年哪些天看过、看过和看完了哪些。只在自己的 Aleph 里记，可以停、可以清空。
export default function History() {
  const [saved, setSaved] = useState<Footprints | null>(null);
  const { data: loaded, error } = useGet<Footprints>("/history");
  const data = saved ?? loaded;
  const [back, setBack] = useState(0); // 往前翻了几周
  const [tab, setTab] = useState<"all" | "done">("all");
  const [menu, setMenu] = useState(false);
  const [more, setMore] = useState<Work | null>(null);
  const navigate = useNavigate();

  const run = async (body: Record<string, string>, note: string) => {
    setMenu(false);
    setMore(null);
    try {
      setSaved(await send<Footprints>("POST", "/history", body));
      haptic("done");
      toast.ok(note);
    } catch (e) {
      toast.error((e as Error).message);
    }
  };

  if (!data)
    return error ? (
      <div className="page">
        <PageBack />
        <p className="form-error" role="alert">
          {error}
        </p>
      </div>
    ) : (
      <Loading />
    );

  const start = addDays(monday(new Date()), -7 * back);
  const week = weekTotal(data.days, start);
  const before = weekTotal(data.days, addDays(start, -7));
  const all = Object.values(data.days).reduce((n, d) => n + sum(d), 0);
  const run7 = streak(data.days);
  const empty = all === 0 && data.works.length === 0;
  const works = tab === "done" ? data.works.filter((x) => x.done).sort((a, b) => b.done! - a.done!) : data.works;
  const older = Object.keys(data.days).some((d) => d < today(start));
  const range = `${shortDay(start)} – ${shortDay(addDays(start, 6))}`;

  return (
    <div className="page page-history">
      <PageBack />
      <header className="page-head">
        <h1>
          {t("足迹")}
          {data.paused && <span className="tag fp-paused">{t("暂停了，新看的不会记")}</span>}
        </h1>
        <button type="button" className="icon-btn" aria-label={t("更多")} title={t("更多")} aria-haspopup="dialog" onClick={() => setMenu(true)}>
          <Ellipsis size={20} aria-hidden />
        </button>
      </header>
      {empty ? (
        <Empty icon={FootIcon} title={t("还没有足迹")} hint={t("在 Aleph 里看视频、漫画和小说，每天看了多久、看完了哪些就会记在这里。只存在你自己的 Aleph 里。")} to="/media" action={t("去看看")} />
      ) : (
        <>
          <div className="fp-stats">
            <Stat label={t("今天")} value={dur(sum(data.days[today()]))} />
            <Stat label={t("连着看了")} value={t("{n} 天", { n: run7 })} />
            <Stat label={t("一共")} value={dur(all)} />
            <Stat label={t("看完了")} value={t("{n} 部", { n: data.done })} />
          </div>
          <div className="fp-cards">
            <section className="card fp-card" aria-label={t("每天看了多久")}>
              <div className="fp-head">
                <div>
                  <h2>{back === 0 ? t("这一周") : back === 1 ? t("上一周") : range}</h2>
                  <p>
                    <strong>{dur(week)}</strong>
                    {before > 0 && week > 0 && back === 0 ? <span>{t("上一周 {time}", { time: dur(before) })}</span> : <span>{range}</span>}
                  </p>
                </div>
                <div className="fp-nav">
                  <button type="button" className="icon-btn" aria-label={t("前一周")} title={t("前一周")} disabled={!older} onClick={() => setBack(back + 1)}>
                    <ChevronLeft size={20} aria-hidden />
                  </button>
                  <button type="button" className="icon-btn" aria-label={t("后一周")} title={t("后一周")} disabled={back === 0} onClick={() => setBack(back - 1)}>
                    <ChevronRight size={20} aria-hidden />
                  </button>
                </div>
              </div>
              <Week key={back} days={data.days} start={start} />
            </section>
            <section className="card fp-card" aria-label={t("哪些天看过")}>
              <div className="fp-head">
                <h2>{t("哪些天看过")}</h2>
              </div>
              <Heat days={data.days} weeks={22} />
            </section>
          </div>
          <Section
            title={t("看过的")}
            aside={
              <Segments
                value={tab}
                options={[
                  { key: "all", label: t("最近") },
                  { key: "done", label: t("看完的") },
                ]}
                onChange={setTab}
              />
            }
          >
            {works.length === 0 ? (
              <p className="note">{tab === "done" ? t("还没有看完的。") : t("还没有。")}</p>
            ) : (
              <div className="fp-works">
                {works.map((x) => (
                  <div key={`${x.kind}/${x.dir}/${x.id}`} className="fp-work">
                    <Link to={detailPath(x)} className="fp-link">
                      <span className="quick-cover" aria-hidden>
                        <Cover item={{ ...x, progress: 0 }} />
                      </span>
                      <span className="quick-text">
                        <strong className="ellipsis">{x.title}</strong>
                        <span className="ellipsis">
                          {[t(kindName[x.kind]), dur(x.secs), x.done ? t("{when}看完", { when: ago(x.done) }) : ago(x.last)].join(" · ")}
                        </span>
                      </span>
                    </Link>
                    <button type="button" className="icon-btn" aria-label={t("更多：{title}", { title: x.title })} title={t("更多")} aria-haspopup="dialog" onClick={() => setMore(x)}>
                      <MoreHorizontal size={19} aria-hidden />
                    </button>
                  </div>
                ))}
              </div>
            )}
          </Section>
        </>
      )}
      {menu && (
        <Sheet narrow title={t("足迹")} onClose={() => setMenu(false)}>
          <Acts>
            {data.paused ? (
              <Act icon={Play} label={t("继续记")} onClick={() => run({ do: "resume" }, t("接着记了"))} />
            ) : (
              <Act icon={Pause} label={t("先不记")} onClick={() => run({ do: "pause" }, t("先不记了，已经记下的还在"))} />
            )}
            <Act
              icon={Trash2}
              label={t("全部清空")}
              danger
              onClick={async () => {
                setMenu(false);
                if (await ask(t("清空所有足迹？看到哪里的进度和收藏不受影响。清掉就找不回来了。"), t("清空"), { danger: true })) await run({ do: "clear" }, t("清空了"));
              }}
            />
          </Acts>
        </Sheet>
      )}
      {more && (
        <Sheet narrow title={more.title} onClose={() => setMore(null)}>
          <Acts>
            <Act icon={Info} label={t("详情")} onClick={() => navigate(detailPath(more))} />
            <Act icon={EyeOff} label={t("从足迹里去掉")} onClick={() => run({ do: "forget", kind: more.kind, dir: more.dir, name: more.id }, t("去掉了"))} />
          </Acts>
        </Sheet>
      )}
    </div>
  );
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="card fp-stat">
      <span>{label}</span>
      <strong>{value}</strong>
    </div>
  );
}
