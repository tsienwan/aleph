import * as THREE from "three";

// 只在裁衣时调整上衣前片，门襟、滚边和衣饰随布料一起移动。领口、肩头、腰封不变。
export function fitFront(x: number, y: number, z: number): [number, number] | undefined {
  if (y <= .397 || y >= .513 || z <= .033 || Math.abs(x) >= .117) return;
  const { smoothstep } = THREE.MathUtils;
  const rise = smoothstep(y, .397, .456) * (1 - smoothstep(y, .456, .513));
  const ease = rise * smoothstep(z, .033, .086) * (1 - smoothstep(Math.abs(x), .081, .117));
  return [x * (1 + .05 * ease), z + .009 * ease];
}

// 在小葵骨架的绑定空间里裁剪。每件衣物共用一张索引表、一份顶点色和原来的骨架。
export type Weights = [string, number][];
export class Tailor {
  private body: THREE.SkinnedMesh;
  private bones: Map<string, number>;
  private positions: number[] = [];
  private colors: number[] = [];
  private joints: number[] = [];
  private weights: number[] = [];
  private indices: number[] = [];
  private tint = new THREE.Color();

  constructor(rig: THREE.Object3D) {
    this.body = rig.getObjectByName("sunny") as THREE.SkinnedMesh;
    this.bones = new Map(this.body.skeleton.bones.map((b, i) => [b.name, i]));
  }

  vertex(x: number, y: number, z: number, hex: number, light: number, weights: Weights) {
    this.positions.push(x, y, z);
    const c = this.tint.setHex(hex);
    this.colors.push(c.r * light, c.g * light, c.b * light);
    if (weights.length > 4) throw new Error("衣物顶点至多绑定四根骨骼");
    for (const [name, weight] of weights) {
      const bone = this.bones.get(name);
      if (bone === undefined) throw new Error("找不到衣物骨骼 " + name);
      this.joints.push(bone);
      this.weights.push(weight);
    }
    for (let i = weights.length; i < 4; i++) {
      this.joints.push(0);
      this.weights.push(0);
    }
    return this.positions.length / 3 - 1;
  }

  tri(a: number, b: number, c: number) {
    this.indices.push(a, b, c);
  }

  join(a: number[], b: number[], loop = true) {
    for (let i = 0; i < a.length - (loop ? 0 : 1); i++) {
      const j = (i + 1) % a.length;
      this.indices.push(a[i], b[i], b[j], a[i], b[j], a[j]);
    }
  }

  mesh() {
    const g = new THREE.BufferGeometry();
    g.setAttribute("position", new THREE.Float32BufferAttribute(this.positions, 3));
    g.setAttribute("color", new THREE.Float32BufferAttribute(this.colors, 3));
    g.setAttribute("skinIndex", new THREE.Uint16BufferAttribute(this.joints, 4));
    g.setAttribute("skinWeight", new THREE.Float32BufferAttribute(this.weights, 4));
    g.setIndex(this.indices);
    const m = new THREE.SkinnedMesh(g, new THREE.MeshBasicMaterial({ vertexColors: true, side: THREE.DoubleSide }));
    m.bind(this.body.skeleton, this.body.bindMatrix);
    m.frustumCulled = false;
    m.normalizeSkinWeights();
    return m;
  }
}
