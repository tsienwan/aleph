import { useState } from "react";
import { CircleCheck, CircleMinus, CircleX, LoaderCircle, TriangleAlert } from "lucide-react";
import { get, send } from "../api";
import { humanSize } from "../files";
import { useHosts } from "../hosts";
import { t, tError } from "../i18n";
import { ask, toast } from "./Sheet";

// 连接诊断：一键检查连着的服务、ffmpeg 和数据目录。不自动跑，因为检查 Hostower 的 MCP 令牌会在 Hostower 留一条审计。

type State = "ok" | "warn" | "fail" | "off";

interface Check {
  id: "lumibox" | "indexer" | "hostower_metrics" | "hostower_mcp" | "hostower_chats" | "hermes" | "openclaw" | "codex" | "ffmpeg";
  state: State;
  ms?: number;
  code?: string;
  message?: string;
  facts?: Record<string, unknown>;
}

interface Usage {
  id: "remux" | "covers" | "attachments" | "meta" | "backups" | "other";
  bytes: number;
  files: number;
}

interface Result {
  checks: Check[];
  storage: { dir: string; total: number; free: number; parts: Usage[] };
  at: number;
}

const names: Record<Check["id"], () => string> = {
  lumibox: () => "Lumibox",
  indexer: () => t("资源搜索"),
  hostower_metrics: () => t("Hostower 主机状态（指标令牌）"),
  hostower_mcp: () => t("Hostower 派任务（MCP 令牌）"),
  hostower_chats: () => t("Hostower 会话（会话令牌）"),
  hermes: () => "Hermes",
  openclaw: () => "OpenClaw",
  codex: () => t("Codex 节点"),
  ffmpeg: () => t("视频转换（ffmpeg）"),
};

// sandboxName 是 Codex 节点的沙箱级别的说法。
export function sandboxName(s: string): string {
  if (s === "read-only") return t("只读");
  if (s === "workspace-write") return t("只能改工作目录");
  return s;
}

const usageNames: Record<Usage["id"], () => string> = {
  remux: () => t("转换好的视频"),
  covers: () => t("缩小的封面"),
  attachments: () => t("聊天附件"),
  meta: () => t("联网查来的封面和简介"),
  backups: () => t("自动留的备份"),
  other: () => t("设置和聊天记录"),
};

// 清掉也不会丢东西的两类：下次要用时会重新生成
const clearable: Partial<Record<Usage["id"], () => string>> = {
  remux: () => t("清掉转换好的视频？以后再看要重新转换一次。"),
  covers: () => t("清掉缩小的封面？打开页面时会重新做。"),
};

const stateWords: Record<State, () => string> = {
  ok: () => t("正常"),
  warn: () => t("要注意"),
  fail: () => t("不能用"),
  off: () => t("没有设置"),
};

const icons = { ok: CircleCheck, warn: TriangleAlert, fail: CircleX, off: CircleMinus };

// detail 是每一项下面那行说明。
function detail(c: Check): string {
  const f = c.facts ?? {};
  if (c.state === "fail") return tError(c.code ?? "", c.message ?? "");
  if (c.state === "off")
    return c.id === "ffmpeg"
      ? t("已关闭（启动参数 -remux-cache-gb 0）")
      : c.id.startsWith("hostower_")
        ? t("没有填这个令牌")
        : t("没有连接");
  const parts: string[] = [];
  switch (c.id) {
    case "lumibox":
      parts.push(t("用户 {user}，能访问 {scope}", { user: String(f.user ?? ""), scope: (Array.isArray(f.scopes) ? f.scopes.map(String) : ["/"]).join(t("、")) }));
      parts.push(f.read_only ? t("只读") : t("可读写"));
      if (c.state === "ok" && Number(f.dirs) > 0) parts.push(t("{n} 个库目录都在", { n: Number(f.dirs) }));
      break;
    case "hostower_metrics":
      parts.push(t("{n} 台主机", { n: Number(f.hosts ?? 0) }));
      break;
    case "hostower_mcp":
      parts.push(t("令牌能用；Hostower 会把这次检查记进审计"));
      break;
    case "hostower_chats":
      parts.push(t("{n} 个会话", { n: Number(f.chats ?? 0) }));
      break;
    case "openclaw":
      parts.push(t("{n} 个助手", { n: Number(f.agents ?? 0) }));
      break;
    case "hermes":
      parts.push(t("能用"));
      break;
    case "codex":
      if (f.version) parts.push(String(f.version));
      if (f.sandbox) parts.push(t("沙箱：{s}", { s: sandboxName(String(f.sandbox)) }));
      break;
    case "ffmpeg":
      if (f.version) parts.push(t("版本 {version}", { version: String(f.version) }));
      if (Number(f.limit) > 0) parts.push(t("转换好的视频最多占 {size}", { size: humanSize(Number(f.limit)) }));
      break;
  }
  const text = parts.join(t("，"));
  if (c.state !== "warn") return text;
  const missing = Array.isArray(f.missing) ? (f.missing as string[]) : [];
  const why = missing.length > 0 ? t("这些库目录在 Lumibox 里找不到了：{dirs}", { dirs: missing.join(t("、")) }) : tError(c.code ?? "", c.message ?? "");
  return `${why}${t("。")}${text}`;
}

export function DiagnosticsCard() {
  const hosts = useHosts();
  const [result, setResult] = useState<Result | null>(null);
  const [busy, setBusy] = useState(false);
  const run = async () => {
    setBusy(true);
    try {
      setResult(await get<Result>("/diagnostics"));
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const clear = async (id: Usage["id"]) => {
    if (!(await ask(clearable[id]!(), t("清掉")))) return;
    try {
      const { freed } = await send<{ freed: number }>("POST", "/storage/clear", { what: id });
      setResult((r) => r && { ...r, storage: { ...r.storage, total: Math.max(0, r.storage.total - freed), free: r.storage.free < 0 ? r.storage.free : r.storage.free + freed, parts: r.storage.parts.map((p) => (p.id === id ? { ...p, bytes: Math.max(0, p.bytes - freed), files: p.bytes <= freed ? 0 : p.files } : p)) } });
      toast.ok(t("腾出了 {size}", { size: humanSize(freed) }));
    } catch (e) {
      toast.error((e as Error).message);
    }
  };

  return (
    <>
      <div className="set-group diag-run">
        <div className="set-row">
          <span className="row-text">
            <strong>{t("检查连着的服务和数据目录")}</strong>
            <span>{hosts ? t("只读，不改设置；查 Hostower 的 MCP 令牌会在 Hostower 留一条审计记录。") : t("只读，不改设置。")}</span>
          </span>
          <button type="button" className="btn btn-primary btn-sm" onClick={run} disabled={busy}>
            {busy && <LoaderCircle size={16} className="spin" aria-hidden />} {result ? t("再查一次") : t("开始检查")}
          </button>
        </div>
      </div>
      {result && (
        <div className="card list diag">
          {result.checks.map((c) => {
            const Icon = icons[c.state];
            return (
              <div key={c.id} className="row">
                <Icon size={20} strokeWidth={1.8} className={`diag-icon diag-${c.state}`} aria-hidden />
                <div className="row-text">
                  <strong className="ellipsis">{names[c.id]()}</strong>
                  <span>{detail(c)}</span>
                </div>
                <span className={`diag-state diag-${c.state}`}>
                  {stateWords[c.state]()}
                  {c.ms ? <small> · {c.ms} ms</small> : null}
                </span>
              </div>
            );
          })}
        </div>
      )}
      {result && (
        <div className="card list diag">
          {result.storage.parts.map((u) => (
            <div key={u.id} className="row">
              <div className="row-text">
                <strong>{usageNames[u.id]()}</strong>
                <span>{t("{n} 个文件", { n: u.files })}</span>
              </div>
              {clearable[u.id] && u.bytes > 0 && (
                <button type="button" className="btn btn-soft btn-sm diag-clear" onClick={() => clear(u.id)}>
                  {t("清掉")}
                </button>
              )}
              <span className="mono diag-size">{humanSize(u.bytes)}</span>
            </div>
          ))}
          <div className="row">
            <div className="row-text">
              <strong>{t("数据目录合计")}</strong>
              <span className="mono ellipsis">{result.storage.dir}</span>
            </div>
            <span className="mono">{humanSize(result.storage.total)}</span>
          </div>
          {result.storage.free >= 0 && (
            <div className="row">
              <div className="row-text">
                <strong>{t("磁盘剩余")}</strong>
              </div>
              <span className="mono">{humanSize(result.storage.free)}</span>
            </div>
          )}
        </div>
      )}
    </>
  );
}
