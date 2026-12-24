// 小葵让开表单的检查：构建时用 Node 直接跑。数字是新建智能体页在几种窗口里量出来的。
import { aside } from "../src/companion/spot.ts";

let fail = 0;
const eq = (name: string, got: unknown, want: unknown) => {
  if (got !== want) { fail++; console.log("FAIL", name, "\n  got ", got, "\n  want", want); } else console.log("ok  ", name);
};
const look = { left: 568, right: 804, bottom: 596 };
const form = { left: 844, right: 1256, bottom: 725 };
const at = (x: number, H: number, f = form, l = look) => aside(x, H - 10, 43, 120, f, l);

eq("1280×800：站在右下角会压住模型那几行，站到左边一栏下面", at(1229, 800), 686);
eq("1366×633：左边下面也没地方，从屏幕边探头", at(1315, 633, { left: 871, right: 1315, bottom: 725 }, { left: 595, right: 831, bottom: 596 }), null);
eq("1440×900：表单下面空着，不用让", at(1389, 900, { left: 884, right: 1328, bottom: 725 }, { left: 608, right: 844, bottom: 596 }), 1389);
eq("1440×900：介绍写长了，表单伸到她那里就让", at(1350, 900, { left: 884, right: 1328, bottom: 876 }, { left: 608, right: 844, bottom: 596 }), 726);
eq("1920×950：她在表单外面，不用让", at(1869, 950, { left: 992, right: 1436, bottom: 926 }, { left: 716, right: 952, bottom: 596 }), 1869);
eq("自己拖到了左边：不动", at(154, 800), 154);
eq("刚好挨着那一栏：不动", at(801, 800), 801);

if (fail) { console.log(`${fail} 处不对`); process.exit(1); }
