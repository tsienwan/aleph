import { ChevronLeft } from "lucide-react";
import { useLocation, useNavigate } from "react-router-dom";
import { haptic } from "../haptics";
import { t } from "../i18n";

// 返回键只有两个位置：手机上在左上角（TopBack，取代品牌标志），电脑上跟着页面内容走，排在标题上面（PageBack）。
// 电脑的顶栏管的是整个应用（侧栏开关、标志、搜索），不放返回。

// backTo 说这一页要不要返回，以及直接打开这一页（没有上一页）时回到哪里。
// 设置首页和页签里的页面一样是单独的一块，底栏一直都在，不放返回键；设置里的每一节、单份草稿要。
export function backTo(pathname: string): string | null {
  if (pathname.startsWith("/title/")) return "/media";
  if (pathname.startsWith("/settings/")) return "/settings";
  if (pathname.startsWith("/drafts/")) return "/drafts";
  if (pathname === "/drafts") return "/agent";
  if (pathname === "/history" || pathname === "/search" || pathname === "/downloads") return "/";
  return null;
}

function useBack() {
  const navigate = useNavigate();
  const { key, pathname } = useLocation();
  return () => {
    haptic("tap");
    if (key !== "default" && window.history.length > 1) navigate(-1);
    else navigate(backTo(pathname) ?? "/");
  };
}

export function TopBack() {
  const back = useBack();
  return (
    <button type="button" className="ib top-back" aria-label={t("返回")} title={t("返回")} onClick={back}>
      <ChevronLeft size={24} strokeWidth={1.8} aria-hidden />
    </button>
  );
}

export function PageBack() {
  const back = useBack();
  return (
    <button type="button" className="page-back" onClick={back}>
      <ChevronLeft size={18} strokeWidth={2} aria-hidden />
      {t("返回")}
    </button>
  );
}
