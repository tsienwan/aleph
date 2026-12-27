import * as THREE from "three";

// 时间按 30 帧计，角度用度数。相邻段同向时带着速度穿过关键点，换向时才停。
type Key = [frame: number, value: number];
function curve(...keys: Key[]) {
  const speed = keys.map(([t, y], i) => {
    if (!i || i === keys.length - 1) return 0;
    const [a, x] = keys[i - 1], [b, z] = keys[i + 1];
    const l = (y - x) / (t - a), r = (z - y) / (b - t);
    return l * r > 0 ? 2 * l * r / (l + r) : 0;
  });
  return (frame: number) => {
    if (frame <= keys[0][0]) return keys[0][1];
    const j = keys.findIndex(([t]) => t >= frame);
    if (j < 0) return keys[keys.length - 1][1];
    const [a, x] = keys[j - 1], [b, y] = keys[j];
    const u = (frame - a) / (b - a);
    return x + (y - x) * u * u * (3 - 2 * u) + (b - a) * u * (1 - u) * ((1 - u) * speed[j - 1] - u * speed[j]);
  };
}

// 上身前倾、点头、转头、侧探、抬肩和张臂各自有节拍。喷嚏时只用右手遮挡，另一只手自然张开找平衡。
const sneeze = {
  name: "idle_sneeze", frames: 96,
  bow: curve([0, 0], [13, 3], [29, -6], [34, -5], [40, 15], [46, 6], [50, 8], [58, 1], [70, 2], [87, 0]),
  nod: curve([0, 0], [14, 4], [25, -5], [33, -7], [41, 6], [48, -3], [56, 2], [68, -2], [77, 2], [89, 0]),
  turn: curve([0, 0], [16, -5], [33, 2], [40, -7], [50, 3], [55, -12], [60, 10], [65, -7], [70, 4], [76, 0]),
  tilt: curve([0, 0], [16, -5], [34, 2], [41, 6], [50, -2], [56, 5], [61, -4], [66, 3], [72, -2], [85, 0]),
  shrug: curve([0, 0], [16, 5], [31, 11], [36, 9], [41, 1], [47, 6], [51, 0], [57, 3], [68, 0]),
  spread: curve([0, 0], [17, .12], [31, .45], [36, .38], [42, 1], [50, .3], [58, .42], [70, .09], [83, 0]),
  cover: curve([0, 0], [12, .04], [25, .42], [35, .93], [40, 1], [46, .91], [60, .38], [74, .04], [87, 0]),
};
const snoop = {
  name: "work_snoop", frames: 144,
  bow: curve([0, 0], [17, 8], [38, 12], [49, 10], [61, 5], [83, 11], [97, 14], [108, -3], [116, 3], [137, 0]),
  nod: curve([0, 0], [15, 3], [31, -10], [41, -4], [50, -8], [62, 1], [82, -9], [96, -5], [107, -8], [115, 3], [128, -2], [137, 0]),
  turn: curve([0, 0], [15, 3], [29, -23], [40, -17], [49, -22], [63, 0], [79, 23], [95, 17], [101, 20], [109, -3], [120, 2], [135, 0]),
  tilt: curve([0, 0], [16, -2], [34, 16], [43, 11], [50, 14], [63, 2], [84, -16], [97, -11], [108, 4], [118, -2], [133, 0]),
  shrug: curve([0, 0], [17, 3], [33, 6], [51, 2], [64, 0], [85, 5], [101, 2], [108, 12], [118, 3], [131, 0]),
  spread: curve([0, 0], [15, .24], [35, .83], [51, .69], [65, .22], [85, .81], [100, .53], [109, 1], [116, .44], [138, 0]),
  cover: () => 0,
};

// 直接在绑定骨架的局部转轴上编排，脚和髋不动。只生成改动的旋转轨，不修改现场姿态。
export function antics(rig: THREE.Object3D): THREE.AnimationClip[] {
  const { bones, boneInverses } = (rig.getObjectByName("sunny") as THREE.SkinnedMesh).skeleton;
  const bind = new Map(bones.map((bone, i) => {
    const local = boneInverses[i].clone().invert();
    const parent = bones.indexOf(bone.parent as THREE.Bone);
    if (parent >= 0) local.premultiply(boneInverses[parent]);
    return [bone.name, new THREE.Quaternion().setFromRotationMatrix(local).normalize()] as const;
  }));
  return [sneeze, snoop].map(({ name, frames, bow, nod, turn, tilt, shrug, spread, cover }) => {
    const times = Float32Array.from({ length: frames + 1 }, (_, f) => f / 30);
    const tracks: THREE.QuaternionKeyframeTrack[] = [];
    const q = new THREE.Quaternion(), e = new THREE.Euler(), rad = THREE.MathUtils.DEG2RAD;
    function joint(bone: string, angles: (f: number) => [number, number, number]) {
      const base = bind.get(bone)!;
      const values = new Float32Array(4 * times.length);
      for (let f = 0; f <= frames; f++) {
        const [x, y, z] = angles(f);
        q.setFromEuler(e.set(rad * x, rad * y, rad * z)).premultiply(base).toArray(values, 4 * f);
      }
      tracks.push(new THREE.QuaternionKeyframeTrack(bone + ".quaternion", times, values));
    }
    joint("spine", f => [.6 * bow(f), .13 * turn(f), .42 * tilt(f)]);
    joint("chest", f => [.4 * bow(f), .16 * turn(f), .21 * tilt(f)]);
    joint("neck", f => [.32 * nod(f), .22 * turn(f), .12 * tilt(f)]);
    joint("head", f => [.68 * nod(f), .49 * turn(f), .25 * tilt(f)]);
    for (const side of ["left", "right"]) {
      const s = side === "left" ? 1 : -1;
      const hand = (f: number) => s < 0 ? cover(f) : 0;
      const reach = (f: number) => spread(f) * (1 - hand(f)) * (1 + s * tilt(f) / 35);
      joint(side + "Shoulder", f => [0, 0, s * (shrug(f) + 10 * hand(f))]);
      joint(side + "UpperArm", f => [19 * reach(f) + 83 * hand(f), 0, s * (-4 + 14 * reach(f) + 22 * hand(f))]);
      joint(side + "LowerArm", f => [7 + 24 * reach(f - 2) + 60 * hand(f), 0, s * (4 - 23 * hand(f))]);
      joint(side + "Hand", f => [-16 * reach(f - 3) + 12 * hand(f), s * (6 * reach(f) + 4 * hand(f)), -s * 17 * reach(f)]);
      for (const [i, finger] of ["Index", "Middle", "Ring", "Little"].entries()) {
        const curl = (f: number) => 8 + 2 * i + (6 + i) * hand(f) - 5 * reach(f - 3);
        joint(side + finger + "1", f => [-curl(f), 0, s * (1.5 - i) * (3 + 3 * reach(f))]);
        joint(side + finger + "2", f => [-curl(f) - 3, 0, 0]);
      }
    }
    // 发根随头转，发中和发尾依次滞后。向前探身时抵消一部分倾角，避免后发整片抬起。
    for (const lock of ["B0", "BL1", "BL2", "BR1", "BR2", "SL", "SR"]) {
      const side = lock.startsWith("S");
      for (const n of [2, 3, 4]) {
        joint("hair" + lock + "_" + n, f => {
          const lag = f - 2 * (n - 1);
          const lift = bow(f) + nod(f);
          return [
            (side ? .09 : .19) * lift + .12 * (lift - bow(lag) - nod(lag)),
            .14 * (turn(f) - turn(lag)),
            -.16 * tilt(f) + .18 * (tilt(lag) - tilt(f)),
          ];
        });
      }
    }
    return new THREE.AnimationClip(name, frames / 30, tracks);
  });
}
