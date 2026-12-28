import creator from "../assets/skills/aleph-skill-creator.svg?url";
import resources from "../assets/skills/aleph-resources.svg?url";
import books from "../assets/skills/ebook-library.svg?url";
import custom from "../assets/skills/custom.svg?url";

// 目录、详情和凭据关联共用同一标识。自定义技能只使用本地图案。
export function SkillLogo({ id }: { id?: string }) {
  const src = id === "aleph-skill-creator" ? creator : id === "aleph-resources" ? resources
    : id === "ebook-library" ? books : custom;
  return <img className="skill-logo" src={src} alt="" />;
}
