import { Check } from "lucide-react";
import { characters, chooseCharacter, nameOf, useCharacter } from "../../companion/characters";
import { t } from "../../i18n";

const motifs = { sunny: "Claude", tide: "DeepSeek", frost: "ChatGPT", star: "Gemini" };
const portraits = import.meta.glob<string>("../../companion/assets/still/portrait-*.webp", { eager: true, query: "?url", import: "default" });

// 花芯和两层花瓣在 32 像素下也要能看出轮廓。花夹的缎带朝右下方。
function Sunflower() {
  return <svg className="cast-flower" aria-hidden viewBox="0 0 48 48">
    <rect width="48" height="48" rx="14" fill="#ffefd4" />
    <g transform="translate(22 21) rotate(-12)">
      <path d="M3 10 6 23l4-4 5 2-4-13 9 8 1-5 4-1-13-8" fill="#684055" />
      {Array.from({ length: 12 }, (_, i) => <path key={i} d="M0-18C5-16 5-10 0-5C-5-10-5-16 0-18" transform={`rotate(${i * 30})`} fill={i % 2 ? "#f6a315" : "#ffc31b"} />)}
      <circle r="8.7" fill="#b95c1d" /><circle r="7.4" fill="#69391e" />
      <path d="M-4-2q2-3 5-2.6" stroke="#dc9453" strokeWidth="2" strokeLinecap="round" fill="none" />
    </g>
  </svg>;
}

export function CharacterPicker() {
  const selected = useCharacter();
  const details = {
    sunny: t("头上别着向日葵的女孩"), tide: t("戴着海蓝发结的鲸尾女孩"),
    frost: t("银发紫眸的小白龙"), star: t("头戴星饰的异瞳猫耳女孩"),
  };
  return <div className="set-group cast-picker">
    <div className="set-row">
      {selected === "sunny" ? <Sunflower /> : <img className="cast-flower" alt="" src={portraits["../../companion/assets/still/portrait-" + selected + ".webp"]} />}
      <span className="row-text"><strong>{nameOf(selected)}</strong><span>{details[selected]}</span></span>
    </div>
    <div className="cast-options" role="group" aria-label={t("现在的角色")}>
      {characters.map((id) => <button key={id} type="button" aria-pressed={selected === id} onClick={() => chooseCharacter(id)}>
        <img alt="" src={portraits["../../companion/assets/still/portrait-" + id + ".webp"]} />
        <span>{nameOf(id)}</span>
        <small lang="en">{motifs[id]}</small>
        {selected === id && <i><Check size={12} strokeWidth={3} aria-hidden /></i>}
      </button>)}
    </div>
    <p>{t("在这台设备上切换角色。原有对话、记忆和聊天模型保持不变。")}</p>
  </div>;
}
