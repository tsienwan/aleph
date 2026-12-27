import * as THREE from "three";
import type { Face } from "./sunny";

// 帧号与动作关键帧统一为 30 帧/秒。工作小剧场只演一次，随后回到常规动作。
export const reactions: Record<string, [number, Face][]> = {
  idle_sneeze: [[13, "neutral"], [24, "half"], [31, "yawn_small"], [35, "open"], [47, "blink_calm"],
    [52, "talk"], [68, "drowsy"], [74, "half"], [78, "blink"], [88, "shut"], [96, "neutral"]],
  idle_dizzy: [[10, "neutral"], [19, "half"], [82, "blink_calm"], [88, "blink"], [91, "half"], [101, "shut"], [108, "neutral"]],
  work_snoop: [[17, "work"], [29, "half"], [47, "neutral"], [61, "work"], [65, "blink"], [78, "half"],
    [101, "work"], [108, "talk"], [120, "open"], [130, "happy"], [144, "neutral"]],
  work_aha: [[9, "work"], [26, "half"], [32, "blink"], [42, "open"], [62, "happy"], [68, "blink"], [90, "neutral"]],
};

// 特殊表情直接画在面部材质里，跟随转头、远眼补偿和原来的遮挡关系。
export function comicEyes(material: THREE.MeshBasicMaterial) {
  const base = material.onBeforeCompile;
  const mode = { value: 0 };
  material.onBeforeCompile = (shader, renderer) => {
    base.call(material, shader, renderer);
    shader.uniforms.uComic = mode;
    shader.fragmentShader = "uniform float uComic;\n" + shader.fragmentShader.replace("#include <color_fragment>", `
      #include <color_fragment>
      if (uComic > 0.) {
        float side = vMapUv.x < .5 ? -1. : 1.;
        vec2 eye = vec2(side*(vMapUv.x - .5), vMapUv.y);
        if (uComic < 2.5) {
          vec2 p = (eye - vec2(.192, .605)) / .088;
          vec3 skin = texture2D(map, vec2(vMapUv.x, .533)).rgb;
          float clear = (1.-smoothstep(.95,1.38,abs(p.x))) * (1.-smoothstep(.48,.78,abs(p.y)));
          diffuseColor.rgb = mix(diffuseColor.rgb, skin, clear);
          float d;
          if (uComic < 1.5) {
            vec2 v = vec2(p.x, abs(p.y));
            vec2 a = v + vec2(.68,0.), b = vec2(1.35,.61);
            d = length(a - b*clamp(dot(a,b)/dot(b,b),0.,1.));
          } else {
            float r = length(p);
            float t = r * 1.75 - atan(p.y, p.x + .0001) / 6.283185;
            d = min(r, max(r-.91, abs(fract(t+.5)-.5)/1.75));
          }
          float aa = max(.025, fwidth(p.x)*.55);
          diffuseColor.rgb = mix(diffuseColor.rgb, vec3(.066,.023,.04), 1.-smoothstep(.139-aa,.139+aa,d));
        } else {
          vec2 p = abs((eye-vec2(.174,.579)) / .061);
          float star = p.x + p.y + 3.*p.x*p.y;
          diffuseColor.rgb = mix(diffuseColor.rgb, vec3(1.,.91,.52), 1.-smoothstep(.8,1.16,star));
        }
      }`);
  };
  return (action: string, face: Face, reduced: boolean) => {
    mode.value = reduced ? 0 : action === "idle_sneeze" && face === "blink_calm" ? 1
      : action === "idle_dizzy" && face === "blink_calm" ? 2
      : action === "work_aha" && face === "open" ? 3 : 0;
  };
}
