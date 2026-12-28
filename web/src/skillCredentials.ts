// 技能只存依赖标识，凭据列表只有元数据。账号和密钥不进入技能。
export const credentialIds = ["indexer", "lumibox", "meta", "books", "hermes", "openclaw", "codex", "hostower"] as const;
export interface CredentialRecord {
  id: `cred_${string}`;
  name: string;
  kind: "bearer" | "api_key" | "password" | "cookie";
  origin: string;
  revision: string;
}
export interface CredentialList { credentials: CredentialRecord[] }
export const credentialPath = "/settings/credentials";
export type CredentialId = (typeof credentialIds)[number] | CredentialRecord["id"];

export function isCustomCredential(id: CredentialId): id is CredentialRecord["id"] {
  return id.startsWith("cred_");
}

export interface SkillDraft {
  name: string;
  description: string;
  instructions: string;
  requires: CredentialId[];
}

export interface CustomSkill extends SkillDraft {
  id: string;
  revision: string;
}

export const customSkillPath = "/settings/custom-skills";
export interface SkillList { skills: CustomSkill[] }

export const builtinRequirements = {
  "aleph-resources": ["indexer", "lumibox"],
  "ebook-library": ["books"],
  "aleph-skill-creator": [],
} satisfies Record<string, CredentialId[]>;

export function visibleServices(hosts: boolean) {
  return credentialIds.filter(id => hosts || id !== "hostower");
}

// 只有单独的斜杠命令触发，不改写普通对话里的路径和代码。
export function skillCommand(input: string) {
  const match = /^\/skill(?:\s+([\s\S]*))?$/i.exec(input.trim());
  return match ? (match[1] ?? "").trim() : null;
}
