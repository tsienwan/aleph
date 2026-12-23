import { Fragment } from "react";

// 西文字体里的 @ 是按小写字母画的，沉到基线下面，和后面的汉字不在一条中线上。
// At 照原样显示一段文字，只把紧挨着汉字（假名、谚文）的 @ 往上提一点。复制出来的文字不变。
const BEFORE_CJK = /@(?=[\u2e80-\u9fff\uac00-\ud7af\uf900-\ufaff])/;

export function At({ text }: { text: string }) {
  return text.split(BEFORE_CJK).map((s, i) => (
    <Fragment key={i}>
      {i > 0 && <span className="at-sign">@</span>}
      {s}
    </Fragment>
  ));
}
