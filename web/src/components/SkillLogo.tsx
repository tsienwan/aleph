import creator from "../assets/skills/aleph-skill-creator.svg?url";
import resources from "../assets/skills/aleph-resources.svg?url";
import books from "../assets/skills/ebook-library.svg?url";
import custom from "../assets/skills/custom.svg?url";

// 创作技能沿用同一圆角和图纸轮廓，用成品的形态区分图文、长视频、竖屏短片和分工。
const artwork = new Map([
  ["create-xiaohongshu", {
    color: "#EE4D6A",
    mark: <><rect x="21" y="17" width="54" height="62" rx="10" fill="white" />
      <rect x="28" y="24" width="40" height="30" rx="6" fill="#FFD2C2" />
      <circle cx="56" cy="33" r="5" fill="#FFAA57" />
      <path d="m28 46 12-11 10 9 7-4 11 9q0 5-6 5H34q-6 0-6-5Z" fill="#DA4460" />
      <path strokeLinecap="round" d="M31 62h34M31 70h18" stroke="#EE4D6A" strokeWidth="4" /></>,
  }],
  ["create-douyin", {
    color: "#30355F",
    mark: <><rect x="23" y="17" width="46" height="65" rx="12" fill="#52DDD9" transform="rotate(-9 46 50)" />
      <rect x="32" y="13" width="43" height="65" rx="11" fill="#FF687D" transform="rotate(7 53 45)" />
      <rect x="27" y="15" width="42" height="64" rx="11" fill="white" />
      <path d="M39 33q0-4 4-2l18 12q3 2 0 4L43 59q-4 2-4-2Z" fill="#30355F" />
      <path d="M42 70h12" stroke="#30355F" strokeLinecap="round" strokeWidth="4" /></>,
  }],
  ["create-bilibili", {
    color: "#258AC9",
    mark: <><rect x="20" y="17" width="56" height="30" rx="8" fill="#A9E9FE" />
      <rect x="13" y="25" width="70" height="50" rx="10" fill="white" />
      <path d="M28 39v12m-6-6h12M53 36q0-3 3-1l13 8q3 2 0 4l-13 8q-3 2-3-1Z" fill="#258AC9" stroke="#258AC9" strokeWidth="4" strokeLinecap="round" />
      <path d="M24 64h48" stroke="#9DDEFA" strokeWidth="5" strokeLinecap="round" />
      <path d="M24 64h19" stroke="#258AC9" strokeWidth="5" strokeLinecap="round" /></>,
  }],
  ["create-tiktok", {
    color: "#126F76",
    mark: <><path d="M23 38v19M13 44v7M73 38v19M83 44v7" stroke="#68E5D0" strokeWidth="5" strokeLinecap="round" />
      <rect x="30" y="14" width="36" height="68" rx="9" fill="white" />
      <path d="m47 25-10 21h9l-3 14 16-24H48l5-11Z" fill="#126F76" />
      <path d="M42 71h12" stroke="#126F76" strokeLinecap="round" strokeWidth="4" /></>,
  }],
  ["aleph-production", {
    color: "#7956D3",
    mark: <><path d="M48 30v17M25 62V47h46v15" stroke="#DACBFF" strokeLinecap="round" strokeLinejoin="round" strokeWidth="6" />
      <rect x="31" y="13" width="34" height="24" rx="7" fill="white" />
      <rect x="12" y="57" width="26" height="25" rx="7" fill="#ACF2DD" />
      <rect x="58" y="57" width="26" height="25" rx="7" fill="#FFCE86" /></>,
  }],
]);

// 目录、详情和凭据关联共用同一标识。自定义技能只使用本地图案。
export function SkillLogo({ id }: { id?: string }) {
  const art = id && artwork.get(id);
  if (art) return <svg className="skill-logo" aria-hidden viewBox="0 0 96 96" fill="none">
    <rect width="96" height="96" rx="26" fill={art.color} />{art.mark}
  </svg>;
  const src = id === "aleph-skill-creator" ? creator : id === "aleph-resources" ? resources
    : id === "ebook-library" ? books : custom;
  return <img className="skill-logo" src={src} alt="" />;
}
