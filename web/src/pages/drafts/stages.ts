import type { Attachment, ChatView } from "../../api";
import type { Platform } from "../../draftPlatforms";

export const stages = ["plan", "copy", "visual", "review", "final"] as const;
export const editionStages = ["concept", "design", "adapt", "review", "final"] as const;
export type Stage = (typeof stages)[number] | (typeof editionStages)[number];
export type Channel = Exclude<Platform, "other">;
export interface Maker { id: string; name: string; instance: string; profile: string }
export interface Dispatch { id: string; chat?: string; run?: string }
export interface Result { saved?: string; chat: string; text: string; agent: string }
export interface Lead { kind: string; profile: string }
export interface Material { text: string; images: Attachment[] }
export interface ProductionRequest { choices?: Material[]; brief: string; platforms?: Channel[]; lead?: Lead; images?: Attachment[] }
export interface Project {
  platforms: Channel[];
  selected?: Channel;
  brief: string;
  images: Attachment[];
  assigned: string[];
  teams: Partial<Record<Channel, string[]>>;
  replaces: Partial<Record<Channel, string>>;
  shared: Result[];
  versions: Partial<Record<Channel, Result[]>>;
  notes: Partial<Record<Channel, string>>;
  skipped: Channel[];
  pending?: Dispatch;
}

export const freshProject = (): Project => ({
  platforms: ["xiaohongshu"], brief: "", images: [], assigned: [], teams: {}, replaces: {}, shared: [], versions: {}, notes: {}, skipped: [],
});

export function fromRequest(request: ProductionRequest): Project {
  return { ...freshProject(), brief: request.brief, platforms: request.platforms ?? [], images: request.images ?? [] };
}

export const activePlatform = (p: Project) => p.selected ?? p.platforms[0] ?? "xiaohongshu";
export const commonSize = (p: Project) => p.platforms.length > 1 ? 2 : 0;
export const totalSteps = (p: Project) => p.platforms.length > 1 ? 2 + 3 * p.platforms.length : stages.length;
export const finishedSteps = (p: Project) => p.shared.length + p.platforms.reduce((n, key) => n + (p.versions[key]?.length ?? 0), 0);

// 前两步是同一份选题和设计。后三步的改动只属于当前平台，自动交接时重新按目标平台取人。
export function teamFor(p: Project, channel = activePlatform(p)) {
  const local = commonSize(p) ? p.teams[channel] : undefined;
  return stages.map((_, i) => (i < 2 ? undefined : local?.[i - 2]) || p.assigned[i] || "");
}

export function assignStep(p: Project, index: number, agent: string): Project {
  if (!commonSize(p) || index < 2) {
    const assigned = [...p.assigned];
    assigned[index] = agent;
    return { ...p, assigned };
  }
  const key = activePlatform(p);
  const local = [...(p.teams[key] ?? [])];
  local[index - 2] = agent;
  return { ...p, teams: { ...p.teams, [key]: local } };
}

export function resultsOf(p: Project, channel = activePlatform(p)) {
  return [...p.shared, ...(p.versions[channel] ?? [])];
}

export function nextPlatform(p: Project) {
  return p.platforms.find(key => key !== activePlatform(p) && !p.skipped.includes(key) && resultsOf(p, key).length < stages.length);
}

function target(p: Project, index = resultsOf(p).length) {
  return index < commonSize(p) ? p.platforms[0] : activePlatform(p);
}

// 多平台只允许明确替换自己看到的那一步。失败后也需记住原对话，防止覆盖其他窗口的新结果。
export function retryStep(p: Project, chat: string): Project {
  const index = resultsOf(p).length;
  const replaces = commonSize(p) && index ? { ...p.replaces, [target(p, index)]: chat } : p.replaces;
  return { ...p, pending: undefined, replaces };
}

export function recordResult(p: Project, result: Result): Project {
  if (p.replaces[target(p)]) {
    const replaces = { ...p.replaces };
    delete replaces[target(p)];
    p = { ...p, replaces };
  }
  if (p.shared.length < commonSize(p)) return { ...p, shared: [...p.shared, result], pending: undefined };
  const key = activePlatform(p);
  return { ...p, versions: { ...p.versions, [key]: [...(p.versions[key] ?? []), result] }, pending: undefined };
}

// 重做共用步骤会丢弃所有依赖它的结果。重做某个平台只清该平台的下游。
export function redoFrom(p: Project, index: number): Project {
  const n = commonSize(p);
  const previous = resultsOf(p)[index];
  const replaces = index < n ? {} : { ...p.replaces };
  if (n && index && previous) replaces[target(p, index)] = previous.chat;
  if (index < n) return { ...p, replaces, shared: p.shared.slice(0, index), versions: {}, skipped: [], pending: undefined };
  const key = activePlatform(p);
  const keep = (p.versions[key] ?? []).slice(0, index - n);
  return { ...p, replaces, versions: { ...p.versions, [key]: keep }, skipped: p.skipped.filter(k => k !== key), pending: undefined };
}

// 只传共用资料和当前版本的前序步骤。图片只随第一问发给策划，平台要求只在改编时加入。
export function turnBody(p: Project, id: string) {
  const list = resultsOf(p);
  const i = list.length;
  const platform = target(p, i);
  const multiple = p.platforms.length > 1;
  return {
    id, agent: teamFor(p)[i], platform, brief: p.brief.trim(),
    stage: (multiple ? editionStages : stages)[i],
    inputs: list.map(x => x.text),
    ...(i === 0 && p.images.length ? { images: p.images.map(x => x.id) } : {}),
    ...(multiple ? { platforms: p.platforms, sources: list.map(x => x.chat) } : {}),
    ...(multiple && i > 0 && p.replaces[platform] ? { replaces: p.replaces[platform] } : {}),
    ...(multiple && i >= 2 && p.notes[platform] ? { notes: p.notes[platform] } : {}),
  };
}

// 当前直连助手负责策划和汇总，第二位参与分镜、独立复核。跨助手时先让用户核对名单。
export function proposedTeam(agents: Maker[], lead?: Lead) {
  const matches = agents.filter(a => lead && a.instance.toLowerCase() === lead.kind && a.profile === lead.profile);
  const first = matches.length === 1 ? matches[0] : agents[0];
  if (!first) return { ids: [], same: false };
  const peer = agents.find(a => a.id !== first.id) ?? first;
  const ids = stages.map(stage => stage === "review" || stage === "visual" ? peer.id : first.id);
  return { ids, same: matches.length === 1 && ids.every(id => id === first.id) };
}

export function inputProblem(text: string) {
  return !text.trim() ? "empty" : [...text].length > 6000 ? "long" : null;
}

// 每步独立开对话，只取自己提交的第一问与紧接的完整回答。被追加了其他输入时不能继续转交。
export function stageReply(view: ChatView, sent: Dispatch) {
  const [user, answer] = view.chat.messages;
  if (!sent.chat || !sent.run || sent.chat !== view.chat.id || user?.role !== "user" || user.id !== sent.id ||
    view.chat.messages.length > 2 || view.chat.queue?.length || view.held ||
    (view.run && view.run !== sent.run)) return "changed";
  if (view.run) return "waiting";
  if (!answer) return "failed";
  if (answer?.role !== "assistant" || answer.proactive || answer.run !== sent.run) return "changed";
  if (answer.state !== "completed" || answer.error || !answer.text.trim()) return "failed";
  return { text: answer.text.trim() };
}

// 最终稿必须是这个平台的独立草稿块，不能把审稿意见或多个版本拼成一篇。
export function finalBlock(text: string) {
  const m = /^`{3}draft[ \t]*\r?\n([\s\S]*?)\r?\n`{3}$/i.exec(text.trim());
  if (!m || /^`{3}/m.test(m[1]) || !/^\s*-{3,}\s*$/m.test(m[1])) return null;
  return m[1];
}
