import { Check } from "lucide-react";
import { characters, chooseCharacter, nameOf, useCharacter } from "../../companion/characters";
import { t } from "../../i18n";

const motifs = { sunny: "Claude", tide: "DeepSeek", frost: "ChatGPT", star: "Gemini" };
const portraits = import.meta.glob<string>("../../companion/assets/still/portrait-*.webp", { eager: true, query: "?url", import: "default" });

export function CharacterPicker() {
  const selected = useCharacter();
  return <div className="set-group cast-picker">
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
