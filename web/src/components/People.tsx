import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { send } from "../api";
import type { Item, ItemData, Person } from "../api";
import { onlyIn } from "../episodes";
import { k, t, tError, useLang } from "../i18n";
import { Cover, detailPath, tone } from "./Cover";
import { Sheet } from "./Sheet";

const jobName: Record<string, string> = {
  director: k("导演"),
  creator: k("主创"),
  original: k("原作"),
  author: k("作者"),
  art: k("作画"),
  script: k("编剧"),
  character_design: k("人物设定"),
  illustration: k("插图"),
  music: k("音乐"),
  character: k("角色"),
};

const photoAgain = 5000; // 照片没取到，过多久自己再试一次

// Photo 是圆形的照片：先写名字的第一个字，按全名选底色，照片加载后移除占位。没取到的过几秒再试一次，还不行就留着那个字。
function Photo({ name, src }: { name: string; src: string }) {
  const [state, setState] = useState<{ src: string; ok: boolean; tries: number; wait: boolean }>({ src, ok: false, tries: 0, wait: false });
  const now = state.src === src ? state : { src, ok: false, tries: 0, wait: false };
  useEffect(() => {
    if (!now.wait) return;
    const timer = window.setTimeout(() => setState({ src, ok: false, tries: 1, wait: false }), photoAgain);
    return () => window.clearTimeout(timer);
  }, [src, now.wait]);
  return (
    <span className="person-photo">
      {!now.ok && (
        <span className={`ptone-${tone(name)}`} aria-hidden>
          {Array.from(name)[0]}
        </span>
      )}
      {src && !now.wait && now.tries < 2 && (
        <img
          key={now.tries}
          src={now.tries ? `${src}&again=1` : src}
          alt=""
          loading="lazy"
          className={now.ok ? "loaded" : undefined}
          onLoad={() => setState({ ...now, ok: true })}
          onError={() => setState({ src, ok: false, tries: now.tries ? 2 : 0, wait: !now.tries })}
        />
      )}
    </span>
  );
}

const partOf = (p: Person) => (p.role ? p.role : p.job ? t(jobName[p.job] ?? p.job) : "");

// People 是演职人员一行：圆形照片、名字、角色或职务，横着滑，点一位看他是谁。
export function People({ list, data }: { list: Person[]; data: ItemData }) {
  const [open, setOpen] = useState<Person | null>(null);
  return (
    <>
      <ul className="people">
        {list.map((p, i) => (
          <li key={i}>
            <button type="button" className="person" onClick={() => setOpen(p)} aria-haspopup="dialog">
              <Photo name={p.name} src={p.photo} />
              <strong>{p.name}</strong>
              <small>{partOf(p)}</small>
            </button>
          </li>
        ))}
      </ul>
      {open && <PersonSheet who={open} data={data} onClose={() => setOpen(null)} />}
    </>
  );
}

interface About {
  state: "ok" | "down" | "no_key" | "offline";
  photo: string;
  born: string;
  died: string;
  place: string;
  about: string;
  about_lang: string;
  works: Item[];
}

// PersonSheet 是点开的一个人：基本资料、介绍，最后列出库里的相关作品。
// 给慢慢取回的介绍预留空间。角色的介绍跟着作品一起来，不用等。
function PersonSheet({ who, data, onClose }: { who: Person; data: ItemData; onClose: () => void }) {
  const lang = useLang();
  const figure = who.job === "character";
  const [got, setGot] = useState<About | null>(figure ? { state: "ok", photo: who.photo, born: "", died: "", place: "", about: who.about, about_lang: "", works: who.works } : null);
  const asked = useRef(false);
  useEffect(() => {
    if (figure || asked.current) return;
    asked.current = true;
    send<About>("POST", "/meta/person", { kind: data.kind, dir: data.dir, name: data.name, ref: who.ref, who: who.name, job: who.job, lang })
      .then(setGot)
      .catch((err: Error & { code?: string }) => setGot({ state: err.code === "network" ? "offline" : "down", photo: "", born: "", died: "", place: "", about: "", about_lang: "", works: who.works }));
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  const life = got ? (got.died ? `${got.born || "?"} – ${got.died}` : got.born) : "";
  const only = got?.about ? onlyIn(got.about_lang) : "";
  // 老资料可能在点开人物时才补上编号，此时才知道库里还有哪些作品。
  const works = got?.works ?? who.works;
  const credit = who.role ? t("饰演 {role}", { role: who.role }) : partOf(who);
  const facts = [life, got?.place].filter(Boolean).join(" · ");
  return (
    <Sheet
      title={who.name}
      sub={[credit, facts].filter(Boolean).join("\n")}
      icon={<Photo name={who.name} src={got?.photo || who.photo} />}
      onClose={onClose}
    >
      <div className={figure ? "person-sheet person-character" : "person-sheet"}>
        <section>
          <h4>
            {t("介绍")}
            {only && <small>{only}</small>}
          </h4>
          {!got ? (
            <div className="person-wait" role="status" aria-label={t("正在读取…")}>
              <span className="skel skel-line skel-w90" />
              <span className="skel skel-line skel-w75" />
              <span className="skel skel-line skel-w60" />
            </div>
          ) : got.about ? (
            <p className="person-bio">{got.about}</p>
          ) : (
            <p className="form-hint">
              {got.state === "no_key" ? (
                <>
                  {tError("tmdb_key_required", "还没有填 TMDB 的 API 密钥。")}{" "}
                  <Link to="/settings/meta" className="link" onClick={onClose}>
                    {t("去设置")}
                  </Link>
                </>
              ) : got.state === "offline" ? (
                t("没联网，介绍看不了。")
              ) : got.state === "down" ? (
                t("现在取不到，过会儿再点开看看。")
              ) : (
                t("没查到介绍。")
              )}
            </p>
          )}
        </section>
        {works.length > 0 && <PersonWorks works={works} onClose={onClose} />}
      </div>
    </Sheet>
  );
}

// 触屏和触控板用原生滚动。鼠标横拖超过阈值才捕获指针，让普通点击仍能打开作品。
function PersonWorks({ works, onClose }: { works: Item[]; onClose: () => void }) {
  const list = useRef<HTMLUListElement>(null);
  const drag = useRef<{ x: number; left: number } | null>(null);

  // 边缘只露出海报，避免把片名切成半个字。标题仍占原来的高度，滑动时不会跳动。
  useEffect(() => {
    const row = list.current!;
    const observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) entry.target.toggleAttribute("data-visible", entry.intersectionRatio >= 0.98);
      },
      { root: row, threshold: 0.98 },
    );
    for (const card of row.children) observer.observe(card);
    return () => observer.disconnect();
  }, [works]);

  function stop(e: React.PointerEvent<HTMLUListElement>) {
    drag.current = null;
    delete e.currentTarget.dataset.dragging;
  }

  return (
    <section>
      <h4>{t("在你的库里")}</h4>
      <ul
        ref={list}
        className="person-works"
        aria-label={t("在你的库里")}
        onDragStart={(e) => e.preventDefault()}
        onPointerDown={(e) => {
          const row = e.currentTarget;
          if (e.pointerType === "mouse" && e.button === 0 && row.scrollWidth > row.clientWidth) {
            drag.current = { x: e.clientX, left: row.scrollLeft };
          }
        }}
        onPointerMove={(e) => {
          if (!drag.current || e.pointerType !== "mouse") return;
          if (!(e.buttons & 1)) return stop(e);
          const row = e.currentTarget;
          const dx = e.clientX - drag.current.x;
          if (!row.hasPointerCapture(e.pointerId)) {
            if (Math.abs(dx) < 5) return;
            row.setPointerCapture(e.pointerId);
            row.dataset.dragging = "";
          }
          row.scrollLeft = drag.current.left - dx;
        }}
        onPointerUp={stop}
        onPointerCancel={stop}
        onLostPointerCapture={stop}
        onPointerLeave={(e) => {
          if (!e.currentTarget.hasPointerCapture(e.pointerId)) stop(e);
        }}
      >
        {works.map((w) => (
          <li key={`${w.kind}:${w.dir}/${w.id}`}>
            <Link
              to={detailPath(w)}
              onFocus={(e) => {
                // 键盘切到边缘的作品时，把海报和片名一起移到可见区域。
                if (e.currentTarget.matches("li:not([data-visible]) > a:focus-visible")) {
                  e.currentTarget.scrollIntoView({ block: "nearest", inline: "center" });
                }
              }}
              onClick={(e) => {
                // 在新标签页打开时保留当前人物和横滑位置。
                if (e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey) onClose();
              }}
            >
              <Cover item={w} />
              <span>{w.title}</span>
            </Link>
          </li>
        ))}
      </ul>
    </section>
  );
}
