import * as THREE from "three";
import { buildHeadwear, deflectLocks } from "./headwear";
import { buildTrails } from "./trails";
import type { Character, Costume } from "./characters";
import { buildBodice } from "./bodice";
import { buildFootwear } from "./footwear";
import { sunlit } from "./sunlit";
import { buildSkirt } from "./skirt";

// 按绑定姿态识别原网格的头发、脸和手。衣服和鞋采用新裁片，只有小葵佩戴挎包。
function regions(mesh: THREE.SkinnedMesh) {
  const g = mesh.geometry;
  if (g.getAttribute("costumeZone")) return;
  const { position, skinIndex } = g.attributes;
  const zones = new Float32Array(position.count);
  for (let i = 0; i < position.count; i++) {
    const name = mesh.skeleton.bones[skinIndex.getX(i)].name;
    // 原版高领和头部共用少量权重，保留头发，去掉下巴旁的领缘。
    const collar = position.getY(i) < .578 && Math.abs(position.getX(i)) < .073 &&
      position.getZ(i) > -.022 && position.getZ(i) < .113;
    // 新发束覆盖了原先贴肩的内卷。旧梢单独分区，避免插值时落入手部区而露出原色。
    if (/^hairS[LR]_[1234]$/.test(name) && position.getY(i) < .616 &&
      Math.abs(position.getX(i)) < .156 && position.getZ(i) > .035) zones[i] = 3;
    else if (/^hair/.test(name) || (name === "head" && !collar)) zones[i] = 2;
    else if (/Hand|Thumb|Index|Middle|Ring|Little/.test(name) || (/LowerArm/.test(name) && position.getY(i) < .342)) zones[i] = 1;
  }
  g.setAttribute("costumeZone", new THREE.BufferAttribute(zones, 1));
}

const palettes = {
  tide: ["1b2d54", "42689e", "68c6eb", "899bbd"],
  frost: ["756d96", "f5f5fb", "fcfaff", "eddfe3"],
  star: ["302d70", "6875c2", "e09be4", "c988c0"],
};
const marine = ["182c5a", "5194d8", "9cedff"];
const lilac = ["473160", "a986d0", "f9cffa"];
const irises = {
  tide: [marine, marine],
  frost: [lilac, lilac],
  star: [["541541", "ee59b0", "ffb7ed"], ["773619", "f3b33a", "fff0a0"]],
};
const rgb = (hex: string) => "vec3(" + hex.match(/../g)!.map((c) => (parseInt(c, 16) / 255).toFixed(4)).join(",") + ")";
// 星点直接沿绑定姿势的发片着色，随骨骼弯折，不产生独立悬浮的饰片。
const glints = `
  float glint(vec2 p, float radius, float pixel) {
    vec2 q = abs(p) / radius;
    float d = q.x + q.y + 7. * q.x * q.y;
    return 1. - smoothstep(.38, 1. + min(1.1, pixel / radius), d);
  }
`;
function artwork(id: Costume) {
  const [ink, mid, tip, fringe] = palettes[id].map(rgb);
  const [left, right] = irises[id];
  const tone = (i: number) => left === right ? rgb(left[i]) : `(vMapUv.x < .5 ? ${rgb(left[i])} : ${rgb(right[i])})`;
  // 每只眼单独检测原图瞳孔下方的琥珀色反光和上眼睑位置。闭眼、揉眼和打哈欠时保留睫毛和眼皮的原色。
  const face = `
    vec3 paint = sRGBTransferOETF(vec4(diffuseColor.rgb,1.)).rgb;
    float eyeX = vMapUv.x < .5 ? .329 : .678;
    vec2 eye = (vMapUv - vec2(eyeX,.585)) / vec2(.077,.081);
    float iris = (1.-smoothstep(.84,1.08,length(eye))) * smoothstep(.125,.21,paint.r-paint.b);
    vec3 probe = textureLod(map,vec2(eyeX,.630),0.).rgb;
    iris *= smoothstep(.32,.41,probe.r-probe.b);
    float lid = textureLod(map,vec2(eyeX,.51),0.).r;
    iris *= smoothstep(.50,.53,vMapUv.y-.054*step(.56,lid));
    float shade = dot(paint,vec3(.3,.57,.13));
    vec3 color = mix(${tone(0)}, ${tone(1)}, smoothstep(.2,.675,shade));
    color = mix(color,${tone(2)},smoothstep(.64,.86,shade));
    color = mix(color,vec3(1.),smoothstep(.86,.97,shade));
    diffuseColor.rgb = sRGBTransferEOTF(vec4(mix(paint,color,iris),1.)).rgb;`;
  const body = `
    ${id === "star" ? "float pixelWidth = fwidth(vCostume.y);" : ""}
    if(vRegion<.5||vRegion>2.5)discard;
    if(vRegion>1.5) {
      vec3 c = sRGBTransferOETF(vec4(diffuseColor.rgb,1.)).rgb;
      float lum = dot(c,vec3(.32,.54,.14));
      float mask = smoothstep(.21,.33,c.r-c.b);
      if(vCostume.y < .69 && abs(vCostume.x) < .105 && vCostume.z > .004) {
        // 下颌阴影与暖发色相近，避免侧面染上发梢的渐变色。
        mask *= smoothstep(.083,.126,c.g-c.b) * smoothstep(.598,.624,vCostume.y);
      }
      vec3 hair = mix(${ink},${mid},smoothstep(.27,.714,lum));
      float bangs = smoothstep(.035,.127,vCostume.z) * (1. - smoothstep(.61,.795,vCostume.y));
      hair = mix(hair,${fringe},bangs * .67);
      float ends = 1.-smoothstep(.307,.59,vCostume.y);
      hair = mix(hair,${tip},ends*.94);
      hair += (lum-.625)*(.43+.48*ends);
      float sheen = smoothstep(.651,.708,lum) * smoothstep(.73,.815,vCostume.y);
      hair = mix(hair,vec3(.91,.95,1.),sheen*${id === "tide" ? ".19" : ".27"});
      ${id === "star" ? `
        if(vCostume.y < .54 && abs(vCostume.x) > .14) {
          vec2 p = vec2(abs(vCostume.x),vCostume.y);
          p.y += vCostume.x > 0. ? .012 : 0.;
          float shine = glint(p-vec2(.204,.496),.007,pixelWidth)
              + glint(p-vec2(.221,.484),.0035,pixelWidth)
              + glint(p-vec2(.254,.444),.004,pixelWidth)
              + glint(p-vec2(.226,.397),.008,pixelWidth)
              + glint(p-vec2(.246,.38),.0038,pixelWidth)
              + glint(p-vec2(.275,.347),.007,pixelWidth)
              + glint(p-vec2(.233,.328),.004,pixelWidth);
          hair = mix(hair,vec3(1.,.975,.95),min(1.,shine));
        }` : ""}
      diffuseColor.rgb = sRGBTransferEOTF(vec4(clamp(mix(c,hair,mask),0.,1.),1.)).rgb;
    }`;
  // 改绑定空间的发长，后发仍由原来各节发骨带动。星铃外层卷发垂至裙边。
  const locks = `
    vCostume = position; vRegion = costumeZone;
    if (costumeZone > 1.5 && position.y < .60) {
      float k = 1. - smoothstep(.205,.6,position.y);
      transformed.y += k * ${id === "star" ? "-.092" : id === "tide" ? ".046" : ".041"};
      transformed.x *= 1. + k * ${id === "star" ? ".081" : "-.031"};
    }`;
  return { face, body, locks };
}

// 只在当前角色需要时挂载配件。保留原材质与面部远眼补偿，切回小葵不重载模型。
export function wardrobe(rig: THREE.Object3D) {
  const mesh = rig.getObjectByName("sunny") as THREE.SkinnedMesh;
  const flower = rig.getObjectByName("sunny_clip")!;
  const face = rig.getObjectByName("sunny_face") as THREE.Mesh;
  const inner = rig.getObjectByName("sunny_bagin");
  const bags = ["sunny_bag", "sunny_bagflap"].map((n) => rig.getObjectByName(n)!);
  const bodyMat = mesh.material as THREE.MeshBasicMaterial;
  const faceMat = face.material as THREE.MeshBasicMaterial;
  sunlit(mesh);
  const original = [bodyMat, faceMat].map((m) => ({ m, hook: m.onBeforeCompile, key: m.customProgramCacheKey }));
  let dress: ReturnType<typeof buildSkirt> | undefined;
  let top: THREE.Group | undefined;
  let shoes: THREE.Group | undefined;
  let previous: Character = "sunny";
  let hat: THREE.Group | undefined;
  let trails: ReturnType<typeof buildTrails> | undefined;
  function release(group?: THREE.Group) {
    group?.removeFromParent();
    group?.traverse((o) => {
      if (o instanceof THREE.Mesh) {
        o.geometry.dispose();
        o.material.dispose();
      }
    });
  }
  function change(id: Character) {
    if (previous === id) return;
    release(hat);
    release(trails?.group);
    release(dress?.group);
    release(top);
    release(shoes);
    hat = trails = dress = top = shoes = undefined;
    previous = id;
    flower.visible = id === "sunny";
    for (const { m, hook, key } of original) {
      m.onBeforeCompile = hook;
      m.customProgramCacheKey = key;
      m.needsUpdate = true;
    }
    for (const bag of bags) bag.visible = id === "sunny";
    if (inner) inner.visible = false;
    if (id === "sunny") return;
    regions(mesh);
    dress = buildSkirt(rig, id);
    top = buildBodice(rig, id);
    shoes = buildFootwear(rig, id);
    hat = buildHeadwear(rig, id);
    trails = buildTrails(rig, id);
    const { face: eyes, body, locks } = artwork(id);
    for (const { m, hook } of original) {
      const head = m === faceMat;
      m.customProgramCacheKey = () => "costume-" + id + (head ? "-eye" : "-fabric");
      m.onBeforeCompile = (sh, renderer) => {
        if (head) hook.call(m, sh, renderer);
        const vary = "varying vec3 vCostume; varying float vRegion;\n";
        if (!head) {
          sh.vertexShader = vary + "attribute float costumeZone;\n" + sh.vertexShader.replace("#include <begin_vertex>", "#include <begin_vertex>\n" + locks);
          sh.fragmentShader = vary + (id === "star" ? glints : "") + sh.fragmentShader;
        }
        sh.fragmentShader = sh.fragmentShader.replace("#include <color_fragment>", "#include <color_fragment>\n" + (head ? eyes : body));
      };
    }
  }
  function step(time: number, action: string, elapsed: number) {
    if (!trails) return;
    if (hat) deflectLocks(hat);
    dress?.step();
    trails.step(time, action, elapsed);
  }
  return { change, step, get id() { return previous; }, get hasBag() { return previous === "sunny"; } };
}
