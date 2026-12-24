import bailianURL from "../assets/brands/bailian.svg?inline";
import deepseekURL from "../assets/brands/deepseek.svg?inline";
import openaiURL from "../assets/brands/openai.svg?inline";
import zhipuURL from "../assets/brands/zhipu.svg?inline";
import { box, cls } from "./Logos";
import type { Props } from "./Logos";

// 角色的模型从哪家接：这几家的标志，规矩和 Logos.tsx 里的一样（原图、不改颜色、只用来标明是哪一家）。
// DeepSeek 来自 Simple Icons（CC0），另外三个来自 lobehub/lobe-icons（MIT，Copyright (c) 2023 LobeHub），都和官网现在用的对照过。
// 智谱用的是现在的“Z”，不是以前的蓝色圆点；它笔画粗，四周多留了一圈白，和别家放在一起才一样大。
// 写进脚本里、不另外下载：选模型的弹窗一打开就有，不会先空一下。所以单独一个文件，只跟着设置页走，不进首屏。
const logo = (src: string, mono = false) =>
  function VendorLogo({ size, className }: Props) {
    return <img className={cls(mono ? "logo logo-mono" : "logo", className)} style={box(size)} src={src} alt="" draggable={false} aria-hidden />;
  };

export const BailianLogo = logo(bailianURL);
export const DeepSeekLogo = logo(deepseekURL);
export const OpenAILogo = logo(openaiURL, true);
export const ZhipuLogo = logo(zhipuURL, true);
