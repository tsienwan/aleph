import { useState } from "react";
import { Sheet } from "../../components/Sheet";
import { SkillLogo } from "../../components/SkillLogo";
import { useHosts } from "../../hosts";
import { t } from "../../i18n";
import { visibleServices } from "../../skillCredentials";
import { serviceName } from "../settings/SkillServices";

// 制作技能本身是一个内置文本技能。只传给智能体公开的类型名和用户的需求，不读取连接或授权。
export function creatorPrompt(request: string, hosts: boolean) {
  return [
    t("请为 Aleph 制作一个可复用的文本技能。只写草稿，不调用工具，不执行任务，不包含凭据或脚本。需求不清楚时先问我。"),
    t("只返回一个 aleph-skill 代码块，内容是 JSON。名称最多 48 字，简介 180 字，步骤和注意事项 8000 字。requires 仅列必需的服务标识，无需服务时留空。可选服务如下。"),
    visibleServices(hosts).map(id => id + " (" + serviceName(id) + ")").join(", "),
    t("请勿在技能中写入密码或密钥。图书账号只用于检查目录。"),
    "```aleph-skill",
    JSON.stringify({ name: t("技能名称"), description: t("简介"), instructions: t("使用说明"), requires: [] }),
    "```",
    "", t("我的需求"), request.trim(),
  ].join("\n");
}

interface CreatorProps {
  request?: string;
  onFill: (text: string) => void;
  onClose: () => void;
  manual?: () => void;
}

export function SkillCreator({ request = "", onFill, onClose, manual }: CreatorProps) {
  const [value, setValue] = useState(request);
  const hosts = useHosts();
  return <Sheet title={t("制作技能")} sub={t("内置技能")} icon={<SkillLogo id="aleph-skill-creator" />} quiet keep onClose={onClose}>
    <div className="set-form skill-form">
      <label className="field">
        <span>{t("你希望技能做什么？")}</span>
        <textarea rows={5} maxLength={2000} value={value} onChange={e => setValue(e.target.value)}
          placeholder={t("例如，每周按主题整理我的读书笔记，列出待办。")} />
      </label>
      <p className="set-note">{t("先填入对话，检查后再发送。请勿填写密码或密钥。")}</p>
      {value.length > 2000 && <p className="form-error" role="alert">{t("一条消息最多 {n} 字", { n: 2000 })}</p>}
      <div className="skill-buttons">
        {manual && <button type="button" className="btn btn-soft" onClick={manual}>{t("手动创建")}</button>}
        <button type="button" className="btn btn-primary" disabled={!value.trim() || value.length > 2000} onClick={() => onFill(creatorPrompt(value, hosts))}>{t("填入对话")}</button>
      </div>
      {manual && <p className="set-note">{t("在对话中输入 /skill 也能制作技能。")}</p>}
    </div>
  </Sheet>;
}
