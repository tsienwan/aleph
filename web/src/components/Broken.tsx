import { Component } from "react";
import type { ReactNode } from "react";
import { TriangleAlert } from "lucide-react";
import { t } from "../i18n";

interface Props {
  at?: string; // 现在在哪个页面：变了就再试一次
  quiet?: boolean; // 出错时什么也不显示（小葵出错不该影响页面）
  children: ReactNode;
}

// Broken 接住里面出的错，免得整个应用变成白屏。最常见的是 Aleph 升级以后，
// 开着的旧页面要用的脚本已经换了名字，刷新一下就好。
export class Broken extends Component<Props, { failed: boolean; at?: string }> {
  state = { failed: false, at: this.props.at };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  static getDerivedStateFromProps(p: Props, s: { at?: string }) {
    return p.at === s.at ? null : { failed: false, at: p.at };
  }

  render() {
    if (!this.state.failed) return this.props.children;
    if (this.props.quiet) return null;
    return (
      <div className="empty" role="alert">
        <TriangleAlert size={34} strokeWidth={1.5} aria-hidden />
        <strong>{t("这一页没能打开")}</strong>
        <p>{t("多半是 Aleph 刚升级过，或者网络断了一下。")}</p>
        <button type="button" className="btn btn-primary" onClick={() => location.reload()}>
          {t("刷新")}
        </button>
      </div>
    );
  }
}
