// 要不要显示主机：设置里的一个开关，存在后端，所有设备一样。关着时页签、Hostower 的设置、告警和审批提醒都收起来。
// 部署时用 -no-hosts 禁用的，连这个开关也不出现，后端也不让连 Hostower。
import { createContext, useContext } from "react";
import { authChanged, send } from "./api";
import type { Host } from "./api";

export type HostsMode = "on" | "off" | "never";
export const HostsShown = createContext<HostsMode>("off");
export const useHosts = () => useContext(HostsShown) === "on";
export const useHostsAllowed = () => useContext(HostsShown) !== "never";

// hostLabel 是一台主机给人看的名字：在 Hostower 里起过别名就是别名，没有就是真名。会话里的助手见 hochat.ts 的 hostName。
export const hostLabel = (h: Pick<Host, "name" | "alias">) => h.alias || h.name;

export async function showHosts(on: boolean) {
  await send("PUT", "/settings/hosts", { on });
  window.dispatchEvent(new Event(authChanged)); // 重新读一次启动信息，页签和设置跟着变
}
