import type { Action } from "../../shortcuts";

const drawings = {
  bill: Receipt, chat: Chat, today: Calendar, agenda: Agenda, notes: Notes, bookmark: Bookmark,
  files: Folder, download: Download, idea: Idea, diary: Diary, parcel: Parcel, invoice: Invoice,
};

type Paint = { tile: string; paper: string };

export function Illustration({ action }: { action: Action }) {
  const Draw = drawings[action];
  // 沿插画外缘留出两段弧线。上角有装订环、麦克风或定位标记时，把星芒往外挪。
  const high = action === "today" || action === "idea" || action === "diary" || action === "agenda";
  return (
    <svg className="sf-art" viewBox="0 0 170 210" aria-hidden>
      <g fill="var(--sf-ink)" color="var(--sf-ink)">
        <circle cx="88" cy="106" r="77" opacity=".075" />
        <path d="M6 110A82 82 0 0 1 105 25M156 152a83 83 0 0 1-120 18"
          fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" opacity=".21" />
        <circle cx="11" cy="78" r="3.5" opacity=".65" />
        <circle cx="55" cy="181" r="3.5" opacity=".45" />
        <circle cx="155" cy="63" r="2.5" opacity=".55" />
      </g>
      <Draw tile="var(--sf-accent)" paper="#fff" />
      <path transform={high ? "translate(20 43)" : "translate(29 38)"}
        d="M0-11Q1-1 10 0Q1 1 0 11Q-1 1-10 0Q-1-1 0-11Z" fill="var(--sf-ink)" opacity=".8" />
      <path d="M143 150Q144 163 156 164Q144 165 143 178Q142 165 130 164Q142 163 143 150Z" fill="#f2b754" />
    </svg>
  );
}

function Chat({ tile, paper }: Paint) {
  return <>
    <g transform="rotate(8 109 117)">
      <path d="M75 77h48q27 0 27 27v16q0 18-16 24v18l-29-16H75q-24 0-24-25v-19q0-25 24-25Z" fill={tile} />
      <path d="M84 119h36m-24 11h24" fill="none" stroke="#2d438a" strokeWidth="5" strokeLinecap="round" />
    </g>
    <g transform="rotate(-6 72 84)">
      <path d="M48 44h45q27 0 27 28v11q0 27-27 27H69l-29 17v-19q-20-5-20-27v-9q0-28 28-28Z" fill={paper} />
      {[12, 28, 42, 22, 10].map((h, i) => <path key={h} d={`M${44 + 13 * i} ${77 - h / 2}v${h}`} stroke="#4563c1" strokeWidth="6" strokeLinecap="round" />)}
    </g>
  </>;
}

function Receipt({ tile, paper }: Paint) {
  const edge = "M60 40Q60 34 68 34H131Q139 34 139 41V144L131 138L123 144L115 138L107 144L99 138L91 144L83 138L74 144L66 138L60 144Z";
  return <>
    <rect x="21" y="70" width="115" height="94" rx="17" fill="#14634f" />
    <g transform="rotate(-14 68 82)">
      <rect x="32" y="53" width="69" height="61" rx="8" fill="#ffda76" />
      <path d="M32 68h69" stroke="#e28d32" strokeWidth="8" />
    </g>
    <g transform="rotate(11 96 96)">
      <path d={edge} fill={paper} />
      <circle cx="99" cy="64" r="18" fill="#16765f" />
      <path d="M92 56L99 65L106 56M93 65H105M93 70H105M99 65V75" stroke="#fff" strokeWidth="3" strokeLinecap="round" fill="none" />
      <path d="M75 93h29m12 0h7m-48 10h19" stroke="#62ac99" strokeWidth="4" strokeLinecap="round" />
    </g>
    <path d="M21 84q3 13 18 13h86q11 0 11 11v40q0 16-16 16H39q-18 0-18-18Z" fill={tile} />
    <path d="M137 115h-24a13 13 0 0 0 0 26h24q6 0 6-6v-14q0-6-6-6Z" fill="#11735e" />
    <circle cx="114" cy="128" r="4" fill="#caffed" />
  </>;
}

function Calendar({ tile, paper }: Paint) {
  return <>
    <g transform="rotate(-10 85 102)">
      <rect x="32" y="48" width="106" height="104" rx="18" fill={paper} />
      <path d="M32 80V66Q32 48 50 48H120Q138 48 138 66V80Z" fill={tile} />
      {[58, 112].map((x) => <g key={x}>
        <circle cx={x} cy="63" r="7" fill="#ac5142" />
        <path d={`M${x} 62V41`} stroke="#fff1dd" strokeWidth="8" strokeLinecap="round" />
      </g>)}
      <path d="M50 100l4 4 8-9m-12 24 4 4 8-9m10-14h41m-41 19h26" stroke="#bf6456" strokeWidth="5" fill="none" strokeLinecap="round" strokeLinejoin="round" />
    </g>
    <circle cx="110" cy="134" r="33" fill={tile} />
    <circle cx="110" cy="134" r="25" fill="#fffaf3" />
    <path d="M98 134l9 9 16-18" stroke="#d76146" strokeWidth="6" fill="none" strokeLinecap="round" strokeLinejoin="round" />
  </>;
}

function Folder({ tile, paper }: Paint) {
  const shape = "M29 87Q29 75 41 75H70L83 86H136Q145 86 145 98V145Q145 157 133 157H41Q29 157 29 145Z";
  return <g transform="rotate(-7 82 124)">
    <path d={shape} fill="#5085cd" />
    <g transform="rotate(19 87 95)">
      <rect x="54" y="42" width="76" height="90" rx="9" fill={paper} />
      <rect x="61" y="49" width="62" height="64" rx="5" fill="#a5d6f9" />
      <circle cx="106" cy="66" r="8" fill="#fffaca" />
      <path d="M61 94L80 69L100 95L111 84L123 99V114H61Z" fill="#467cc6" />
      <path d="M70 82L80 69L90 82L82 79L78 82Z" fill="white" />
    </g>
    <path d="M29 101H144L141 116H32Z" fill="#c9e9ff" />
    <path d="M24 112Q23 102 35 102H139Q151 102 149 114L144 146Q143 157 131 157H42Q30 157 29 146Z" fill={tile} />
    <path d="M76 123L88 117L100 123V136L88 142L76 136Z" fill="#f4fcff" />
    <path d="M76 123L88 129L100 123M88 129V142" stroke="#68a7e9" strokeWidth="2" fill="none" />
  </g>;
}

function Idea({ tile, paper }: Paint) {
  return <>
    <g transform="rotate(-12 72 108)">
      <rect x="26" y="59" width="82" height="102" rx="11" fill={tile} />
      <path d="M51 79H77M51 92H88M51 105H76" stroke="#74579f" opacity=".6" strokeWidth="4" strokeLinecap="round" />
      <path d="M47 137Q66 109 62 127T77 131Q78 138 91 129" fill="none" stroke="#fff" strokeWidth="4" strokeLinecap="round" />
    </g>
    <g transform="rotate(14 108 95)">
      <path d="M108 43V30M72 56L63 47M144 56L153 47" stroke="#ffdf96" strokeWidth="5" strokeLinecap="round" />
      <path d="M76 85a32 32 0 0 0 64 0m-32 32v27m-16 0h32" fill="none" stroke={paper} strokeWidth="8" strokeLinecap="round" />
      <rect x="87" y="48" width="42" height="58" rx="21" fill="#ffdf85" />
      <path d="M88 72h11m-11 10h11m18-10h11m-11 10h11" stroke="#b96c30" strokeWidth="4" strokeLinecap="round" />
    </g>
  </>;
}

function Agenda({ tile, paper }: Paint) {
  return <>
    <g transform="rotate(-12 86 96)">
      <rect x="31" y="47" width="106" height="98" rx="16" fill={paper} />
      <path d="M31 77V63Q31 47 47 47H121Q137 47 137 63V77Z" fill={tile} />
      <path d="M58 40V57M111 40V57" stroke="#226bc2" strokeWidth="9" strokeLinecap="round" />
      {[91, 108, 125].map(y => <path key={y} d={`M48 ${y}h4m12 0h4m12 0h4m12 0h4m12 0h4`} stroke="#8ec5f3" strokeWidth="8" strokeLinecap="round" />)}
      <rect x="60" y="100" width="29" height="15" fill="#ff9073" rx="7" />
    </g>
    <circle cx="111" cy="128" r="38" fill={tile} />
    <circle cx="111" cy="128" r="31" fill={paper} />
    <path d="M111 103v3m0 44v3m25-25h-3m-44 0h-3" stroke="#98bddd" strokeWidth="3" strokeLinecap="round" />
    <path d="M111 112v16l13 8" stroke="#174f99" strokeWidth="5" fill="none" strokeLinecap="round" strokeLinejoin="round" />
    <circle cx="111" cy="128" r="4" fill="#f47851" />
  </>;
}

function Notes({ tile, paper }: Paint) {
  return <>
    <g transform="rotate(-8 82 107)">
      <rect x="30" y="45" width="102" height="121" rx="14" fill={tile} />
      <rect x="30" y="42" width="97" height="117" rx="14" fill={paper} />
      <path d="M30 68V56Q30 42 44 42H113Q127 42 127 56V68Z" fill={tile} />
      {[53,78,103].map(x => <path key={x} d={`M${x} 37v17`} stroke="#9f5719" strokeWidth="7" strokeLinecap="round" />)}
      <path d="M46 85h58M46 99h42m-42 14h49M46 127h26" stroke="#dfa035" strokeWidth="4" opacity=".75" strokeLinecap="round" />
      <path d="M47 146q13-18 11-9t10 3t12 4" fill="none" stroke="#215aaa" strokeWidth="3" strokeLinecap="round" />
    </g>
    <g transform="rotate(36 120 98)">
      <rect x="109" y="40" width="24" height="90" rx="7" fill="#204673" />
      <path d="M109 65h15v65h-15Z" fill="#447ece" />
      <path d="M109 58h24" stroke="#9ee4ff" strokeWidth="8" />
      <path d="M109 130h24l-12 23Z" fill="#f6c085" />
      <path d="M116 144h10l-5 9Z" fill="#153972" />
    </g>
  </>;
}

function Bookmark({ tile, paper }: Paint) {
  const ribbon = "M43 58Q43 42 59 42H111Q127 42 127 58V153Q127 160 121 156L85 132L49 156Q43 160 43 153Z";
  return <>
    <g transform="rotate(14 86 105) translate(11 5)">
      <path d={ribbon} fill={tile} />
    </g>
    <g transform="rotate(-10 85 105) translate(-7 -2)">
      <path d={ribbon} fill={paper} />
      <path d="M52 148V59Q52 51 60 51H109Q118 51 118 59V148L85 124Z" fill="none" stroke="#e1768d" strokeWidth="2" strokeDasharray="5 4" />
      <path d="M85 64L94 82L114 85L99 99L103 119L85 109L67 119L71 99L56 85L76 82Z" fill={tile} />
    </g>
  </>;
}

function Download({ tile, paper }: Paint) {
  const cloud = "M50 127A30 30 0 0 1 48 67A40 40 0 0 1 125 72A28 28 0 0 1 123 127Z";
  return <>
    <path d={cloud} fill={paper} />
    <path d="M29 151l12-19h87l13 19" fill="#30257e" />
    <path d="M29 149H60Q67 161 76 161h18q10 0 17-12h30v10q0 15-15 15H44q-15 0-15-15Z" fill={tile} />
    <path d="M70 75q0-6 6-6h18q6 0 6 6v32h18l-33 36-33-36h18Z" fill="#5148c5" />
    <path d="M85 74v52m-14-14 14 14 14-14" fill="none" stroke="#a0f4ff" strokeWidth="6" strokeLinecap="round" strokeLinejoin="round" />
  </>;
}

function Diary({ tile, paper }: Paint) {
  return <g transform="rotate(-11 84 106)">
    <rect x="34" y="44" width="103" height="133" rx="16" fill="#092f39" />
    <rect x="36" y="137" width="98" height="33" rx="8" fill={paper} />
    <path d="M48 155h86m-74 8h74" stroke="#80ccc1" strokeWidth="2" />
    <path d="M95 148h19v36l-9-8-10 8Z" fill="#ff8c68" />
    <path d="M34 155V55Q34 37 52 37H126Q137 37 137 48V135Q137 146 126 146H50Q39 146 34 155Z" fill={tile} />
    <path d="M49 38v108" fill="none" stroke="#1d837c" strokeWidth="4" />
    <rect x="61" y="52" width="64" height="80" rx="26" fill="#0b5562" />
    <path d="M97 71A23 23 0 1 0 112 107A23 23 0 0 1 97 71Z" fill="#ffe896" />
    <path d="M107 66l2 7 7 2-7 2-2 7-2-7-7-2 7-2Z" fill="white" />
    <circle cx="107" cy="95" r="2.6" fill="#fff" /><circle cx="82" cy="64" r="1.8" fill="#fff" />
  </g>;
}

function Parcel({ tile, paper }: Paint) {
  return <>
    <path d="M24 80l60-31 60 31-60 31Z" fill={paper} />
    <path d="M24 80l60 31v64l-60-35Z" fill={tile} />
    <path d="M84 111l60-31v60l-60 35Z" fill="#d5671d" />
    <path d="M44 70l19-10 60 31-19 10Z" fill="#eda348" />
    <path d="M104 101l19-10v27l-10-2-9 12Z" fill="#ffbc57" />
    <path d="M37 110l27 14v21l-27-14Z" fill="#fff6e5" />
    <path d="M43 118v11m5-8v10m5-8v11m5-8v10" stroke="#a14d1d" strokeWidth="2" />
    <path d="M119 84C119 84 96 61 96 46a23 23 0 0 1 46 0C142 61 119 84 119 84Z" fill="#cc4434" />
    <circle cx="119" cy="46" r="10" fill="white" />
  </>;
}

function Invoice({ tile, paper }: Paint) {
  const page = "M38 49q0-9 9-9h73q9 0 9 9v113l-13-8-10 8-11-8-11 8-11-8-11 8-11-8-13 8Z";
  return <>
    <path d={page} transform="rotate(12 85 100) translate(5 3)" fill={tile} />
    <g transform="rotate(-9 85 99)">
      <path d={page} fill={paper} />
      <path d="M53 60h30" stroke="#1f7857" strokeWidth="7" strokeLinecap="round" />
      <path d="M53 79h61M53 92h36m17 0h8m-61 13h37m-37 13h25m-25 13h17" stroke="#6fb692" strokeWidth="4" strokeLinecap="round" />
    </g>
    <circle cx="117" cy="126" r="32" fill="#e95b4f" />
    <circle cx="117" cy="126" r="25" fill="none" stroke="#ffbe9d" strokeWidth="3" />
    <path d="M104 125l9 9 17-17" stroke="white" strokeWidth="6" fill="none" strokeLinecap="round" strokeLinejoin="round" />
  </>;
}
