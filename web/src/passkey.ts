import { send } from "./api";

// WebAuthn 的数据在和后端之间来回时都用不带填充的 URL 安全 base64。
const decode = (s: string) => Uint8Array.from(atob(s.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
const encode = (b: ArrayBuffer) => {
  let s = "";
  for (const byte of new Uint8Array(b)) s += String.fromCharCode(byte);
  return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
};

// Passkey 只能在安全的连接上、用域名访问时使用（localhost 算，IP 地址不算）。
export function passkeySupported(): boolean {
  return !!window.PublicKeyCredential && typeof navigator.credentials?.get === "function" && window.isSecureContext && !/^[\d.]+$|:/.test(location.hostname);
}

interface Begin<T> {
  ceremony: string;
  options: T;
}

interface LoginOptions {
  challenge: string;
  rpId: string;
  userVerification: UserVerificationRequirement;
  timeout: number;
}

interface AddOptions {
  challenge: string;
  rp: PublicKeyCredentialRpEntity;
  user: { id: string; name: string; displayName: string };
  pubKeyCredParams: PublicKeyCredentialParameters[];
  authenticatorSelection: AuthenticatorSelectionCriteria;
  attestation: AttestationConveyancePreference;
  excludeCredentials: { type: "public-key"; id: string }[];
  timeout: number;
}

export interface PasskeyList {
  passkeys: { id: string; name: string; created_at: number }[];
  recovery: number; // 还剩几个没用过的恢复码
}

// passkeyLogin 用 Passkey 登录；用户取消时浏览器会抛出错误，由调用方决定要不要显示。
export async function passkeyLogin(): Promise<void> {
  const assertion = await passkeyAssertion("/auth/passkey/begin", {});
  await send("POST", "/auth/passkey/finish", assertion);
}

export type FolderProof = { action: "hide" | "hidden" | "vault"; path: string };

// 登录、敏感操作和文件夹解锁分别取挑战。只向发起验证的入口提交结果，不改变登录会话。
export async function verifyIdentity(target: "settings" | FolderProof, code: string | undefined, signal: AbortSignal) {
  const settings = target === "settings";
  const body = settings ? {} : target;
  const begin = settings ? "/auth/verify/begin" : "/files/privacy/begin";
  const finish = settings ? "/auth/verify" : "/files/privacy/unlock";
  const proof = code === undefined ? { credential: await passkeyAssertion(begin, body, signal) } : { code };
  signal.throwIfAborted();
  await send("POST", finish, { ...body, ...proof }, signal);
}

async function passkeyAssertion(endpoint: string, body: unknown, signal?: AbortSignal) {
  const { ceremony, options } = await send<Begin<LoginOptions>>("POST", endpoint, body, signal);
  signal?.throwIfAborted();
  const cred = (await navigator.credentials.get({ signal, publicKey: { ...options, challenge: decode(options.challenge) } })) as PublicKeyCredential | null;
  if (!cred) throw new DOMException("cancelled", "NotAllowedError");
  const res = cred.response as AuthenticatorAssertionResponse;
  return {
    ceremony,
    id: cred.id,
    client_data: encode(res.clientDataJSON),
    authenticator_data: encode(res.authenticatorData),
    signature: encode(res.signature),
  };
}

// passkeyAdd 给已经登录的所有者添加一个 Passkey。
export async function passkeyAdd(name: string): Promise<PasskeyList> {
  const { ceremony, options } = await send<Begin<AddOptions>>("POST", "/auth/passkeys/begin", {});
  const cred = (await navigator.credentials.create({
    publicKey: {
      ...options,
      challenge: decode(options.challenge),
      user: { ...options.user, id: decode(options.user.id) },
      excludeCredentials: options.excludeCredentials.map((c) => ({ ...c, id: decode(c.id) })),
    },
  })) as PublicKeyCredential | null;
  if (!cred) throw new Error("cancelled");
  const res = cred.response as AuthenticatorAttestationResponse;
  return send<PasskeyList>("POST", "/auth/passkeys/finish", {
    ceremony,
    name,
    id: cred.id,
    client_data: encode(res.clientDataJSON),
    attestation: encode(res.attestationObject),
  });
}
