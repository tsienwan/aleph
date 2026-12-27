import * as THREE from "three";
import { fitFront } from "./tailor";

// 用绑定姿势定位褶纹。坐下时裙片会做形变，花边和双线仍沿用原贴图，避免游动。
const pigment = `
  vec3 paint = diffuseColor.rgb;
  if (vSunMask.x > 0.) {
    float cloth = vSunMask.x * smoothstep(.13, .28, paint.r - paint.b);
    float angle = atan(abs(vSunRest.x) + .00001, vSunRest.z - .043);
    float fold = cos(12. * angle);
    float waist = smoothstep(.298, .377, vSunRest.y);
    float light = 1. + .086 * fold - .165 * smoothstep(.55, 1., -fold) - .17 * waist;
    // 杏色双线与棕布共用褶影，只提亮原有织带的浅色部分。
    float trim = smoothstep(.19, .345, paint.g) * (1. - smoothstep(.262, .292, vSunRest.y));
    vec3 fabric = mix(paint, vec3(.944, .494, .259), .55 * trim);
    diffuseColor.rgb = mix(paint, fabric * light, cloth);
  } else if (vSunMask.y > 0.) {
    // 分清发丝和脸颊，只沿已画出的亮斑加暖色。发底压暗，衬出外侧的卷发。
    float hair = vSunMask.y * smoothstep(.23, .39, paint.r - paint.b);
    float sheen = smoothstep(.346, .456, paint.g) * smoothstep(.74, .807, vSunRest.y);
    sheen += .34 * smoothstep(.25, .343, paint.g) * (1. - smoothstep(.50, .67, vSunRest.y));
    float depth = 1. - smoothstep(-.157, .03, vSunRest.z);
    float shade = 1. - (.09 + .13 * depth) * (1. - smoothstep(.14, .36, paint.g));
    vec3 copper = mix(paint * shade, vec3(1., .682, .319), .50 * sheen);
    diffuseColor.rgb = mix(paint, copper, hair);
  } else if (vSunMask.z > 0.) {
    // 以原袖筒方向计算袖口收褶的柔和暗边，手和背带均不染色。
    float along = (abs(vSunRest.x) + .50 - vSunRest.y) * .7071;
    float seam = 1. - smoothstep(.0015, .007, abs(along - .228));
    float cuff = vSunMask.z * smoothstep(.56, .80, paint.g);
    diffuseColor.rgb *= 1. - cuff * seam * vec3(.23, .32, .38);
  } else if (vSunMask.w > 0. && vSunRest.z > .08) {
    // 门襟两侧的波纹压线止于腰封，保留原有金扣和深棕背带。
    float tab = smoothstep(.425, .432, vSunRest.y) * (1. - smoothstep(.471, .481, vSunRest.y));
    float seam = abs(abs(vSunRest.x) - .023 - .0014 * cos(vSunRest.y * 530.));
    float thread = 1. - smoothstep(.0006, .0024, seam);
    diffuseColor.rgb *= 1. - .36 * thread * tab * vSunMask.w * smoothstep(.21, .39, paint.r - paint.b);
  }
`;

export function sunlit(mesh: THREE.SkinnedMesh): void {
  const geometry = mesh.geometry;
  if (!geometry.hasAttribute("sunMask")) {
    const { skinIndex, position } = geometry.attributes;
    const mask = new Uint8Array(position.count * 4);
    const channel = mesh.skeleton.bones.map(({ name }) => {
      if (name.startsWith("skirt") || name === "hips") return 0;
      if (name.startsWith("hair") || name === "head") return 1;
      if (name.endsWith("LowerArm")) return 2;
      return name === "spine" || name === "chest" ? 3 : -1;
    });
    for (let i = 0; i < position.count; i++) {
      const c = channel[skinIndex.getX(i)];
      if (c < 0 || (c === 0 && position.getY(i) > .38)) continue;
      mask[4 * i + c] = 255;
      if (c === 3) {
        const front = fitFront(position.getX(i), position.getY(i), position.getZ(i));
        if (front) position.setXYZ(i, front[0], position.getY(i), front[1]);
      }
    }
    geometry.setAttribute("sunMask", new THREE.BufferAttribute(mask, 4, true));
  }
  const material = mesh.material as THREE.MeshBasicMaterial;
  const vary = "varying vec3 vSunRest; varying vec4 vSunMask;\n";
  material.customProgramCacheKey = () => "sunlit";
  material.onBeforeCompile = (sh) => {
    sh.vertexShader = vary + "attribute vec4 sunMask;\n" + sh.vertexShader.replace(
      "#include <begin_vertex>", "#include <begin_vertex>\nvSunRest = position; vSunMask = sunMask;");
    sh.fragmentShader = vary + sh.fragmentShader.replace("#include <color_fragment>", "#include <color_fragment>\n" + pigment);
  };
  material.needsUpdate = true;
}
