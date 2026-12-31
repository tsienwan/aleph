import type { LoginFill, PasswordField } from "../../publication";

// 只把绑定当前输入框的一次性密文交给请求层。远程浏览器在创作页的隔离环境里解密。
export async function sealLoginPassword(field: PasswordField, value: string): Promise<LoginFill> {
  const bytes = new TextEncoder().encode(value);
  try {
    if (!bytes.length || bytes.length > 190 || /[\0\r\n]/.test(value)) throw new Error();
    const spki = Uint8Array.from(atob(field.public_key), (ch) => ch.charCodeAt(0));
    const key = await crypto.subtle.importKey("spki", spki, { name: "RSA-OAEP", hash: "SHA-256" }, false, ["encrypt"]);
    if ((key.algorithm as RsaHashedKeyAlgorithm).modulusLength !== 2048) throw new Error();
    const label = new TextEncoder().encode("aleph/douyin/password/" + field.id);
    const encrypted = await crypto.subtle.encrypt({ name: "RSA-OAEP", label }, key, bytes);
    return { kind: "password", id: field.id, sealed: btoa(String.fromCharCode(...new Uint8Array(encrypted))) };
  } finally {
    bytes.fill(0);
  }
}
