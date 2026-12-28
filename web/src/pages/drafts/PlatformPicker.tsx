import { PanelsTopLeft } from "lucide-react";
import { useState } from "react";
import { Sheet } from "../../components/Sheet";
import { Segments } from "../../components/ui";
import { PLATFORMS, platformName, videoPlatform, type Platform } from "../../draft";
import { isCustomPlatform } from "../../draftPlatforms";
import { t } from "../../i18n";
import { Menu, Option } from "../agent/Menu";
import type { Channel } from "./stages";

// 未指定平台的旧草稿仍按“其他平台”打开。新分工必须明确目标和内容形式。
export function PlatformPicker({ value, onChange }: { value: Platform; onChange: (p: Channel) => void }) {
  const [editing, setEditing] = useState(false);
  const [name, setName] = useState("");
  const [kind, setKind] = useState<"video" | "post">("post");
  const custom = isCustomPlatform(value);
  const proposed = kind + ":" + name.trim();
  const valid = isCustomPlatform(proposed);
  return <div className="draft-platform">
    <Menu row={t("平台")} label={t("平台")} value={platformName(value)} icon={<PanelsTopLeft size={17} aria-hidden />}>
      {close => <>
        {PLATFORMS.map(p => p === "other" ? null :
          <Option key={p} title={platformName(p)} on={p === value} hint={videoPlatform(p) ? t("视频脚本") : t("图文")}
            onPick={() => { onChange(p); close(); }} />)}
        <Option title={t("自定义平台")} hint={custom ? platformName(value) : undefined} on={custom}
          onPick={() => {
            setName(custom ? platformName(value) : "");
            setKind(videoPlatform(value) ? "video" : "post");
            close();
            setEditing(true);
          }} />
      </>}
    </Menu>
    {editing && <Sheet title={t("自定义平台")} quiet keep onClose={() => setEditing(false)}>
      <div className="set-form draft-destination">
        <label className="field">
          <span>{t("平台名称")}</span>
          <input value={name} maxLength={32} onChange={e => setName(e.target.value)} aria-invalid={!!name && !valid} />
          {name && !valid && <small role="alert">{t("以文字或数字开头，可用空格、点、短横线和下划线。")}</small>}
        </label>
        <Segments<"post" | "video"> value={kind} onChange={setKind}
          options={[{ key: "post", label: t("图文") }, { key: "video", label: t("视频脚本") }]} />
        <button type="button" className="btn btn-primary" disabled={!valid}
          onClick={() => { if (valid) { onChange(proposed); setEditing(false); } }}>{t("完成")}</button>
      </div>
    </Sheet>}
  </div>;
}
