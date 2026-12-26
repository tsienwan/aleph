import type { Action } from "../../shortcuts";

// 图标保留每个指令的关键物件，在设置页的 32 像素图格内用纯色块区分。
const backgrounds: Record<Action, string> = {
  bill: "#62d6ac", chat: "#5b7fd6", today: "#fa735e", agenda: "#72b8f3",
  notes: "#ffcd58", bookmark: "#ee6492", files: "#498ee4", download: "#716ad2",
  idea: "#a477d9", diary: "#53c3bd", parcel: "#f29a50", invoice: "#51ad81",
};

export function ShortcutLogo({ id }: { id: Action }) {
  return (
    <svg className="sc-logo" viewBox="0 0 48 48" aria-hidden focusable="false" strokeLinecap="round" strokeLinejoin="round">
      <rect width="48" height="48" rx="13" fill={backgrounds[id]} />
      {mark(id)}
    </svg>
  );
}

function mark(id: Action) {
  switch (id) {
    case "bill":
      return <>
        <rect x="7" y="14" width="33" height="24" rx="6" fill="#09594c" />
        <g transform="rotate(-13 18 20)">
          <rect x="10" y="11" width="21" height="17" rx="3" fill="#ffda76" />
          <path d="M10 15h21v3H10Z" fill="#db8a29" />
        </g>
        <g transform="rotate(7 29 18)">
          <path d="M19 27V6l3 2 3-2 3 2 3-2 3 2 3-2v21Z" fill="white" />
          <path d="M24 11l4 4 4-4m-7.5 5h7m-7 3h7M28 15v6" stroke="#08745e" strokeWidth="2" fill="none" />
        </g>
        <path d="M7 19q1 4 6 4h24q3 0 3 3v8q0 4-4 4H13q-6 0-6-6Z" fill="#08745e" />
        <path d="M40 27h-7a4 4 0 0 0 0 8h7q2 0 2-2v-4q0-2-2-2Z" fill="#b0f3d7" />
        <circle cx="33.5" cy="31" r="1.6" fill="#08745e" />
      </>;
    case "chat":
      return <>
        <path d="M19 18h16a7 7 0 0 1 7 7v4a7 7 0 0 1-5 7v5l-8-5H19Z" fill="#203c8a" />
        <path d="M14 8h13a8 8 0 0 1 8 8v6a8 8 0 0 1-8 8h-9l-8 5v-6a8 8 0 0 1-4-7v-6a8 8 0 0 1 8-8" fill="white" />
        <path d="M13 18v2m5-6v10m5-8v6m5-4v2" stroke="#4164b9" strokeWidth="3" />
      </>;
    case "today":
      return <>
        <rect x="8" y="10" width="32" height="29" rx="6" fill="#fffaf3" />
        <path d="M8 19v-3q0-6 6-6h20q6 0 6 6v3Z" fill="#bb3342" />
        <path d="M16 8v5m16-5v5" stroke="#fff2d9" strokeWidth="4" />
        <path d="M17 28l5 5 9-10" fill="none" stroke="#df4546" strokeWidth="4" />
      </>;
    case "agenda":
      return <>
        <g transform="rotate(-7 21 22)">
          <rect x="7" y="10" width="28" height="26" rx="5" fill="#f8fdff" />
          <path d="M7 18v-3q0-5 5-5h18q5 0 5 5v3Z" fill="#275eaf" />
          <path d="M14 8v5m14-5v5" stroke="white" strokeWidth="3" />
          <path d="M13 23h1m5 0h1m-7 6h1" stroke="#64adf4" strokeWidth="3.6" />
        </g>
        <circle cx="31" cy="30" r="10" fill="white" stroke="#2357ac" strokeWidth="3" />
        <path d="M31 24v6l4 2.5" stroke="#2357ac" strokeWidth="2.8" fill="none" />
      </>;
    case "notes":
      return <>
        <g transform="rotate(-7 22 24)">
          <rect x="9" y="8" width="26" height="31" rx="5" fill="#fffaf1" />
          <path d="M15 15h13m-13 6h10m-10 6h4" stroke="#d9971e" strokeWidth="2.5" />
        </g>
        <g transform="rotate(38 31 26)">
          <rect x="27" y="10" width="8" height="25" rx="2.6" fill="#245099" />
          <path d="M27 16h8" stroke="#83cdff" strokeWidth="2" />
          <path d="M27 34h8l-4 7Z" fill="#b77339" />
        </g>
      </>;
    case "bookmark":
      return <>
        <path d="M15 14q0-4 4-4h15q4 0 4 4v26l-12-7-11 7Z" transform="rotate(10 26 24)" fill="#b72659" />
        <path d="M11 13q0-5 5-5h14q5 0 5 5v26l-12-7-12 7Z" fill="#fff9f9" />
        <path d="M23 13l2.6 5.5 6 .9-4.6 4.2 1.1 5.4-5.1-2.7-5.1 2.7 1.1-5.4-4.6-4.2 6-.9Z" fill="#e93e71" />
      </>;
    case "files":
      return <>
        <path d="M7 15q0-4 4-4h8l4 4h14q4 0 4 4v14H7Z" fill="#144eac" />
        <g transform="rotate(9 30 15)">
          <rect x="21" y="9" width="15" height="17" rx="2.5" fill="#b7edff" />
          <path d="M24 13h9m-9 4h5" stroke="#64a9e2" strokeWidth="2" />
        </g>
        <path d="M6 23q-.5-4 4-4h28q4.5 0 4 4l-2 11q-.5 4-5 4H13q-4.5 0-5-4Z" fill="#f6fcff" />
        <path d="M18.5 28.5 24 23l5.5 5.5M24 24v9" fill="none" stroke="#2163c1" strokeWidth="3.4" />
      </>;
    case "download":
      return <>
        <path d="M14 35A8.3 8.3 0 0 1 14 18.4A11 11 0 0 1 35.4 19.4A7.9 7.9 0 0 1 34 35Z" fill="#fafbff" />
        <path d="M24 17v13m-6-6 6 6 6-6" stroke="#5548bd" strokeWidth="3.8" fill="none" />
        <path d="M16 39h16" stroke="#a9ecff" strokeWidth="2.5" />
      </>;
    case "idea":
      return <>
        <path d="M12 21a12 12 0 0 0 24 0M24 33v6m-6 0h12" fill="none" stroke="white" strokeWidth="3.2" />
        <rect x="17" y="7" width="14" height="22" rx="7" fill="white" />
        <path d="M19 15h3m-3 4h3m4-4h3m-3 4h3" stroke="#9965d3" strokeWidth="2" />
        <path d="M37 6q1 5 6 6-5 1-6 6-1-5-6-6 5-1 6-6" fill="#ffe087" />
      </>;
    case "diary":
      return <g transform="rotate(-8 24 24)">
        <rect x="10" y="8" width="28" height="33" rx="5" fill="#075963" />
        <rect x="12" y="31" width="26" height="8" rx="3" fill="white" />
        <path d="M29 34h5v8l-2.5-2-2.5 2Z" fill="#ff885a" />
        <path d="M10 35V13q0-6 6-6h19q3 0 3 3v21q0 2-3 2H15q-4 0-5 2Z" fill="#096c73" />
        <path d="M15 8v24" stroke="#36a59d" strokeWidth="1.6" />
        <path d="M27 12a8 8 0 1 0 7 10 7 7 0 0 1-7-10Z" fill="#ffe790" />
        <path d="M32 11l1 3 3 1-3 1-1 3-1-3-3-1 3-1Z" fill="white" />
      </g>;
    case "parcel":
      return <>
        <path d="M8 15 24 7l16 8-16 9Z" fill="#fff4da" />
        <path d="M8 15l16 8v17L8 32Z" fill="#ffcf80" />
        <path d="m24 23 16-8v17l-16 8Z" fill="#b5551b" />
        <path d="m15 11.5 5-2.5 16 8-5 2.5Z" fill="#e5943b" />
        <path d="M31 19.5l5-2.5v7l-2.5-.5-2.5 3Z" fill="#ffb958" />
        <path d="M13 28l5 2.5" stroke="#c56726" strokeWidth="2.5" />
      </>;
    case "invoice":
      return <>
        <path d="M10 38V12q0-4 4-4h18q4 0 4 4v26l-4-3-4 3-5-3-4 3-5-3Z" fill="#f9fffa" />
        <path d="M16 15h14m-14 6h8m-8 6h4" stroke="#439d74" strokeWidth="2.5" />
        <g transform="rotate(-12 32 31)">
          <circle cx="32" cy="31" r="9" fill="#e95b4f" />
          <path d="M28 31l3 3 5-6" stroke="white" strokeWidth="2.5" fill="none" />
        </g>
      </>;
  }
}
