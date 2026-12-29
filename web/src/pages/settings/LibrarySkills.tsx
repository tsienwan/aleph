import { Download, MessageSquarePlus, Search, UsersRound } from "lucide-react";
import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { useGet } from "../../api";
import { setHandoff } from "../../companion/talk";
import { Sheet } from "../../components/Sheet";
import { SkillLogo } from "../../components/SkillLogo";
import { t } from "../../i18n";
import { builtinRequirements, customSkillPath, type SkillList } from "../../skillCredentials";
import { contentPlatforms, contentSkillId, type ContentPlatform } from "../../taskSkills";
import { SkillCreator } from "../agent/SkillCreator";
import { contentSummary, contentTitle, skillExample } from "../agent/skillText";
import { BookBrowser, bookPath, type BookConnection } from "./BookAccountSheet";
import { CustomSkillSheet } from "./CustomSkillSheet";
import type { SkillCard } from "./SkillCatalog";
import { SkillServices, type ServiceStatus } from "./SkillServices";

function MakeSkill({ close, refresh }: { close: () => void; refresh: () => void }) {
  const [manual, setManual] = useState(false);
  const navigate = useNavigate();
  if (manual) return <CustomSkillSheet onClose={close} onSaved={refresh} />;
  return <SkillCreator onClose={close} manual={() => setManual(true)} onFill={value => {
    setHandoff(value);
    close();
    navigate("/agent?c=new");
  }} />;
}

function ChatExample({ close, text }: { close: () => void; text: string }) {
  const navigate = useNavigate();
  return <>
    <p className="skill-instructions" dir="auto">{text}</p>
    <button type="button" className="btn btn-primary" onClick={() => {
      setHandoff(text);
      close();
      navigate("/agent?c=new");
    }}>
      <MessageSquarePlus size={17} aria-hidden />{t("填入对话")}
    </button>
  </>;
}

function writingSkill(platform?: ContentPlatform): SkillCard {
  const id = platform ? contentSkillId(platform) : "aleph-production";
  const title = platform ? contentTitle(platform) : t("分工制作");
  const summary = platform ? contentSummary(platform) : t("按步骤分配创作和审核，成稿由你确认后发布。");
  return {
    id, title, summary, badge: t("内置技能"), installed: 0, update: false,
    detail: close => <Sheet title={title} sub={t("内置技能")} icon={<SkillLogo id={id} />} quiet onClose={close}>
      <div className="skill-form">
        <p>{summary}</p>
        <p className="set-note">{platform ? t("单聊时说出平台和创作需求即可。发布前需要你确认。")
          : t("说出多个平台即可共用选题和素材，再分别改编。开始前可以为每个平台补充要求、核对分工。")}</p>
        <ChatExample close={close} text={skillExample(platform)} />
        {!platform && <Link className="btn btn-soft" to="/drafts/make"><UsersRound size={17} aria-hidden />{t("手动分工")}</Link>}
        <Link className="link" to="/drafts">{t("创作中心")}</Link>
      </div>
    </Sheet>,
  };
}

function BookSkill({ close, status, refresh }: { close: () => void; status: ServiceStatus; refresh: () => void }) {
  const [search, setSearch] = useState(false);
  return <Sheet title={t("电子书检索与整理")} sub="ebook-library" icon={<SkillLogo id="ebook-library" />} quiet onClose={close}>
    <div className="skill-form">
      <p>{t("按书名、作者或 ISBN 选版，判断文件是否需要解压。")}</p>
      <p className="set-note">{t("单聊时自动搜索已选来源，下载前需要你确认。")}</p>
      <ChatExample close={close} text={t("帮我找漫画《云海航记》第 3 卷")} />
      <button type="button" className="btn btn-soft" onClick={() => setSearch(true)}>
        <Search size={17} aria-hidden />{t("搜索图书和漫画")}
      </button>
      {search && <BookBrowser onClose={() => { setSearch(false); refresh(); }} />}
      <SkillServices ids={builtinRequirements["ebook-library"]} status={status} />
      <p className="set-note">{t("只会在你使用图书目录时连接服务，不会将凭据交给智能体。")}</p>
      <a className="btn btn-soft" href="/api/v1/settings/skills/ebook-library/file" download="ebook-library.zip">
        <Download size={17} aria-hidden />{t("下载技能包")}
      </a>
    </div>
  </Sheet>;
}

export function useLibrarySkills(sums: ServiceStatus) {
  const [rev, setRev] = useState(0);
  const refresh = () => setRev(r => r + 1);
  const book = useGet<BookConnection>(bookPath, rev);
  const custom = useGet<SkillList>(customSkillPath, rev);
  const status = { ...sums, books: {
    wait: !book.data && !book.error,
    status: book.data && !book.error ? { ok: !!book.data.sources?.some(s => s.enabled), text: "" } : undefined,
  } };
  const creator: SkillCard = {
    id: "aleph-skill-creator", title: t("制作技能"), badge: t("内置技能"),
    installed: 0, update: false,
    summary: t("描述想做的事，让智能体写成可复用的技能。"),
    detail: close => <MakeSkill close={close} refresh={refresh} />,
  };
  const ebook: SkillCard = {
    id: "ebook-library", title: t("电子书检索与整理"), badge: t("内置技能"),
    installed: 0, update: false,
    summary: t("按书名、作者或 ISBN 选版，判断文件是否需要解压。"),
    detail: close => <BookSkill close={close} status={status} refresh={refresh} />,
  };
  const saved: SkillCard[] = (custom.error ? [] : custom.data?.skills ?? []).map(skill => ({
    id: skill.id, title: skill.name, summary: skill.description, badge: t("自定义技能"),
    installed: 0, update: false,
    detail: close => <CustomSkillSheet key={skill.id} initial={skill} onClose={close} onSaved={refresh} status={status} />,
  }));
  const writing = [writingSkill(), ...contentPlatforms.map(writingSkill)];
  return { creator, ebook, writing, saved, error: custom.error, refresh };
}
