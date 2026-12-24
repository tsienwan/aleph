import { BookOpen, Ellipsis, FileText, Film, Star } from "lucide-react";
import { useState } from "react";
import { send, useGet } from "../../api";
import { CopyButton } from "../../components/Markdown";
import { Sheet, ask, toast } from "../../components/Sheet";
import { haptic } from "../../haptics";
import { ago, day, k, t } from "../../i18n";
import { Danger, ErrorLine, Label, Switch, Tile } from "./parts";

interface Item {
  id: string;
  kind: "name" | "like" | "dislike" | "recent" | "habit" | "diary" | "thought" | "moment";
  text: string;
  code?: string;
  title?: string;
  source: "said" | "auto" | "hand" | "event";
  pinned?: boolean;
  quiet?: boolean;
  hazy?: boolean;
  created: number;
  until?: number;
}
interface Work {
  key: string;
  kind: "video" | "comic" | "novel";
  title: string;
  first: number;
  last: number;
  done?: number[];
}
interface Memory {
  agent: boolean; // Agent 查得到
  paused: boolean;
  met: number;
  days: number;
  items: Item[];
  works: Work[];
}

type Tab = "pinned" | "you" | "works" | "diary";
const tabs: { id: Tab; label: string }[] = [
  { id: "pinned", label: k("珍藏") },
  { id: "you", label: k("关于你") },
  { id: "works", label: k("一起看过") },
  { id: "diary", label: k("日常") },
];
const kindName: Record<Item["kind"], string> = {
  name: k("称呼"),
  like: k("喜欢"),
  dislike: k("不喜欢"),
  recent: k("近况"),
  habit: k("习惯"),
  diary: k("聊天"),
  thought: k("看的时候说的"),
  moment: k("时刻"),
};
const sourceName: Record<Item["source"], string> = { said: k("你要求记住的"), auto: k("从聊天里记下的"), hand: k("你写的"), event: k("角色自己记的") };
const about = ["name", "like", "dislike", "recent", "habit"];

// 程序记的时刻按类型写，好跟着界面语言走；别的是当时的原话
const textOf = (m: Item) => (m.code === "first_met" ? t("第一次聊天") : m.code === "first_done" ? t("一起看完的第一部：《{title}》", { title: m.title ?? "" }) : m.text);

// MemoryPane 是“她记得的事”：看、改、珍藏、忘掉、暂停、导出。记忆只存在 Aleph 的后端，手机和电脑看到的一样。
export function MemoryPane() {
  const loaded = useGet<Memory>("/sunny/memory");
  const [saved, setSaved] = useState<Memory | null>(null);
  const mem = saved ?? loaded.data;
  const [tab, setTab] = useState<Tab>("pinned");
  const [open, setOpen] = useState<string | null>(null);
  const [edit, setEdit] = useState<{ id: string; text: string } | null>(null);
  const [adding, setAdding] = useState<string | null>(null);
  const [key, setKey] = useState(""); // 只在打开那一次拿得到

  const run = async (p: Promise<Memory>) => {
    try {
      setSaved(await p);
      return true;
    } catch (e) {
      toast.error((e as Error).message);
      return false;
    }
  };
  if (loaded.error) return <ErrorLine error={loaded.error} />;
  if (!mem) return null;

  const list = mem.items.filter((m) => (tab === "pinned" ? m.pinned : tab === "you" ? about.includes(m.kind) : tab === "diary" ? !about.includes(m.kind) : false));
  const put = (id: string, body: object) => run(send<Memory>("PUT", `/sunny/memory/${id}`, body));
  const forget = async (id: string, text: string) => {
    if (await ask(t("忘掉“{text}”？", { text }), t("忘掉"), { danger: true })) run(send<Memory>("DELETE", `/sunny/memory/${id}`));
  };
  // Agent 不会每次都带着这些记忆：用得上时它自己来查，每次只给几条
  const share = async (on: boolean) => {
    try {
      const got = await send<{ key?: string }>(on ? "POST" : "DELETE", "/sunny/memory/agent");
      setKey(got.key ?? "");
      setSaved({ ...mem, agent: on });
    } catch (e) {
      toast.error((e as Error).message);
    }
  };
  const config = `mcp_servers:
  aleph_memory:
    url: "${location.origin}/agent-memory"
    headers:
      Authorization: "Bearer ${key}"
    skip_preflight: true`;
  const save = () => {
    const url = URL.createObjectURL(new Blob([JSON.stringify(mem, null, 2)], { type: "application/json" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = "sunny-memory.json";
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <>
      <p className="mem-sum">
        {mem.met ? t("认识于 {date}，一起看过 {works} 部，记着 {n} 件事。", { date: day(mem.met), works: mem.works.length, n: mem.items.length }) : t("你们还没聊过天。和角色说说话，这里就会慢慢有东西。")}
      </p>
      <div className="mem-tabs" role="tablist" aria-label={t("记忆")}>
        {tabs.map((x) => (
          <button key={x.id} type="button" role="tab" aria-selected={tab === x.id} className="mem-tab" onClick={() => (setTab(x.id), setOpen(null), setEdit(null))}>
            {t(x.label)}
          </button>
        ))}
      </div>
      {tab === "works" ? (
        mem.works.length === 0 ? (
          <p className="mem-none">{t("还没有。角色陪着你看一会儿，就会记在这里。")}</p>
        ) : (
          <div className="set-group">
            {mem.works.map((w) => (
              <div key={w.key} className="set-row">
                <Tile icon={w.kind === "video" ? Film : w.kind === "comic" ? BookOpen : FileText} />
                <span className="row-text">
                  <strong>{w.title}</strong>
                  <span>
                    {[w.done?.length ? (w.done.length > 1 ? t("看完过 {n} 次", { n: w.done.length }) : t("看完了")) : t("还没看完"), ago(w.last)].join(" · ")}
                  </span>
                </span>
                <button type="button" className="mem-x" onClick={() => forget(w.key, w.title)}>
                  {t("忘掉")}
                </button>
              </div>
            ))}
          </div>
        )
      ) : list.length === 0 && tab !== "you" ? (
        <p className="mem-none">{tab === "pinned" ? t("还没有珍藏。对角色说“记住……”，或者点一条记忆的星星。") : t("还没有。你们聊过的事会慢慢出现在这里。")}</p>
      ) : (
        <div className="set-group">
          {list.map((m) => (
            <div key={m.id} className="mem-item">
              <div className="mem-line">
                <button
                  type="button"
                  className="mem-star"
                  aria-pressed={!!m.pinned}
                  aria-label={m.pinned ? t("取消珍藏") : t("珍藏")}
                  onClick={() => {
                    haptic("tap");
                    put(m.id, { pinned: !m.pinned });
                  }}
                >
                  <Star size={19} fill={m.pinned ? "currentColor" : "none"} aria-hidden />
                </button>
                {edit?.id === m.id ? (
                  <form
                    className="mem-edit"
                    onSubmit={async (e) => {
                      e.preventDefault();
                      if (await put(m.id, { text: edit.text })) setEdit(null);
                    }}
                  >
                    <input autoFocus maxLength={120} value={edit.text} aria-label={t("改一改")} onChange={(e) => setEdit({ id: m.id, text: e.target.value })} />
                    <button type="submit" className="btn btn-primary btn-sm">
                      {t("保存")}
                    </button>
                  </form>
                ) : (
                  <span className="mem-text">
                    <strong>{m.until ? t("以前：{text}", { text: textOf(m) }) : textOf(m)}</strong>
                    <span>{[t(kindName[m.kind]), m.kind === "thought" ? m.title : "", day(m.created), m.hazy ? t("快淡忘了") : "", m.quiet ? t("不主动提") : ""].filter(Boolean).join(" · ")}</span>
                  </span>
                )}
                <button type="button" className="mem-more" aria-label={t("更多")} aria-expanded={open === m.id} onClick={() => setOpen(open === m.id ? null : m.id)}>
                  <Ellipsis size={19} aria-hidden />
                </button>
              </div>
              {open === m.id && (
                <div className="mem-acts">
                  <span>{t(sourceName[m.source])}</span>
                  {!m.code && (
                    <button type="button" onClick={() => (setEdit({ id: m.id, text: m.text }), setOpen(null))}>
                      {t("改一改")}
                    </button>
                  )}
                  {about.includes(m.kind) && (
                    <button type="button" onClick={() => put(m.id, { past: !m.until })}>
                      {m.until ? t("现在还是这样") : t("现在变了")}
                    </button>
                  )}
                  <button type="button" onClick={() => put(m.id, { quiet: !m.quiet })}>
                    {m.quiet ? t("可以主动提") : t("别主动提")}
                  </button>
                  <button type="button" className="mem-del" onClick={() => forget(m.id, textOf(m))}>
                    {t("忘掉")}
                  </button>
                </div>
              )}
            </div>
          ))}
          {tab === "you" &&
            (adding === null ? (
              <button type="button" className="set-row set-row-btn" onClick={() => setAdding("")}>
                <span className="row-text">
                  <strong className="mem-add">{t("写一条关于你的事")}</strong>
                </span>
              </button>
            ) : (
              <form
                className="mem-edit mem-item"
                onSubmit={async (e) => {
                  e.preventDefault();
                  if (await run(send<Memory>("POST", "/sunny/memory", { kind: "habit", text: adding }))) setAdding(null);
                }}
              >
                <input autoFocus maxLength={120} placeholder={t("比如：看片的时候喜欢安静")} aria-label={t("写一条关于你的事")} value={adding} onChange={(e) => setAdding(e.target.value)} />
                <button type="submit" className="btn btn-primary btn-sm">
                  {t("保存")}
                </button>
              </form>
            ))}
        </div>
      )}
      <Label>{t("管理")}</Label>
      <div className="set-group">
        <div className="set-row">
          <span className="row-text">
            <strong>{t("记住新的事")}</strong>
            <span>{t("关掉以后不记新的，聊天时也不用以前的记忆。以前的还留着，随时可以再打开")}</span>
          </span>
          <Switch on={!mem.paused} label={t("记住新的事")} onChange={(v) => run(send<Memory>("PUT", "/sunny/memory", { paused: !v }))} />
        </div>
        <div className="set-row">
          <span className="row-text">
            <strong>{t("让 Agent 查得到")}</strong>
            <span>{t("不会每次都发给它。聊到你们以前的事、需要知道你的喜好时，它自己来查，每次只给几条。它只能查，不能改")}</span>
          </span>
          <Switch on={mem.agent} label={t("让 Agent 查得到")} onChange={share} />
        </div>
        <button type="button" className="set-row set-row-btn" onClick={save}>
          <span className="row-text">
            <strong>{t("导出")}</strong>
            <span>{t("存成一个没有加密的文件，自己收好")}</span>
          </span>
        </button>
      </div>
      <div className="set-gap">
        <Danger title={t("全部忘掉")} hint={t("角色会忘掉你们之间的一切，从头认识你。看到哪里了、收藏和书签不受影响")} onClick={async () => (await ask(t("忘掉你们之间的一切？忘了就找不回来了。"), t("全部忘掉"), { danger: true })) && run(send<Memory>("DELETE", "/sunny/memory"))} />
      </div>
      <p className="set-foot">
        {t("只记你和角色聊天时你自己说的事，还有一起看过的作品；不看你和 Agent 的对话，不从字幕和正文里记，也不记密码、密钥、地址和电话。记忆加密存在你的服务器上。聊天时，和话题有关的几条会发给聊天用的模型；聊完以后，你说过的话会发给它整理一次。")}
      </p>
      {key && (
        <Sheet title={t("让 Agent 查得到")} keep onClose={() => setKey("")}>
          <p className="set-note">{t("把这几行加进 Hermes 的 config.yaml，再对它说 /reload mcp。密钥只显示这一次，关掉再打开会换一把新的。")}</p>
          <figure className="md-code">
            <figcaption className="md-code-head">
              <span>config.yaml</span>
              <CopyButton text={config} />
            </figcaption>
            <pre>
              <code>{config}</code>
            </pre>
          </figure>
          <div className="sheet-actions">
            <button type="button" className="btn btn-primary" onClick={() => setKey("")}>
              {t("我记下了")}
            </button>
          </div>
        </Sheet>
      )}
    </>
  );
}
