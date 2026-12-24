import type { IconType } from "../../components/Logos";
import { BailianLogo, DeepSeekLogo, OpenAILogo, ZhipuLogo } from "../../components/VendorLogos";
import { k } from "../../i18n";

// 角色的模型从哪家接：聊天用的和看漫画用的两个弹窗共用这一份。价格是 2026-12 在官网查的，只用来预填，界面上的说明里不写；
// OpenAI 按 1 美元合 7 元算，DeepSeek 平时是这里的一半，按高峰价填，免得每天的上限算少了。
export interface Vendor {
  id: string;
  name: string; // 没有译文的（OpenAI）原样显示
  icon: IconType;
  model: string;
  sees: boolean; // 这个模型也能看图
  tip: string; // 点进去以后说的：密钥去哪里创建、有什么要求
  url: string; // 百炼的地址里带业务空间编号和地域，由 bailianURL 拼
  price: [number, number]; // 每百万 token 多少元，输入和输出
}

export const vendors: Vendor[] = [
  { id: "bailian", name: k("阿里云百炼"), icon: BailianLogo, model: "qwen-flash-character", sees: false, tip: k("到百炼的控制台创建密钥。密钥和业务空间编号要属于同一个地域。"), url: "", price: [0.25, 1.5] },
  { id: "openai", name: "OpenAI", icon: OpenAILogo, model: "gpt-6-luna", sees: true, tip: k("到 OpenAI 的开发者平台创建密钥。Aleph 所在的服务器要在 OpenAI 支持的地区。"), url: "https://api.openai.com/v1", price: [0.7, 3.5] },
  { id: "deepseek", name: "DeepSeek", icon: DeepSeekLogo, model: "deepseek-flash", sees: true, tip: k("到 DeepSeek 的开放平台创建密钥。"), url: "https://api.deepseek.com", price: [2, 8] },
  { id: "zhipu", name: k("智谱"), icon: ZhipuLogo, model: "glm-4.6v-flash", sees: true, tip: k("到智谱的开放平台创建密钥。同时只能处理很少的请求，忙的时候会慢一些。"), url: "https://open.bigmodel.cn/api/paas/v4", price: [0, 0] },
];

export const otherTip = k("填纯模型接口（/chat/completions），不要填能动工具的 Agent 接口。");

export type Region = "us-east-1" | "cn-beijing";
export const regions: { key: Region; label: string }[] = [
  { key: "us-east-1", label: k("美国") },
  { key: "cn-beijing", label: k("北京") },
];
export const bailianURL = (space: string, region: Region) => `https://${space}.${region}.maas.aliyuncs.com/compatible-mode/v1`;

// priced 是预填的价格，没有就空着。
export const priced = (v: Vendor) => ({ in: v.price[0] ? String(v.price[0]) : "", out: v.price[1] ? String(v.price[1]) : "" });
