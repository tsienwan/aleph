// 智能体的形象：一块纯色的软形状，加一双会转的眼睛。十二种形状配十种颜色，存成“形状.颜色”，全在这里画，不用图片。
// Hostower 里是同一份，要改两边一起改。眼睛像贴在球面上：看向哪边，位置、宽窄和歪的角度一起变（pose）。
// live 时它自己东张西望，follow 时目光跟着指针走、点一下会乐；mood 是它现在在干什么。眨眼、呼吸、跳在 styles/botface.css。
import { memo, useEffect, useRef, useState } from "react";
import type { CSSProperties, ReactNode } from "react";

const colors: Record<string, string> = {
  ink: "var(--text)", brown: "#9a6b45", red: "#ff3a4c", orange: "#ff6b1c", amber: "#ffa50a", green: "#10c46d", teal: "#0ab5a4", blue: "#1b86ff", violet: "#8d5cff", pink: "#ff41a1",
};

/** 看向哪边：左右、上下、歪头，都是度。 */
type Look = [yaw: number, pitch: number, roll: number];
/** 形状；眼睛能走多远（圆的是 1）、中心在哪、平时看向哪边；戴皇冠时往下多贴几格（右上角缺一块的形状要，不然悬空）。 */
type Shape = { d: ReactNode; reach?: number; y?: number; x?: number; look: Look; crown?: number };
const soft = (w: number) => ({ strokeWidth: w, strokeLinejoin: "round" as const });
/** 一圈小圆拼成的：花、三叶草。 */
const petals = (n: number, dist: number, r: number, turn = 0) => Array.from({ length: n }, (_, i) => {
  const a = ((turn + (i * 360) / n) * Math.PI) / 180;
  return <circle key={i} cx={+(32 + dist * Math.sin(a)).toFixed(2)} cy={+(32 - dist * Math.cos(a)).toFixed(2)} r={r} />;
});
/** 正多边形或者星星的顶点。 */
const points = (n: number, out: number, inn = 0, turn = 0) => Array.from({ length: inn ? n * 2 : n }, (_, i) => {
  const a = ((turn + (i * 360) / (inn ? n * 2 : n)) * Math.PI) / 180, r = inn && i % 2 ? inn : out;
  return (32 + r * Math.sin(a)).toFixed(2) + "," + (32 - r * Math.cos(a)).toFixed(2);
}).join(" ");
const shapes: Record<string, Shape> = {
  ball: { d: <circle cx="32" cy="32" r="27" />, look: [26, 20, -22] },
  cloud: { d: <><circle cx="17" cy="38" r="13" /><circle cx="33" cy="25" r="16.5" /><circle cx="48.5" cy="38.5" r="12.5" /><rect x="17" y="33" width="31.5" height="18" /></>, reach: 0.72, y: 2, look: [-14, 6, 0], crown: 4.6 },
  tile: { d: <rect x="10" y="10" width="44" height="44" rx="12" transform="rotate(-11 32 32)" />, reach: 0.82, look: [18, 12, -11], crown: 1.6 },
  arch: { d: <path d="M8 31a24 24 0 0 1 48 0v17a9 9 0 0 1-9 9H17a9 9 0 0 1-9-9z" />, reach: 0.85, y: -2, look: [-14, 14, 0], crown: 2.8 },
  drop: { d: <path d="M22 8c2.5-3.5 7.5-3.5 11-1 8 5.5 24 14.5 24 29.5C57 49 46.5 58 33 58S8.5 49.5 8.5 36.5C8.5 25 16 17 22 8z" />, reach: 0.82, x: 1, y: 4, look: [20, 14, -16], crown: 3.7 },
  bean: { d: <ellipse cx="32" cy="32" rx="28.5" ry="20.5" transform="rotate(-16 32 32)" />, reach: 0.78, look: [24, 12, -16], crown: 1.9 },
  wedge: { d: <polygon points={points(3, 21, 0, 82)} {...soft(19)} />, reach: 0.56, x: -2, look: [16, 8, -8], crown: 6.5 },
  hex: { d: <polygon points={points(6, 23.5, 0, 14)} {...soft(9)} />, reach: 0.82, look: [-18, 14, 14] },
  clover: { d: <><circle cx="32" cy="32" r="12" />{petals(4, 16, 11.6, 6)}</>, reach: 0.72, look: [16, 12, -14] },
  bloom: { d: <><circle cx="32" cy="32" r="17" />{petals(6, 19.5, 8.6, 8)}</>, reach: 0.7, look: [-14, 10, 12] },
  spark: { d: <path d="M32 9.5C35 23 41 29 54.5 32 41 35 35 41 32 54.5 29 41 23 35 9.5 32 23 29 29 23 32 9.5z" transform="rotate(10 32 32)" {...soft(13)} />, reach: 0.5, look: [12, 6, -12] },
  burst: { d: <polygon points={points(5, 22, 14.5, 6)} {...soft(12)} />, reach: 0.62, y: 1, look: [14, 8, -10] },
};
export const faceShapes = Object.keys(shapes);
export const faceColors = Object.keys(colors);
export const parseFace = (face?: string): [string, string] => {
  const [s, c] = (face ?? "").split(".");
  return [shapes[s] ? s : "ball", colors[c] ? c : "ink"];
};
/** 皇冠往下多贴几格（64 格里的）；不是智能体的是 0。 */
export const crownSink = (face?: string) => (face ? shapes[parseFace(face)[0]].crown ?? 0 : 0);
/** 它的颜色。 */
export const faceColor = (face?: string) => colors[parseFace(face)[1]];
export function randomFace(not?: string): string {
  const any = (list: string[]) => list[Math.floor(Math.random() * list.length)];
  const [s, c] = (not ?? "").split(".");
  return any(faceShapes.filter((x) => x !== s)) + "." + any(faceColors.filter((x) => x !== c));
}

const rad = Math.PI / 180, GAP = 15.5; // 两只眼睛各偏开多少度
/** 把“看向哪边”换成三个 transform：整张脸歪多少，两只眼睛各在哪、多宽。 */
function pose(p: Shape, [yaw, pitch, roll]: Look): [string, string, string] {
  const R = 25 * (p.reach ?? 1), up = Math.cos(pitch * rad);
  const eye = (side: number) => {
    const a = yaw * (p.reach ?? 1) + side * GAP;
    return `translate(${(25 * Math.sin(a * rad) * up + (R - 25) * Math.sin(yaw * rad) * 0.4).toFixed(2)}px, ${(-R * Math.sin(pitch * rad)).toFixed(2)}px) scale(${Math.max(0.5, Math.cos(a * rad)).toFixed(3)}, ${Math.max(0.72, up).toFixed(3)})`;
  };
  return [`translate(${32 + (p.x ?? 0)}px, ${32 + (p.y ?? 0)}px) rotate(${roll.toFixed(1)}deg)`, eye(-1), eye(1)];
}

export type Mood = "idle" | "busy" | "sleep" | "happy";
/** size 是边长（像素）。 */
export const BotFace = memo(function BotFace({ face, size = 22, live, follow, mood = "idle", className }: { face?: string; size?: number; live?: boolean; follow?: boolean; mood?: Mood; className?: string }) {
  const svg = useRef<SVGSVGElement>(null), body = useRef<SVGGElement>(null), head = useRef<SVGGElement>(null), left = useRef<SVGGElement>(null), right = useRef<SVGGElement>(null);
  const [late] = useState(() => (Math.random() * -6).toFixed(2) + "s"); // 几个放在一起时不要一齐眨眼
  const [joy, setJoy] = useState(0);
  const [s, c] = parseFace(face), p = shapes[s];
  const rest: Look = mood === "sleep" ? [p.look[0] * 0.4, -16, p.look[2] * 0.6] : p.look;
  const [h0, l0, r0] = pose(p, rest);

  useEffect(() => {
    const look = (to: Look) => {
      const [h, l, r] = pose(p, to);
      if (!head.current || !left.current || !right.current || !body.current) return;
      head.current.style.transform = h;
      left.current.style.transform = l;
      right.current.style.transform = r;
      body.current.style.transform = `translate(${(to[0] * 0.045).toFixed(2)}px, ${(-to[1] * 0.045).toFixed(2)}px) rotate(${(to[2] * 0.3).toFixed(1)}deg)`;
      // 戴着皇冠的，皇冠跟着身子一起歪、一起呼吸（皇冠是紧挨在后面的另一个元素，它的位置按平时的样子摆好，这里只给差多少）。
      const crown = svg.current?.nextElementSibling;
      if (!(crown instanceof SVGElement) || !crown.classList.contains("lead-mark")) return;
      [["--tx", (to[0] - p.look[0]) * 0.045], ["--ty", (p.look[1] - to[1]) * 0.045], ["--roll", (to[2] - p.look[2]) * 0.3]].forEach(([k, v]) => crown.style.setProperty(k as string, (v as number).toFixed(2)));
      crown.style.setProperty("--bf-late", late);
    };
    look(rest);
    if (!live || mood === "sleep" || matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    let timer = 0, raf = 0, k = 0, held = 0;
    const span = (n: number) => (Math.random() * 2 - 1) * n;
    const wander = () => {
      if (Date.now() > held) {
        if (mood === "busy") look([++k % 2 ? 30 : -30, -8 + span(5), span(5)]); // 像在一行一行看东西
        else look(Math.random() < 0.3 ? p.look : [span(54), span(32), span(20)]);
      }
      timer = window.setTimeout(wander, mood === "busy" ? 620 : 1100 + Math.random() * 2800);
    };
    timer = window.setTimeout(wander, mood === "busy" ? 60 : 400 + Math.random() * 1800);
    const see = (e: PointerEvent) => {
      held = Date.now() + 2500; // 指针停下一会儿，它又自己看别处
      cancelAnimationFrame(raf);
      raf = requestAnimationFrame(() => {
        const r = svg.current?.getBoundingClientRect();
        if (!r) return;
        const dx = e.clientX - r.left - r.width / 2, dy = e.clientY - r.top - r.height / 2, far = Math.hypot(dx, dy) || 1, q = Math.min(1, far / 180);
        look([(dx / far) * q * 56, (-dy / far) * q * 40, (dx / far) * q * -12]);
      });
    };
    if (follow) window.addEventListener("pointermove", see, { passive: true });
    return () => { clearTimeout(timer); cancelAnimationFrame(raf); window.removeEventListener("pointermove", see); };
  }, [s, live, follow, mood]);
  useEffect(() => { if (follow) setJoy((n) => n + 1); }, [follow, face]); // 刚见面、换了样子，先跳一下打招呼
  useEffect(() => {
    if (!joy) return;
    const h = setTimeout(() => setJoy(0), 900);
    return () => clearTimeout(h);
  }, [joy]);

  const eye = <><rect className="bf-open" x="-3.2" y="-6.8" width="6.4" height="13.6" rx="3.2" /><path className="bf-arc" d="M-4.2 2.8q4.2-8.6 8.4 0" /><path className="bf-shut" d="M-3.6 1h7.2" /></>;
  return (
    <svg ref={svg} className={"bot-face m-" + (joy ? "happy" : mood) + (live ? " live" : "") + (c === "ink" ? " ink" : "") + (className ? " " + className : "")} width={size} height={size} viewBox="0 0 64 64" aria-hidden="true" style={{ "--bf-late": late } as CSSProperties}
      onPointerDown={follow ? () => setJoy((n) => n + 1) : undefined}>
      <g className="bf-hop"><g className="bf-breath">
        <g ref={body} className="bf-body" fill={colors[c]} stroke={colors[c]} strokeWidth="0">{p.d}</g>
        <g ref={head} className="bf-eyes" style={{ transform: h0 }}><g ref={left} className="bf-eye" style={{ transform: l0 }}>{eye}</g><g ref={right} className="bf-eye" style={{ transform: r0 }}>{eye}</g></g>
      </g></g>
    </svg>
  );
});
