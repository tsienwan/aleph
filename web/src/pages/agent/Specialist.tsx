import { ArrowRight, ChevronDown, Sparkles } from "lucide-react";
import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import { get, type Peer } from "../../api";
import { SpecialistSlot } from "../../components/Markdown";
import { ask, toast } from "../../components/Sheet";
import { t } from "../../i18n";
import type { Directory } from "../../resourcePair";
import { assignCreated, instanceAt, optionsPath, roster, unavailable, type Options } from "../shortcuts/receivers";
import { taskNames } from "../shortcuts/tasks";
import { samePeer } from "./hochat";
import { questionOf } from "./proposal";
import { specialistBlock, suggestionOf, type Suggestion } from "./specialistData";

type Origin = { main: string; directory: Directory };
export type Proposal = Suggestion & Origin;
type Review = { origin: Origin; options: Options; open: (p: Proposal) => void };
const ReviewSlot = createContext<Review | null>(null);
const sourceKey = (p?: Peer) => p ? JSON.stringify([p.host, p.kind, p.profile ?? ""]) : "direct";

// 仅为带推荐块的单聊核对一次来源，不拿旧名单、别名或主智能体的显示标记当凭证。
export function SpecialistSource({ source, topic, open, children }: {
  source?: "direct" | Peer; topic: string | null; open: (item: Proposal) => void; children: ReactNode;
}) {
  const key = source && (source === "direct" ? source : sourceKey(source));
  const [check, setCheck] = useState<(Omit<Review, "open"> & { key: string; topic: string }) | null>(null);
  useEffect(() => {
    setCheck(null);
    if (!key || !topic) return;
    const ctl = new AbortController();
    void Promise.all([roster(ctl.signal), get<Options>(optionsPath, ctl.signal)]).then(([{ main, directory, canCreate }, options]) => {
      if (ctl.signal.aborted || !main?.online || !directory || !canCreate || !options.items) return;
      if (sourceKey(main.peer) !== key) return;
      setCheck({ key, topic, origin: { main: main.id, directory }, options });
    }, () => {});
    return () => ctl.abort();
  }, [key, topic]);
  const active = check && check.key === key && check.topic === topic ? { ...check, open } : null;
  return <ReviewSlot.Provider value={active}>{children}</ReviewSlot.Provider>;
}

export function SpecialistReply({ question, text, children }: { question: string; text: string; children: ReactNode }) {
  const review = useContext(ReviewSlot);
  if (!review || !text.includes("aleph-specialist")) return children;
  // 普通 Markdown 支持边写边预览；可操作的卡片必须等到有独立的开、闭围栏。
  const raw = specialistBlock(text);
  const item = raw && suggestionOf(questionOf(question)?.task, raw);
  if (!item || review.options.items[item.task]?.agent !== "") return children;
  const card = (body: string) => body === raw && (
    <section className="specialist">
      <span className="specialist-tag"><Sparkles size={15} aria-hidden />{t("推荐")} · {t(taskNames[item.task])}</span>
      <b>{item.name}</b>
      <div className="specialist-duty">{item.duty}</div>
      <div className="specialist-reason">{item.reason}</div>
      <details>
        <summary>{t("设定")}<ChevronDown size={16} aria-hidden /></summary>
        <div>{item.persona}</div>
      </details>
      <button type="button" className="btn btn-primary" onClick={() => review.open({ ...item, ...review.origin })}>
        {t("查看并创建")}<ArrowRight size={16} aria-hidden />
      </button>
    </section>
  );
  return <SpecialistSlot.Provider value={card}>{children}</SpecialistSlot.Provider>;
}

export async function verifyOrigin(proposal: Proposal, host: string, signal?: AbortSignal) {
  const [list, options] = await Promise.all([roster(signal), get<Options>(optionsPath, signal)]);
  const { main, directory } = list;
  const instance = instanceAt(proposal.directory, host);
  if (!instance || !list.canCreate || main?.id !== proposal.main || !main.online || directory?.url !== proposal.directory.url ||
    instanceAt(directory, host) !== instance || options.items[proposal.task]?.agent !== "") throw new Error(unavailable());
  return { list, directory, instance };
}

function wait(ms: number, signal: AbortSignal) {
  return new Promise<void>((resolve) => {
    const timer = window.setTimeout(done, ms);
    function done() {
      window.clearTimeout(timer);
      signal.removeEventListener("abort", done);
      resolve();
    }
    signal.addEventListener("abort", done, { once: true });
  });
}

// 建好和名单刷新之间可能差一两个心跳。仅重读尚未同步的名单，来源、接收人或实例有变立即结束。
async function waitForBot(proposal: Proposal, peer: Peer, signal: AbortSignal) {
  if (!peer.profile || proposal.directory.targets?.some((x) => x.host === peer.host && x.profile === peer.profile)) throw new Error(unavailable());
  for (const delay of [0, 500, 1000, 2000, 2500]) {
    if (delay && !signal.aborted) await wait(delay, signal);
    if (signal.aborted) break;
    const { list, directory, instance } = await verifyOrigin(proposal, peer.host, signal);
    const targets = directory.targets?.filter((x) => x.host === peer.host && x.profile === peer.profile) ?? [];
    if (targets.length > 1 || (targets.length && targets[0].instance !== instance)) break;
    if (targets[0]?.online && list.bots.some((b) => b.online && b.peer && samePeer(b.peer, peer))) return list;
  }
  throw new Error(unavailable());
}

export async function offerAssignment(proposal: Proposal, peer: Peer, name: string, signal: AbortSignal) {
  const task = t(taskNames[proposal.task]);
  if (!await ask(t("以后把「{task}」交给 {name} 处理吗？", { task, name }), t("交给它"), { no: t("暂不") }) || signal.aborted) return;
  const poll = new AbortController();
  const stop = () => poll.abort();
  signal.addEventListener("abort", stop, { once: true });
  const timer = window.setTimeout(stop, 9000);
  try {
    const list = await waitForBot(proposal, peer, poll.signal);
    if (!poll.signal.aborted) await assignCreated(proposal.task, peer, proposal.directory, list);
  } catch {
    if (!signal.aborted) toast.error(t("智能体已建好，未更改接收人。请在快捷指令中手动选择。"));
  } finally {
    window.clearTimeout(timer);
    signal.removeEventListener("abort", stop);
  }
}
