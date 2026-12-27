import * as THREE from "three";
import type { Character } from "./characters";

// 手画符号的外轮廓和高光，避免不同设备的标点字体、基线和字重差异。
// 底色进深色轮廓，最外侧留一道浅边，在明暗背景和发丝上都能读清。
const marks = {
  bloom: ["#ffcb43", "#a65423",
    "M42 26C42 4 70 4 70 26C88 9 106 31 86 43C110 43 110 69 86 69C106 81 88 103 70 86C70 108 42 108 42 86C24 103 6 81 26 69C2 69 2 43 26 43C6 31 24 9 42 26Z",
    "M50 22L52 19"],
  bubble: ["#76d9ff", "#255587",
    "M99 56a43 43 0 1 0-86 0a43 43 0 1 0 86 0",
    "M29 47Q34 31 49 29 M82 66Q80 74 71 79"],
  emerald: ["#5ee2b5", "#256b64",
    "M56 10L94 43L56 102L18 43Z",
    "M31 43L56 23L48 43L56 79 M48 43H83"],
  question: ["#83d8ff", "#29446d",
    "M24 36C25 4 87 1 88 36Q89 54 69 62Q63 65 63 73H46Q44 57 58 50C79 41 69 27 57 28Q45 28 42 39Z M64 90a10 10 0 1 1-20 0a10 10 0 1 1 20 0",
    "M34 29Q39 18 54 19"],
  alert: ["#ffa454", "#693451",
    "M42 24C40 6 72 6 70 24L64 68Q56 73 48 68Z M67 89a11 11 0 1 1-22 0a11 11 0 1 1 22 0",
    "M51 23L52 38"],
  star: ["#ffcd43", "#9b552c",
    "M50 17Q56 3 62 17L72 36L94 39Q107 41 97 51L82 66L85 89Q87 101 74 95L56 85L35 96Q23 101 26 88L30 66L14 50Q5 41 18 39L40 36Z",
    "M25 48L46 44L55 26"],
  glint: ["#ffe466", "#aa5b24",
    "M51 16Q56 2 61 16C68 42 69 43 94 51Q107 56 94 61C69 68 67 70 61 96Q56 109 51 96C44 70 42 68 18 61Q5 56 18 51C42 43 44 42 51 16Z",
    "M38 55Q53 49 55 36"],
  puff: ["#f4fbff", "#55719b",
    "M13 72Q29 62 33 40C35 24 49 18 63 27C83 11 104 40 90 54C111 76 77 99 62 83Q44 76 15 83Z",
    "M44 43Q45 34 53 35 M68 34Q78 29 82 39"],
  drop: ["#66cbff", "#2c5989",
    "M51 18Q56 5 61 18C65 31 87 52 87 70A31 29 0 1 1 25 70C25 52 47 31 51 18Z",
    "M44 53Q34 67 40 77"],
};
type Mark = keyof typeof marks;

function drawMark(name: Mark) {
  const [fill, edge, path, shine] = marks[name];
  const canvas = document.createElement("canvas");
  canvas.width = canvas.height = 112;
  const c = canvas.getContext("2d")!;
  c.lineCap = c.lineJoin = "round";
  const outline = new Path2D(path);
  c.lineWidth = 16;
  c.strokeStyle = "#fffaf1";
  c.stroke(outline);
  c.lineWidth = 10;
  c.strokeStyle = edge;
  c.stroke(outline);
  c.fillStyle = fill;
  c.fill(outline);
  c.lineWidth = 6;
  c.strokeStyle = "#fff";
  c.stroke(new Path2D(shine));
  if (name === "bloom") {
    c.fillStyle = "#99502a";
    c.beginPath();
    c.arc(56, 56, 20, 0, 2 * Math.PI);
    c.fill();
  }
  const texture = new THREE.CanvasTexture(canvas);
  texture.colorSpace = THREE.SRGBColorSpace;
  return texture;
}

const spark: Record<Character, Mark> = { sunny: "bloom", tide: "bubble", frost: "emerald", star: "glint" };
const { smoothstep } = THREE.MathUtils;
const { sin, cos, PI } = Math;
const pulse = (t: number) => smoothstep(t, 0, .14) * (1 - smoothstep(t, .73, 1));

// 以头骨为锚点，图形始终面向镜头。只在播放时创建所需贴图，复用同一组精灵。
export function buildFlair(rig: THREE.Object3D) {
  const head = rig.getObjectByName("head")!;
  const layer = new THREE.Group();
  layer.visible = false;
  layer.position.set(0, .23, 0);
  head.add(layer);
  const textures: Partial<Record<Mark, THREE.CanvasTexture>> = {};
  const sprites: THREE.Sprite[] = [];
  const forward = new THREE.Vector3();
  let used = 0;

  function show(mark: Mark, x: number, y: number, size: number, tilt: number, opacity: number) {
    if (opacity <= 0) return;
    const map = textures[mark] ??= drawMark(mark);
    if (!sprites[used]) {
      const sprite = new THREE.Sprite(new THREE.SpriteMaterial({ map, depthTest: false, depthWrite: false, toneMapped: false }));
      sprite.renderOrder = 5 + used;
      layer.add(sprite);
      sprites.push(sprite);
    }
    const s = sprites[used++];
    s.visible = true;
    s.material.map = map;
    s.material.rotation = tilt;
    s.material.opacity = opacity;
    s.position.set(x, y, 0);
    s.scale.setScalar(size);
  }

  function step(action: string, progress: number, reduced: boolean, character: Character) {
    layer.visible = false;
    if (reduced) return;
    used = 0;
    if (action === "idle_sneeze") {
      // 头部下冲后气团散开，回弹时额角甩出一滴汗。侧视跟着朝向，背面收起。
      rig.getWorldDirection(forward);
      const side = forward.x > .24 ? 1 : -1;
      const visibility = smoothstep(forward.z, -.48, -.12);
      for (let i = 0; i < 3; i++) {
        const t = (progress - .39 - i * .011) / .17;
        const lift = 1 - (1 - t) ** 2;
        show("puff", side * (.126 + lift * (.211 - i * .034)), -.132 - lift * (.044 + .076 * i),
          (.13 - .022 * i) * (.64 + .64 * t), (side > 0 ? -.85 : 2.55) - side * i * .4, visibility * pulse(t));
      }
      const t = (progress - .51) / .24;
      show("drop", .234 + t * .067, .131 - .13 * t * t, .114, -.34, pulse(t));
    } else if (action === "work_snoop") {
      const found = progress > .73;
      const t = found ? (progress - .73) / .19 : (progress - .16) / .29;
      const pop = sin(PI * smoothstep(t, 0, .36));
      show(found ? "alert" : "question", found ? .304 : -.281, .108 + pop * .044,
        .175 + .024 * pop, found ? -.21 : .21 + .12 * sin(8 * t), pulse(t));
    } else if (action === "idle_dizzy") {
      // 三颗星交替绕到额前，转到脑后时缩小、淡出。
      const t = (progress - .18) / .57;
      for (let i = 0; i < 3; i++) {
        const angle = (1.6 * t + i / 3) * PI * 2;
        const depth = sin(angle);
        show("star", .276 * cos(angle), .178 - .051 * depth + .025 * cos(angle),
          .106 + .023 * depth, angle * .68, pulse(t) * smoothstep(depth, -.92, -.23));
      }
    } else if (action === "work_aha") {
      // 食指抬起时弹出各自的花、泡泡、宝石或星芒，两颗伴星依次点亮。
      for (let i = 0; i < 3; i++) {
        const t = (progress - .35 - i * .055) / .34;
        const pop = sin(PI * smoothstep(t, 0, .46));
        show(i === 0 ? spark[character] : "glint", i === 0 ? -.282 : i === 1 ? -.352 : .275, (i === 0 ? .081 : i === 1 ? -.013 : .12) + t * .07,
          (i === 0 ? .167 : .089) * (.86 + .37 * pop), .34 - t * .65, pulse(t));
      }
    }
    if (!used) return;
    head.getWorldQuaternion(layer.quaternion).invert();
    layer.visible = true;
    for (let i = used; i < sprites.length; i++) sprites[i].visible = false;
  }

  function dispose() {
    layer.removeFromParent();
    for (const sprite of sprites) sprite.material.dispose();
    for (const texture of Object.values(textures)) texture.dispose();
  }
  return { step, dispose };
}
