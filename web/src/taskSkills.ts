import { directBook, type BookLookup } from "./bookIntent.ts";
import { platformsOf, PLATFORMS, type BuiltinPlatform } from "./draftPlatforms.ts";
import { skillCommand, type CustomSkill } from "./skillCredentials.ts";

export type ContentPlatform = Exclude<BuiltinPlatform, "other">;
export const contentPlatforms = PLATFORMS.filter(p => p !== "other");
export const contentSkillId = (p: ContentPlatform) => ("create-" + p) as `create-${ContentPlatform}`;

export type ChatSkill =
  | { id: "custom"; name: string }
  | { id: "ebook-library"; lookup: BookLookup }
  | { id: "aleph-skill-creator"; request: string }
  | { id: "aleph-production"; platforms: ContentPlatform[] }
  | { id: ReturnType<typeof contentSkillId>; platform: ContentPlatform };
export type ResolvedSkill = Exclude<ChatSkill, { id: "custom" }> | { id: "custom"; saved: CustomSkill };

// 指明名称才查找保存的文本技能。保留原始名称，避免符号归一化后调用同名的另一项。
const named = /^(?:(?:请|請|帮我|幫我|麻烦|麻煩)\s*)*(?:使用|用|调用|調用|运行|執行|执行|use\b|apply\b|utilise\b|verwende\b)\s*(技能|(?:the )?skill|la compétence|die Fähigkeit)?\s*(?:「([^「」\n]{1,48})」|“([^“”\n]{1,48})”|"([^"\n]{1,48})")\s*(技能|skill)?\s*[：:,，]?\s*([^\n]*)/iu;
const namedLocal = /^「([^「」\n]{1,48})」\s*(?:のスキルを使って|스킬을 사용해서)\s*[、，:]?\s*(.*)/u;
const createSkill = /^(?:(?:请|請|帮我|幫我|帮忙|幫忙|给我|給我|我想|我要|麻烦|麻煩)\s*)*(?:(?:制作|创建|建立|新建|新增|编写|设计|生成|做|写|製作|編寫|設計|寫)\s*(?:一?[个個项項套款])?\s*(?:可复用的?|可重用的?|自定义|自訂|新|Aleph\s*|[^。！？?\n]{1,80}的)?技能(?:\s*[，,：:]\s*|\s+|(?=用来|用來|用于|可以|帮我|幫我|能|$))|(?:create|make|build)\s+(?:a\s+)?(?:new\s+)?skill\b[ ,:]*)/iu;
const discussing = /请教|比如|例如|举例|示例|教我|怎么|怎麼|如何|为什么|為什麼|为啥|是什么|是什麼|是否|哪个|哪個|教程|告诉我|告訴我|可以吗|可以嗎|区别|差異|(?:不要|不需要|不必|不用|别|別|无需|無需|禁止|暂不|先不|不想|不打算|不准备|没有|沒有|停止|取消|拒绝|不(?=写|做|制作|分工))(?!\s*(?:发布|發佈|發表|发出|上传|上傳))|\b(?:how|why|what|explain|example|never|don['’]t|do not|stop|cancel|wrote)\b/iu;
const mention = /^(?:(?:请|帮我|给我|麻烦你|你|先)\s*)*(?:翻译|翻譯|转述|引用|重述|解释|分析|评价|总结|复述|检查|提炼|只讨论|整理要点|讲讲|看看|转发给|研究)|(?:写|做|制作)(?:了|过|過|完了)|(?:昨天|刚才|曾经|之前).{0,6}(?:做|写)的|^(?:please\s+)?(?:translate|summari[sz]e|review|check|quote)\b/iu;
const writing = /创作|製作|制作|撰写|生成|编写|策划|写|寫|做|拟一|擬一|出一|来一|來一|准备一|拍一|改成|改写为|改编|改寫|整理成|设计|剪一|作って|書いて|作成して|작성해|만들어|(?:^|\s)(?:draft|write|prepare|generate|create|produce|make|rewrite|rédige|écris|crée|erstelle|schreib[e]?)\b/iu;
const deliverable = /文案|稿|文章|帖子|贴文|貼文|推文|图文|圖文|笔记|筆記|脚本|腳本|口播|分镜|分鏡|视频|影片|視頻|短片|标题|標題|内容|內容|种草|探店|攻略|开箱|测评|一[篇条條则則支期]|台本|投稿|動画|대본|영상|게시물|\b(?:captions?|posts?|scripts?|stories|story|videos?|vidéos?|shorts?|Beiträge?|Skript)\b/iu;
const shortPost = /(?:做|写|来|出|制作)(?:一?[个個条條篇])\s*(?:小[红紅][书書]|抖音|B站|哔哩哔哩|TikTok)\s*(?:[，,:：。！]|$)/iu;
const collaborate = /分工|协同(?:制作|创作)|(?:多人|团队|几个助手|多个助手|多智能体|几个智能体|多个智能体|多\s*agents?)(?:一起|协作|合作|联手)|(?:一起|协作|合作)(?:制作|创作|写|做)|(?:合作|協作)製作|チームで|협업|\b(?:as a team|team up|collaborate|collaborative|en équipe|im Team)\b/iu;

function withoutAddress(raw: string, name?: string) {
  const text = raw.trim();
  if (!name || !text.startsWith(name)) return text;
  return /^[，,：:\s]/u.test(text.slice(name.length)) ? text.slice(name.length).replace(/^[，,：:\s]+/u, "") : text;
}

// 只在用户发消息时解析。分工传图需另行确认，群聊不改写，回复、历史和重试不重新匹配。
export function selectChatSkill(raw: string, context: { name?: string; group?: boolean; files?: boolean; images?: boolean } = {}): ChatSkill | undefined {
  if (context.group) return;
  const text = withoutAddress(raw, context.name);
  if (!text || text.includes("```") || text.length > 12000) return;
  const use = named.exec(text);
  const local = namedLocal.exec(text);
  if ((use && (use[1] || use[5])) || local) {
    const name = (local?.[1] ?? use?.[2] ?? use?.[3] ?? use?.[4])?.trim();
    const body = local?.[2] ?? use?.[6] ?? "";
    if (name && !/^(?:怎么|如何|能否|可以吗|是什么|有没有|会不会|后会|吗)/u.test(body)) return { id: "custom", name };
    return;
  }
  if (!context.files) {
    const slash = skillCommand(text);
    if (slash !== null) return { id: "aleph-skill-creator", request: slash };
    if (createSkill.test(text) && !/[?？吗]\s*$/u.test(text)) return { id: "aleph-skill-creator", request: text };
  }
  // 引号内的书名和示范文案不作指令。仅凭平台名不能触发创作或分发。
  const first = text.split(/[\r\n]/u, 1)[0];
  // 多行素材中只把开头的要求当指令。没有明确的开头就交回普通对话。
  if (first !== text && !/^(?:请|請|帮我|幫我|给我|我想|能否|能不能|可以|写|制作|分工|创作|做|write\b|please\b|as a team\b)/iu.test(first)) return;
  const command = first.normalize("NFKC").replace(/《[^《》]*》|「[^「」]*」|“[^“”]*”|"[^"]*"/gu, " ");
  const team = collaborate.test(command);
  // 只把目标平台算作版本。参考对象、原稿来源和禁止分发的平台不计入。
  const target = command.replace(/(?:参考|參考|借鉴|借鑑|仿照|模仿|效仿|像|参考自|参照|参考一下|\binspired by\b|\breferencing\b)[^，。！；,\n]*/giu, "")
    .replace(/(?:将|把|用|从|從)[^，。！；,\n]{0,48}?(?=(?:改写为|改成|改编成|改寫成|转换成|整理成|搬到|发布到|发到))/gu, "");
  const platforms = platformsOf(target);
  const platform = platforms.length === 1 ? platforms[0] : undefined;
  const variants = /(?:按|基于|根据|用|照着)?(?:上述|以上|上文|前面|刚才|上面|这些|这份)(?:的|这份|素材|内容|文案|设计|方案|原稿|图片|资料|，|,|\s){0,6}(?:分别|分开|同时)?(?:出|做|写|改|制作)(?:成|为)?(?:[二两三四五六七八2-8]个?|多平台|多个)(?:版本|版|平台)/u.test(command);
  const multiple = variants || platforms.length > 1 ||
    /一稿多发|多(?:个)?平台(?:创作|分发|制作|改编|发布)|(?:分发|发布|发|改编)(?:到|至|给|成)多(?:个)?平台/u.test(command);
  const distribute = /一稿多发|(?:多平台|分别|同时|同步|一起)?(?:分发|发布|投放|发到|上传)(?:到|至|在|给)?/u.test(command);
  const polite = /^(?:你)?(?:能不能|可不可以|可以|能|能否)\s*(?:请你|帮我|幫我|给我|替我)|^(?:can|could|would) you\b/iu.test(command);
  const write = writing.test(command) && (deliverable.test(command) || shortPost.test(command) || team && platform || multiple && /做|制作|创作|改编/u.test(command));
  if (variants || (write && (team || platform || multiple)) || (multiple && distribute)) {
    if (discussing.test(command.replace(/分[别別]/gu, "")) || mention.test(command) || !polite && /[?？吗]\s*$/u.test(command)) return;
    if (!write && /(?:不|未经确认不|不要|无需|暂不|别|停止|取消)(?:发布|分发|发到|投放|上传)/u.test(command.replace(/分[别別]/gu, ""))) return;
    if (team || multiple) {
      if ((context.files && !context.images) || [...text].length > 2000 || /还是|区别|对比|只写|只做|不发(?:给|到|在|小红书|抖音)|仅发|而非|不要发(?:给|到|在|小红书|抖音)|例如|或者|二选一|\b(?:versus|or|instead of)\b/iu.test(command)) return;
      return { id: "aleph-production", platforms };
    }
    if (platform) return { id: contentSkillId(platform), platform };
  }
  if (!context.files) {
    const lookup = directBook(text);
    if (lookup) return { id: "ebook-library", lookup };
  }
}
