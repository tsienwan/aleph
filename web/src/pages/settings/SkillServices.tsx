import { ChevronRight, KeyRound } from "lucide-react";
import { Link } from "react-router-dom";
import { t } from "../../i18n";
import { builtinRequirements, isCustomCredential, type CredentialId, type CredentialRecord, type CustomSkill } from "../../skillCredentials";
import type { Summary } from "../Settings";
import { shownSections, type SectionId } from "./sections";

export type ServiceStatus = Record<SectionId, Summary> & { books?: Summary };
export function serviceName(id: CredentialId, records: CredentialRecord[] = []) {
  if (isCustomCredential(id)) return records.find(c => c.id === id)?.name ?? t("自定义凭据");
  return id === "books" ? t("图书来源") : shownSections(true).find(s => s.id === id)?.label() ?? t("状态未知");
}

export function skillLinks(skills: CustomSkill[]) {
  return [
    { id: "aleph-resources", name: t("资源搜索与保存"), requires: builtinRequirements["aleph-resources"] },
    { id: "ebook-library", name: t("电子书检索与整理"), requires: builtinRequirements["ebook-library"] },
    ...skills,
  ];
}

export function SkillServices({ ids, status, resource, records, onRead }: {
  ids: CredentialId[]; status: ServiceStatus; resource?: boolean; records?: CredentialRecord[];
  onRead?: (record: CredentialRecord) => void;
}) {
  if (!ids.length) return null;
  return <div className="skill-services">
    <strong><KeyRound size={16} aria-hidden />{t("所需凭据")}</strong>
    {ids.map(id => {
      if (isCustomCredential(id)) {
        const credential = records?.find(c => c.id === id);
        if (credential?.kind === "cookie" && onRead) {
          return <button key={id} type="button" aria-haspopup="dialog" onClick={() => onRead(credential)}>
            <span>{credential.name}<small><bdi>{credential.origin}</bdi></small></span>
            <b>{t("读取网页")}</b>
            <ChevronRight size={16} aria-hidden />
          </button>;
        }
        return <Link key={id} to={"/settings/credentials?open=" + encodeURIComponent(id)}>
          <span>{serviceName(id, records)}<small>{credential?.origin || t("自定义凭据")}</small></span>
          <small>{credential ? t("已配置") : t("状态未知")}</small>
          <ChevronRight size={16} aria-hidden />
        </Link>;
      }
      const info = status[id];
      const hint = id === "books" ? t("目录、在线书目和网页来源") : resource && id === "lumibox" ? t("仅保存时需要") : "";
      return <Link key={id} to={id === "books" ? "/settings/credentials?open=books" : "/settings/" + id}>
        <span>{serviceName(id)}{hint && <small>{hint}</small>}</span>
        <small>{info?.wait ? t("正在读取…") : info?.status ? (info.status.ok ? t("已配置") : t("未配置")) : info?.sub || t("状态未知")}</small>
        <ChevronRight size={16} aria-hidden />
      </Link>;
    })}
  </div>;
}
