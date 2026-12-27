import * as THREE from "three";

type Angles = [number, number, number];
const { PI, sin, cos } = Math;
const { smoothstep, DEG2RAD } = THREE.MathUtils;
const pulse = (t: number, a: number, b: number, c: number, d: number) =>
  smoothstep(t, a, b) * (1 - smoothstep(t, c, d));

// 从载入模型时的骨骼原位出发。姿势只驱动用到的骨骼，双脚固定，首尾回到原位。
function gesture(rig: THREE.Object3D, name: string, duration: number) {
  const tracks: THREE.QuaternionKeyframeTrack[] = [];
  const frames = Math.round(duration * 15);
  const times = Float32Array.from({ length: frames + 1 }, (_, i) => duration * i / frames);
  const euler = new THREE.Euler(), q = new THREE.Quaternion();
  function rotate(joint: string, pose: (t: number) => Angles) {
    const rest = rig.getObjectByName(joint)!.quaternion;
    const values = new Float32Array(times.length * 4);
    times.forEach((time, i) => {
      const [x, y, z] = pose(time);
      euler.set(x * DEG2RAD, y * DEG2RAD, z * DEG2RAD);
      q.setFromEuler(euler).premultiply(rest).toArray(values, i * 4);
    });
    tracks.push(new THREE.QuaternionKeyframeTrack(joint + ".quaternion", times, values));
  }
  function hair(lean: (t: number) => number, nod: (t: number) => number) {
    // 后发和鬓发各分两节回摆，动作停下后发梢再慢半拍归位。
    for (const chain of ["B0", "BL1", "BR1", "BL2", "BR2", "SL", "SR"]) {
      rotate("hair" + chain + "_1", t => [.3 * nod(t - .08), 0, -.43 * lean(t - .08)]);
      rotate("hair" + chain + "_2", t => [.24 * nod(t - .17), 0, -.35 * lean(t - .17)]);
    }
  }
  return { rotate, hair, clip: () => new THREE.AnimationClip(name, duration, tracks) };
}

function dizzy(rig: THREE.Object3D) {
  const { rotate, hair, clip } = gesture(rig, "idle_dizzy", 3.6);
  // 两次失衡后小幅回正。上身先倾斜，脑袋画圈，双臂往另一边找平衡。
  const reach = (t: number) => pulse(t, .27, .79, 2.46, 3.22);
  const phase = (t: number) => (t - .8) * PI / .8;
  const sway = (t: number) => reach(t) * cos(phase(t)) * (1 - .48 * smoothstep(t, 1.58, 2.58));
  const bob = (t: number) => reach(t) * sin(phase(t));
  rotate("spine", t => [3 * reach(t), 2 * bob(t), 7 * sway(t)]);
  rotate("chest", t => [2 * bob(t), 0, 3 * sway(t - .06)]);
  rotate("head", t => [7 * bob(t - .1), -14 * bob(t), 9 * sway(t - .11)]);
  hair(t => 19 * sway(t), t => 9 * bob(t));
  for (const side of ["right", "left"]) {
    const s = side === "right" ? 1 : -1;
    rotate(side + "Shoulder", t => [0, 0, -6 * s * reach(t) - 4 * sway(t)]);
    rotate(side + "UpperArm", t => [24 * reach(t), -6 * s * reach(t), -32 * s * reach(t) - 27 * sway(t - .12)]);
    rotate(side + "LowerArm", t => [13 * reach(t), 12 * s * bob(t), -6 * s * reach(t) - 11 * bob(t) - 4 * sway(t - .14)]);
    rotate(side + "Hand", t => [8 * reach(t), 0, 11 * s * reach(t) + 16 * sway(t - .17)]);
  }
  return clip();
}

function aha(rig: THREE.Object3D) {
  const { rotate, hair, clip } = gesture(rig, "work_aha", 3);
  // 略低头蓄势，抬头和抬肘错开，指尖在最高点轻点一下。
  const ponder = (t: number) => pulse(t, .1, .66, .8, 1.1);
  const lift = (t: number) => pulse(t, .82, 1.23, 2.04, 2.65);
  const tap = (t: number) => pulse(t, 1.3, 1.52, 1.54, 1.76);
  const nod = (t: number) => 9 * ponder(t) - 7 * lift(t) + 5 * tap(t);
  const tilt = (t: number) => 6 * ponder(t) - 8 * lift(t);
  rotate("spine", t => [3 * ponder(t) - 2 * lift(t), 0, .28 * tilt(t)]);
  rotate("head", t => [nod(t), -8 * lift(t), tilt(t)]);
  hair(tilt, nod);
  rotate("leftUpperArm", t => [6 * lift(t), 0, 9 * lift(t)]);
  rotate("rightShoulder", t => [0, 0, -8 * lift(t)]);
  rotate("rightUpperArm", t => [50 * lift(t), 0, -16 * lift(t) + 5 * tap(t)]);
  rotate("rightLowerArm", t => [18 * lift(t), -20 * lift(t), -61 * lift(t - .03)]);
  rotate("rightHand", t => [3 * lift(t), 5 * lift(t), -22 * lift(t - .08) + 7 * tap(t)]);
  for (const [finger, base, tip] of [
    ["Thumb", 38, 32], ["Index", 19, 4], ["Middle", 78, 82], ["Ring", 81, 80], ["Little", 83, 78],
  ] as const) {
    rotate("right" + finger + "1", t => [-base * lift(t), 0, (finger === "Thumb" ? 17 : 0) * lift(t)]);
    rotate("right" + finger + "2", t => [-tip * lift(t), 0, 0]);
  }
  return clip();
}

export function gags(rig: THREE.Object3D): THREE.AnimationClip[] {
  return [dizzy(rig), aha(rig)];
}
