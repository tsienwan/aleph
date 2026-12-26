// 小葵自己说的话。原文即键（k 标出来，说的时候再用 t 翻译），译文在 locales/ 里，七种语言都要有。
// 人设：精神好、有点小迷糊、容易被小事吸引。4–14 个字；少用语气词和感叹号；不叫“主人”、不卖萌、不评价你；
// 不读对话内容、不报工具和数字、不替 Agent 宣称做成了什么。
import { k } from "../i18n";
import type { Tone } from "./voice";

export interface Said {
  key: string;
  tone?: Tone;
  topic?: Topic; // 说完以后她“刚才在做的事”：戳她时按这个接话
}

// 她刚才在做什么：戳她时会接着这件事说
export type Topic = "petals" | "song" | "sleep" | "sit" | "run" | "half" | "walk" | "held";

const s = (key: string, tone?: Tone, topic?: Topic): Said => ({ key, tone, topic });

export const LINES = {
  // 第一次见面（挥着手说）
  intro: [s(k("我叫{name}，记住啦？"), "happy"), s(k("你好，我是{name}！"), "happy")],
  // 当天第一次见面，按时段（空对话页上方已经有“早上好”这类问候，那里改用 greetPlain）
  morning: [s(k("早呀，今天也见面了。"), "happy"), s(k("我已经醒啦。"))],
  noon: [s(k("中午啦，我在这儿。"))],
  afternoon: [s(k("下午好，我在这儿。"))],
  evening: [s(k("晚上好。"))],
  night: [s(k("我小声一点。")), s(k("这么晚，还醒着呀。"))],
  greetPlain: [s(k("今天也见面了。"), "happy"), s(k("我在这儿呢。"))],
  // 隔了几个小时回来 / 隔了几天回来
  back: [s(k("回来啦。"), "happy"), s(k("又见面了。"), "happy")],
  longBack: [s(k("好久不见！"), "happy"), s(k("还记得我吗？"))],
  // 一轮等了很久（不推断难度，只是陪着）
  wait: [s(k("我陪你等一会儿。")), s(k("嗯……还在想。")), s(k("我也在琢磨呢。"), undefined, "half")],
  // 需要你批准（中性，不引导你点哪个）
  ask: [s(k("这里要你决定。")), s(k("这一步，听你的。"))],
  // 等了很久终于答完（不说“搞定”：答完不等于事情办成了）
  longDone: [s(k("等到啦！"), "happy")],
  // 戳她：第一下、连戳第二下、第三下；再多就只有动作
  poke1: [s(k("嗯？")), s(k("叫我吗？")), s(k("我在呢。")), s(k("吓我一跳！"), "happy")],
  poke2: [s(k("又来？")), s(k("我看见你了。"), "happy"), s(k("是你呀。"), "happy")],
  poke3: [s(k("我可要躲了。")), s(k("好啦，好啦。"), "happy"), s(k("再戳就……嗯……"))],
  // 戳她时，接着她刚才在做的事说
  pokeAfter: {
    petals: [s(k("又得重数了。"))],
    song: [s(k("唱到哪儿了？"))],
    sleep: [s(k("我没睡着！"))],
    sit: [s(k("我才刚坐下。"))],
    run: [s(k("差点没站稳。"))],
    half: [s(k("啊，忘光了！"), "happy")],
    walk: [s(k("我正要过去呢。"))],
    held: [s(k("还想拎我呀？")), s(k("我才刚站好。"))],
  } as Record<Topic, Said[]>,
  // 空闲时的碎碎念，按她正在做的小动作分
  muse: [
    s(k("一片，两片，三片……"), undefined, "petals"),
    s(k("向日葵会做梦吗？")),
    s(k("我刚才好像……"), undefined, "half"),
    s(k("云是不是也会迷路？")),
  ],
  museDone: [s(k("咦，刚数到哪儿了？"))], // 数花瓣的托腮结束时
  stand: [
    s(k("我的花歪了吗？")),
    s(k("花瓣好像又数多了。"), "happy"),
    s(k("今天想吃点甜的。")),
    s(k("要是能坐在云上……")),
  ],
  arrive: [s(k("还是这边好。"), "happy"), s(k("就这边吧。"))],
  ranArrive: [s(k("刚才那步迈大了。"), undefined, "run")],
  hum: [s(k("哼，哼哼……"), "happy", "song"), s("♪", "happy", "song")],
  sit: [s(k("这儿坐着还挺舒服。"), "happy", "sit"), s(k("脚晃起来就停不下。"), undefined, "sit"), s(k("今天也带着它。"), undefined, "sit")],
  // 外面的天气（要在设置里选过地方才知道）
  skyRain: [s(k("外面在下雨呢。")), s(k("听，雨点的声音。"))],
  skySoon: [s(k("今天好像会下雨。")), s(k("出门记得带伞呀。"))],
  skySnow: [s(k("外面下雪啦！"), "happy"), s(k("雪花会不会怕热？"))],
  skyThunder: [s(k("打雷了……我不怕。")), s(k("刚才那声好响。"))],
  skyHot: [s(k("今天好热，记得喝水。")), s(k("叶子都要晒蔫了。"))],
  skyCold: [s(k("外面好冷呀。")), s(k("出门多穿一点。"))],
  skyFog: [s(k("外面雾蒙蒙的。"))],
  skyCloudy: [s(k("今天的云好多。"))],
  skyClear: [s(k("今天太阳真好。"), "happy"), s(k("好天气，想晒太阳。"), "happy")],
  skyNight: [s(k("今晚看得见星星吧。"))],
  yawned: [s(k("我才没打瞌睡。"), "sleepy", "sleep")],
  // 被拎起来：闹腾、老实、吓一跳各说各的；拎得久了可能再说一句
  heldFuss: [s(k("放我下来嘛。"), "sad"), s(k("怎么还没到呀。")), s(k("脚够不着了。"))],
  heldGood: [s(k("要去哪里呀？")), s(k("上面看得好远。"), "happy"), s(k("我自己会走的。"))],
  heldScare: [s(k("咦，地呢？")), s(k("等、等一下！")), s(k("又来啦？"))],
  heldLong: [s(k("那我歇会儿。"), "sleepy"), s(k("你拎着吧。"), "sleepy"), s(k("好像有点晕。"), "sleepy")],
  landed: [s(k("踩到啦。"), "happy"), s(k("到啦。"), "happy")],
};

export type Pool = Exclude<keyof typeof LINES, "pokeAfter">;
