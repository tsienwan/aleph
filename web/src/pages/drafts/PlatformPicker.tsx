import { Check, ChevronsUpDown, Circle, CircleCheck, PanelsTopLeft, Plus } from "lucide-react";
import { useState } from "react";
import { CreatorLogo } from "../../components/CreatorLogo";
import { hasCreatorPage } from "../../creatorSites";
import { Sheet } from "../../components/Sheet";
import { Segments } from "../../components/ui";
import { PLATFORMS, platformName, videoPlatform, type Platform } from "../../draft";
import { isCustomPlatform } from "../../draftPlatforms";
import { t } from "../../i18n";
import { Menu, Option } from "../agent/Menu";
import { contentPlatforms } from "../../taskSkills";
import type { Channel } from "./stages";

function CustomPlatform({ value, taken = [], onChange }: {
  value?: Platform; taken?: Channel[]; onChange: (p: Channel) => void;
}) {
  const [name, setName] = useState(value && isCustomPlatform(value) ? platformName(value) : "");
  const [kind, setKind] = useState<"video" | "post">(value && videoPlatform(value) ? "video" : "post");
  const proposed = kind + ":" + name.trim();
  const duplicate = taken.some(k => platformName(k).toLowerCase() === name.trim().toLowerCase());
  const valid = isCustomPlatform(proposed) && !duplicate;
  return <div className="set-form draft-destination">
    <label className="field">
      <span>{t("平台名称")}</span>
      <input value={name} maxLength={32} onChange={e => setName(e.target.value)} aria-invalid={!!name && !valid} />
      {name && !valid && <small role="alert">{duplicate ? t("这个平台已选。") : t("以文字或数字开头，可用空格、点、短横线和下划线。")}</small>}
    </label>
    <Segments<"post" | "video"> value={kind} onChange={setKind}
      options={[{ key: "post", label: t("图文") }, { key: "video", label: t("视频脚本") }]} />
    <button type="button" className="btn btn-primary" disabled={!valid}
      onClick={() => { if (valid) onChange(proposed); }}>{t("完成")}</button>
  </div>;
}

// 已有成稿只允许选择一个平台。
export function PlatformPicker({ value, onChange }: { value?: Platform; onChange: (p: Channel) => void }) {
  const [editing, setEditing] = useState(false);
  const custom = !!value && isCustomPlatform(value);
  return <div className="draft-platform">
    <Menu row={t("平台")} label={t("平台")} value={value ? platformName(value) : t("选择平台")} icon={value && hasCreatorPage(value) ? <CreatorLogo platform={value} size={24} /> : <PanelsTopLeft size={17} aria-hidden />}>
      {close => <>
        {PLATFORMS.map(p => p === "other" ? null :
          <Option key={p} title={platformName(p)} on={p === value} hint={videoPlatform(p) ? t("视频脚本") : t("图文")}
            onPick={() => { onChange(p); close(); }} />)}
        <Option title={t("自定义平台")} hint={custom ? platformName(value) : undefined} on={custom}
          onPick={() => { close(); setEditing(true); }} />
      </>}
    </Menu>
    {editing && <Sheet title={t("自定义平台")} quiet keep onClose={() => setEditing(false)}>
      <CustomPlatform value={value} onChange={p => { onChange(p); setEditing(false); }} />
    </Sheet>}
  </div>;
}

// 切换清单时先在弹层内预选，取消不修改当前项目。
export function ProductionPicker({ value, onChange }: { value: Channel[]; onChange: (p: Channel[]) => void }) {
  const [list, setList] = useState<Channel[] | null>(null);
  const [editing, setEditing] = useState(false);
  const label = value.length > 1 ? t("{n} 个平台", { n: value.length }) : value.length ? platformName(value[0]) : t("选择平台");
  const options = [...new Set<Channel>([...contentPlatforms, ...value, ...(list ?? [])])];
  const close = () => { setList(null); setEditing(false); };
  return <div className="draft-platform">
    <div className="mpick-row">
      <button type="button" className="mpick-btn" aria-label={t("选择平台") + " · " + label} aria-haspopup="dialog" onClick={() => setList(value)}>
        <PanelsTopLeft size={17} aria-hidden /><span className="mpick-what">{t("平台")}</span>
        <span className="ellipsis">{label}</span><ChevronsUpDown size={16} aria-hidden />
      </button>
    </div>
    {list && <Sheet title={editing ? t("自定义平台") : t("选择平台")} quiet keep
      onClose={() => editing ? setEditing(false) : close()}>
      {editing ? <CustomPlatform taken={list} onChange={p => { setList([...list, p]); setEditing(false); }} /> :
        <div className="make-select">
          <div className="make-options">
            {options.map(p => {
              const on = list.includes(p);
              return <button key={p} type="button" aria-pressed={on} disabled={!on && list.length >= 8}
                onClick={() => setList(on ? list.filter(k => k !== p) : [...list, p])}>
                {on ? <CircleCheck size={18} aria-hidden /> : <Circle size={18} aria-hidden />}
                <span>{platformName(p)}<small>{videoPlatform(p) ? t("视频脚本") : t("图文")}</small></span>
              </button>;
            })}
          </div>
          <button type="button" className="link" disabled={list.length >= 8} onClick={() => setEditing(true)}>
            <Plus size={17} aria-hidden />{t("自定义平台")}
          </button>
          <p className="set-note">{t("最多选 8 个平台。共用选题和设计，分开改编、审核与确认发布。")}</p>
          <button type="button" className="btn btn-primary" disabled={!list.length} onClick={() => { onChange(list); close(); }}>
            <Check size={17} aria-hidden />{t("完成")}
          </button>
        </div>}
    </Sheet>}
  </div>;
}
