import { Check, Circle, Quote } from "lucide-react";
import { useState } from "react";
import type { Attachment, ChatMessage, HoTurn } from "../../api";
import { Sheet } from "../../components/Sheet";
import { t } from "../../i18n";
import { stateKind } from "../agent/hochat";
import { fileURL, isImage, MAX_FILES } from "../agent/Messages";
import type { Material, Project } from "./stages";

// 仅在原窗口显示最近的候选文字和用户主动上传的图片。工具结果、思考、附件地址和整段历史均不交接。
export function recentMaterials(messages?: ChatMessage[], turns?: HoTurn[]): Material[] {
  const recent: Material[] = [];
  const add = (text: string, images: Attachment[] = []) => {
    const safe = text.includes("```") ? "" : text.trim();
    if (safe || images.length) recent.push({ text: safe, images });
  };
  if (turns) {
    for (const turn of turns.slice(-5)) {
      if (turn.auto || turn.proactive) continue;
      add(turn.text);
      for (const reply of turn.replies) if (stateKind(reply.state) === "ok") add(reply.text);
    }
  } else {
    for (const m of messages?.slice(-10) ?? []) {
      if (m.proactive || m.error) continue;
      if (m.role === "user")
        add(
          m.text,
          m.files?.filter((f) => isImage(f.type)),
        );
      else if (m.state === "completed") add(m.text);
    }
  }
  return recent.slice(-5).reverse();
}

export function ProductionMaterials({ project, choices, change }: { project: Project; choices: Material[]; change: (p: Project) => void }) {
  const [open, setOpen] = useState(false);
  const [index, setIndex] = useState(-1);
  const [quote, setQuote] = useState("");
  const [images, setImages] = useState<Attachment[]>([]);
  const brief = [project.brief.trim(), quote.trim()].filter(Boolean).join("\n\n");
  const remaining = 2000 - [...brief].length;
  const possible = new Map([...project.images, ...choices.flatMap((x) => x.images)].map((f) => [f.id, f]));
  const over = images.length > MAX_FILES || images.reduce((n, f) => n + f.size, 0) > 6 * 1024 * 1024;
  const edit = (i: number) => {
    setIndex(i);
    setQuote(choices[i]?.text ?? "");
  };
  return (
    <div className="make-materials">
      <button
        type="button"
        className="link"
        onClick={() => {
          edit(-1);
          setImages(project.images);
          setOpen(true);
        }}
      >
        <Quote size={15} aria-hidden />
        {t("引用上文")}
      </button>
      {open && (
        <Sheet title={t("引用上文")} keep onClose={() => setOpen(false)}>
          <div className="make-select">
            <p className="set-note">{t("选中的文字会追加到共用需求。参考图只发给第一步的助手。")}</p>
            <div className="make-quotes">
              {choices.map(
                (m, i) =>
                  m.text && (
                    <button type="button" key={i} aria-pressed={index === i} onClick={() => edit(index === i ? -1 : i)}>
                      {index === i ? <Check size={16} aria-hidden /> : <Circle size={16} aria-hidden />}
                      <span dir="auto">{m.text.slice(0, 240)}</span>
                    </button>
                  ),
              )}
            </div>
            {index !== -1 && (
              <>
                <textarea className="make-notes" aria-label={t("引用上文")} value={quote} rows={4} onChange={(e) => setQuote(e.target.value)} />
                <small className={remaining < 0 ? "draft-over" : "set-note"}>{2000 - remaining} / 2000</small>
              </>
            )}
            {!!possible.size && (
              <div className="make-images">
                {[...possible.values()].map((f) => {
                  const has = images.some((x) => x.id === f.id);
                  return (
                    <button
                      key={f.id}
                      type="button"
                      aria-label={f.name}
                      title={f.name}
                      aria-pressed={has}
                      onClick={() => setImages(has ? images.filter((x) => x.id !== f.id) : [...images, f])}
                    >
                      <img loading="lazy" src={fileURL(f.id)} alt={f.name} />
                      {has && <Check size={17} aria-hidden />}
                    </button>
                  );
                })}
              </div>
            )}
            {over && (
              <small role="alert" className="draft-over">
                {t("参考图最多 10 张，共 6 MiB。")}
              </small>
            )}
            <button
              type="button"
              className="btn btn-primary"
              disabled={over || remaining < 0 || !brief}
              onClick={() => {
                change({ ...project, images, brief });
                setOpen(false);
              }}
            >
              {t("确认")}
            </button>
          </div>
        </Sheet>
      )}
    </div>
  );
}
