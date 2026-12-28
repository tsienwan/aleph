import { BookOpen, Download, Puzzle, WandSparkles } from "lucide-react";
import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { useGet } from "../../api";
import { setHandoff } from "../../companion/talk";
import { Sheet } from "../../components/Sheet";
import { t } from "../../i18n";
import { builtinRequirements, customSkillPath, type SkillList } from "../../skillCredentials";
import { SkillCreator } from "../agent/SkillCreator";
import { bookPath, type BookConnection } from "./BookAccountSheet";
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

function BookSkill({ close, status }: { close: () => void; status: ServiceStatus }) {
  return <Sheet title={t("电子书检索与整理")} sub="ebook-library" icon={<BookOpen aria-hidden />} quiet onClose={close}>
    <div className="skill-form">
      <p>{t("按书名、作者或 ISBN 选版，判断文件是否需要解压。")}</p>
      <SkillServices ids={builtinRequirements["ebook-library"]} status={status} />
      <p className="set-note">{t("在 Hermes 单独安装电子书技能并配置图书 MCP。此处仅核对图书目录，不会将凭据交给助手。")}</p>
      <a className="btn btn-primary" href="/api/v1/settings/skills/ebook-library/file" download="ebook-library.zip">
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
    status: book.data && !book.error ? { ok: !!book.data.url, text: "" } : undefined,
  } };
  const creator: SkillCard = {
    id: "aleph-skill-creator", title: t("制作技能"), badge: t("内置技能"),
    icon: <WandSparkles size={26} />, installed: 0, update: false,
    summary: t("描述想做的事，让智能体写成可复用的技能。"),
    detail: close => <MakeSkill close={close} refresh={refresh} />,
  };
  const ebook: SkillCard = {
    id: "ebook-library", title: t("电子书检索与整理"), badge: t("外部技能"),
    icon: <BookOpen size={26} />, installed: 0, update: false,
    summary: t("按书名、作者或 ISBN 选版，判断文件是否需要解压。"),
    detail: close => <BookSkill close={close} status={status} />,
  };
  const saved: SkillCard[] = (custom.error ? [] : custom.data?.skills ?? []).map(skill => ({
    id: skill.id, title: skill.name, summary: skill.description, badge: t("自定义技能"),
    icon: <Puzzle size={26} />, installed: 0, update: false,
    detail: close => <CustomSkillSheet key={skill.id} initial={skill} onClose={close} onSaved={refresh} status={status} />,
  }));
  return { creator, ebook, saved, error: custom.error, refresh };
}
