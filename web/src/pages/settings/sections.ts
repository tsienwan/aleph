import { shortcutDevice } from "../../shortcuts";
import { Layers, Wallet, Activity, Archive, Bell, BookHeart, CircleArrowUp, Globe, KeyRound, PackageSearch, Puzzle, ShieldCheck, SlidersHorizontal, Smile } from "lucide-react";
import { CodexLogo, HermesLogo, HostowerLogo, LumiboxLogo, OpenClawLogo } from "../../components/Logos";
import type { IconType } from "../../components/Logos";
import { t } from "../../i18n";

// 设置页有哪几项：设置页的目录和“快速打开”都用这一份。

export type SectionId =
  | "shortcuts"
  | "ledger"
  | "general"
  | "sunny"
  | "memory"
  | "notify"
  | "lumibox"
  | "indexer"
  | "meta"
  | "hermes"
  | "skills"
  | "openclaw"
  | "codex"
  | "hostower"
  | "account"
  | "credentials"
  | "backup"
  | "diagnostics"
  | "update";

export interface SectionDef {
  id: SectionId;
  icon: IconType;
  group: (hosts: boolean) => string | null;
  label: () => string;
  lead?: () => string;
  has?: (hosts: boolean) => string[]; // 里面有哪些东西：在“快速打开”里搜这些词也找得到这一项。hosts 是部署时有没有放开主机
}

const agents = (hosts: boolean) => (hosts ? t("Agent 和主机") : "Agent");

// shownSections 是现在要列出来的几项：主机收起来时没有 Hostower。
export const shownSections = (hosts: boolean) => sections.filter((s) => (hosts || s.id !== "hostower") && (s.id !== "shortcuts" || shortcutDevice() !== null));

const sections: SectionDef[] = [
  { id: "general", icon: SlidersHorizontal, group: () => null, label: () => t("通用"), has: (hosts) => [t("外观"), t("主题色"), t("语言"), t("震动反馈"), t("显示隐藏文件夹"), t("视频转换缓存"), t("服务器缓存"), ...(hosts ? [t("主机"), "Hostower"] : [])] },
  { id: "shortcuts", icon: Layers, group: () => null, label: () => t("快捷指令库") },
  { id: "ledger", icon: Wallet, group: () => null, label: () => t("我的账本"), has: () => [t("随手记账"), t("记账设置")] },
  {
    id: "sunny",
    icon: Smile,
    group: () => null,
    label: () => t("角色"),
    lead: () => t("陪你看片、看书、聊天的小伙伴。点一下就能说话，按住能拎起来，拖到屏幕边上只探出半个头，再往外就收起来。"),
  },
  {
    id: "memory",
    icon: BookHeart,
    group: () => null,
    label: () => t("记忆"),
    lead: () => t("你们一起看过的、聊过的点点滴滴。小事会慢慢淡忘，珍藏的一直都在。"),
  },
  {
    id: "notify",
    icon: Bell,
    group: () => null,
    label: () => t("通知"),
    lead: () => t("有事要你处理时推到手机或电脑上，Aleph 没开着也收得到。"),
    has: () => [t("在这台设备上收通知"), t("登录提醒")],
  },
  {
    id: "lumibox",
    icon: LumiboxLogo,
    group: () => t("媒体"),
    label: () => "Lumibox",
    lead: () => t("视频、漫画、小说和文件页的内容都从这里来。"),
  },
  {
    id: "indexer",
    icon: PackageSearch,
    group: () => t("媒体"),
    label: () => t("资源搜索"),
    lead: () => t("在搜索页的“网上的资源”里找，看中哪条点一下，就由 Lumibox 下载。"),
    has: () => [t("让 Agent 帮你找和存"), "Prowlarr", "Jackett"],
  },
  {
    id: "meta",
    icon: Globe,
    group: () => t("媒体"),
    label: () => t("联网查资料"),
    lead: () => t("在作品的详情页点“换封面和简介”，从这几个网站查。"),
    has: () => ["TMDB", "Bangumi"],
  },
  {
    id: "hermes",
    icon: HermesLogo,
    group: agents,
    label: () => "Hermes",
    lead: () => t("接上以后就能在 Agent 页和 Hermes 聊天；它要做危险的事时会先停下来问你。"),
  },
  {
    id: "skills",
    icon: Puzzle,
    group: agents,
    label: () => t("技能库"),
    has: () => ["aleph-resources", "Hermes", t("资源搜索"), t("制作技能"), t("自定义技能"), "ebook-library", t("电子书检索与整理"),
      t("分工制作"), t("创作中心"), t("小红书"), t("抖音"), t("哔哩哔哩"), "Bilibili", "TikTok"],
  },
  {
    id: "openclaw",
    icon: OpenClawLogo,
    group: agents,
    label: () => "OpenClaw",
    lead: () => t("接上以后就能在 Agent 页和 OpenClaw 聊天。它的对话接口不报告工具进度，也不能在 Aleph 里审批。"),
  },
  {
    id: "codex",
    icon: CodexLogo,
    group: agents,
    label: () => "Codex",
    lead: () => t("经 Aleph 节点和另一台机器上的 Codex 聊天：能看到它跑的命令和改的文件，能随时停下。"),
  },
  {
    id: "hostower",
    icon: HostowerLogo,
    group: agents,
    label: () => "Hostower",
    lead: () => t("看主机状态，也能接着聊 Hostower 里的会话。发过去的都照常由 Hostower 判级，Aleph 不能批准任何请求。"),
    has: () => [t("主机告警"), t("主机状态"), t("会话")],
  },
  {
    id: "account",
    icon: ShieldCheck,
    group: () => t("账号"),
    label: () => t("登录与设备"),
    lead: () => t("每次登录 30 天内有效。看到不认识的设备就让它退出，再换掉密码。"),
    has: () => ["Passkey", t("改密码"), t("换验证器"), t("恢复码"), t("动态码"), t("登录过的设备"), t("登录记录"), t("退出登录")],
  },
  {
    id: "credentials",
    icon: KeyRound,
    group: () => t("账号"),
    label: () => t("凭据管理"),
    lead: () => t("集中管理服务账号与密钥。每项连接单独授权。"),
    has: () => [t("图书账号"), t("OPDS 目录"), "API Key", t("阅读器密码"), t("发布账号"), t("小红书"), t("抖音"), t("哔哩哔哩"), "TikTok"],
  },
  {
    id: "backup",
    icon: Archive,
    group: () => t("账号"),
    label: () => t("备份和恢复"),
    lead: () => t("设置、进度、收藏、会话和记忆都能存成一份加密的文件。换服务器、装坏了，都能找回来。"),
    has: () => [t("导出备份"), t("从文件恢复"), t("自动传到 Lumibox")],
  },
  {
    id: "diagnostics",
    icon: Activity,
    group: () => t("账号"),
    label: () => t("连接诊断"),
    lead: () => t("出问题时先在这里查一遍。"),
    has: () => [t("转换好的视频"), t("缩小的封面"), t("磁盘剩余")],
  },
  { id: "update", icon: CircleArrowUp, group: () => t("账号"), label: () => t("更新") },
];
