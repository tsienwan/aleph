import type { Character } from "./characters";
import modelURL from "./assets/sunny.glb?url";
import mainURL from "./assets/moves-main.bin?url";
import moreURL from "./assets/moves-more.bin?url";
import leftURL from "./assets/still/edge-left.webp?url";
import rightURL from "./assets/still/edge-right.webp?url";
import standURL from "./assets/still/stand.webp?url";

// 小葵要下载的文件。和她的脚本（sunny.ts、three.js）分开放，这样脚本和模型能同时下，不用排队。
// 模型和先要用的几个动作到了她就出来，其余动作随后再下。优先级放低，不和页面自己的封面、内容抢。

const load = (url: string) => fetch(url, { priority: "low" } as RequestInit).then((r) => (r.ok ? r.arrayBuffer() : Promise.reject(new Error(`${r.status}`))));

export const modelFile = () => load(modelURL);
export const mainMoves = () => load(mainURL);
export const moreMoves = () => load(moreURL);

// 模型还没到时先放一张静态图（几 KB）占住她的位置。图是 220×210 的画布截下来的：身高 96，脚底在正中间、离底边 44。
const base: Record<string, string | undefined> = { stand: standURL, "edge-left": leftURL, "edge-right": rightURL };
const costumes = import.meta.glob<string>("./assets/still/*-*.webp", { eager: true, query: "?url", import: "default" });
export function still(id: Character, pose: string) {
  return id === "sunny" ? base[pose] : costumes["./assets/still/" + id + "-" + pose + ".webp"];
}
export const STILL = { w: 220, h: 210, ground: 44, tall: 96 };
