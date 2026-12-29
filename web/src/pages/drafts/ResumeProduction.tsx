import { ChevronRight, Layers } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router-dom";
import { useGet } from "../../api";
import { PageBack } from "../../components/Back";
import { platformName } from "../../draft";
import { ago, t } from "../../i18n";
import Production from "./Production";
import { freshProject, resultsOf, stages, type Channel, type Project } from "./stages";

export interface ProjectHead {
  id: string;
  title: string;
  platforms: Channel[];
  at: number;
}

export function ProjectList({ items }: { items: ProjectHead[] }) {
  const [expanded, setExpanded] = useState(false);
  if (!items.length) return null;
  return (
    <section className="make-projects">
      <h2 className="set-label">
        {t("多平台项目")} <span>{items.length}</span>
      </h2>
      <ul className="set-group drafts-list">
        {(expanded ? items : items.slice(0, 3)).map((p) => (
          <li key={p.id}>
            <Link className="draft-row" to={"/drafts/make?project=" + encodeURIComponent(p.id)}>
              <Layers size={18} aria-hidden />
              <span className="draft-row-text">
                <strong className="ellipsis" dir="auto">
                  {p.title}
                </strong>
                <small className="ellipsis">{p.platforms.map(platformName).join(" · ")}</small>
              </span>
              <span className="draft-row-time">{ago(p.at)}</span>
              <ChevronRight size={18} className="set-chev" aria-hidden />
            </Link>
          </li>
        ))}
      </ul>
      {items.length > 3 && (
        <button type="button" className="link" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
          {expanded ? t("收起") : t("展开")}
        </button>
      )}
    </section>
  );
}

type RecordView = Pick<Project, "platforms" | "brief" | "images" | "assigned" | "teams" | "replaces" | "notes" | "shared" | "versions">;

export function ResumeProduction({ id }: { id: string }) {
  const [rev, setRev] = useState(0);
  const { data, error } = useGet<RecordView>("/production/projects/" + encodeURIComponent(id), rev);
  if (!data)
    return (
      <div className="page drafts">
        <PageBack />
        {error ? (
          <>
            <p className="form-error" role="alert">
              {error}
            </p>
            <button type="button" className="link" onClick={() => setRev((x) => x + 1)}>
              {t("再试一次")}
            </button>
          </>
        ) : (
          <p role="status">{t("正在读取…")}</p>
        )}
      </div>
    );
  const project = { ...freshProject(), ...data, images: data.images ?? [] };
  project.selected = data.platforms.find((k) => resultsOf(project, k).length < stages.length);
  return <Production resume={project} />;
}
