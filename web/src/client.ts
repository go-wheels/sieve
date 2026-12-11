import { CompactEncrypt, compactDecrypt, importJWK } from "jose";
import type { JWK } from "jose";

const encoder = new TextEncoder();
const decoder = new TextDecoder();

class CaptchaFeedback extends Error {}

export function captchaErrorMessage(error: unknown, fallback: string) {
  return error instanceof CaptchaFeedback ? error.message : fallback;
}

function responseError(response: Response) {
  const { status } = response;
  if (status === 422) return new CaptchaFeedback("验证未通过，请换一张再试");
  if (status === 403) return new CaptchaFeedback("请重新完成拼图验证");
  if (status === 503) return new CaptchaFeedback("验证服务暂时不可用，请稍后再试");
  return new Error(`请求失败（HTTP ${status}），请重试`);
}

async function encryptForServer(endpoint: string, payload: unknown, signal?: AbortSignal) {
  if (!globalThis.crypto?.subtle) throw new CaptchaFeedback("请用 HTTPS 或本机地址打开页面后再验证");
  const keyResponse = await fetch(endpoint.replace(/\/+$/, "") + "/key", {
    method: "POST", cache: "no-store", redirect: "error", signal,
  });
  if (!keyResponse.ok) throw responseError(keyResponse);
  const jwk: JWK = await keyResponse.json();
  if (jwk.kty !== "EC" || jwk.crv !== "P-256" || jwk.alg !== "ECDH-ES" || !jwk.kid || jwk.d !== undefined) {
    throw new Error("服务端加密公钥无效");
  }
  const publicKey = await importJWK(jwk, "ECDH-ES");
  return new CompactEncrypt(encoder.encode(JSON.stringify(payload)))
    .setProtectedHeader({ alg: "ECDH-ES", enc: "A256GCM", kid: jwk.kid }).encrypt(publicKey);
}

export async function postCaptchaJSON<T>(url: string, data: unknown, signal: AbortSignal) {
  // Starting the lifetime before fetch accounts for time spent in transit.
  const requestStartedAtMs = Date.now();
  const response = await fetch(url, { method: "POST", cache: "no-store", redirect: "error", signal,
    headers: { "Content-Type": "application/json" }, body: JSON.stringify(data) });
  if (!response.ok) throw responseError(response);
  const lifetimeHeader = response.headers.get("X-Sieve-Expires-In-Ms");
  const lifetimeMs = Number(lifetimeHeader);
  const expiresAtMs = requestStartedAtMs + lifetimeMs;
  if (lifetimeHeader === null || !/^\d+$/.test(lifetimeHeader) || lifetimeMs < 1 || !Number.isSafeInteger(expiresAtMs)) {
    throw new Error("验证码响应缺少有效的 X-Sieve-Expires-In-Ms");
  }
  return { data: await response.json() as T, expiresAtMs };
}

export async function verifyAnswer(endpoint: string, id: string, data: unknown, signal: AbortSignal) {
  const responseKey = crypto.getRandomValues(new Uint8Array(32));
  const proof = await encryptForServer(endpoint, {
    operation: "sieve.verify/" + id, data, responseKey: btoa(String.fromCharCode(...responseKey)),
  }, signal);
  const result = await postCaptchaJSON<{ token: string }>(endpoint + "/verify", { id, proof }, signal);
  const { plaintext } = await compactDecrypt(result.data.token, responseKey, {
    keyManagementAlgorithms: ["dir"], contentEncryptionAlgorithms: ["A256GCM"],
  });
  return { token: decoder.decode(plaintext), expiresAtMs: result.expiresAtMs };
}

/** Bind a widget and its protected requests to the same endpoint and action. */
export function createClient(endpoint: string, action: string) {
  return Object.freeze({
    endpoint, action,
    /** Encrypt the single-use token and return headers for the host's request. */
    async tokenHeaders(token: string, signal?: AbortSignal) {
      return { "X-Sieve-Token": await encryptForServer(endpoint, { action, token }, signal) };
    },
  });
}


