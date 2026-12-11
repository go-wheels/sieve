import type { JWK } from "jose";

class CaptchaFeedback extends Error {}

function isSecurePage() {
  if (typeof window === "undefined") return true;
  if (typeof window.isSecureContext === "boolean") return window.isSecureContext;
  const { protocol, hostname } = window.location;
  if (protocol !== "http:") return protocol === "https:";
  if (hostname === "localhost" || hostname === "localhost." || hostname === "[::1]" || hostname === "::1") return true;
  const octets = hostname.split(".");
  return octets.length === 4 && octets[0] === "127" &&
    octets.every(part => /^(0|[1-9]\d{0,2})$/.test(part) && Number(part) <= 255);
}

function requireBrowserSupport() {
  if (!isSecurePage()) {
    throw new CaptchaFeedback("请用 HTTPS 或本机地址打开页面后再验证");
  }
  if (typeof crypto === "undefined" || !crypto.subtle || typeof crypto.getRandomValues !== "function" ||
      typeof fetch !== "function" || typeof TextEncoder !== "function" || typeof TextDecoder !== "function") {
    throw new CaptchaFeedback("当前浏览器缺少验证所需功能，请升级浏览器或更换内核");
  }
}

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
  requireBrowserSupport();
  const keyResponse = await fetch(endpoint.replace(/\/+$/, "") + "/key", {
    method: "POST", cache: "no-store", credentials: "same-origin", redirect: "error", signal,
  });
  if (!keyResponse.ok) throw responseError(keyResponse);
  const jwk: JWK = await keyResponse.json();
  if (jwk.kty !== "EC" || jwk.crv !== "P-256" || jwk.alg !== "ECDH-ES" || !jwk.kid || jwk.d !== undefined) {
    throw new Error("服务端加密公钥无效");
  }
  // Older Chromium treats an undefined JWK ext as false during Web Crypto import.
  if (jwk.ext === undefined) jwk.ext = false;
  // jose creates its text codecs on import. Load it after the capability check.
  const { CompactEncrypt } = await import("jose/jwe/compact/encrypt");
  return new CompactEncrypt(new TextEncoder().encode(JSON.stringify(payload)))
    .setProtectedHeader({ alg: "ECDH-ES", enc: "A256GCM", kid: jwk.kid }).encrypt(jwk);
}

export async function postCaptchaJSON<T>(url: string, data: unknown, signal?: AbortSignal) {
  requireBrowserSupport();
  // Starting the lifetime before fetch accounts for time spent in transit.
  const requestStartedAtMs = Date.now();
  const response = await fetch(url, { method: "POST", cache: "no-store", credentials: "same-origin", redirect: "error", signal,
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

export async function verifyAnswer(endpoint: string, id: string, data: unknown, signal?: AbortSignal) {
  const responseKey = crypto.getRandomValues(new Uint8Array(32));
  const proof = await encryptForServer(endpoint, {
    operation: "sieve.verify/" + id, data, responseKey: btoa(String.fromCharCode(...responseKey)),
  }, signal);
  const result = await postCaptchaJSON<{ token: string }>(endpoint + "/verify", { id, proof }, signal);
  const { compactDecrypt } = await import("jose/jwe/compact/decrypt");
  const { plaintext } = await compactDecrypt(result.data.token, responseKey, {
    keyManagementAlgorithms: ["dir"], contentEncryptionAlgorithms: ["A256GCM"],
  });
  return { token: new TextDecoder().decode(plaintext), expiresAtMs: result.expiresAtMs };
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


