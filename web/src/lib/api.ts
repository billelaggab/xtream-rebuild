"use client";

export class ApiError extends Error {
  status: number;
  code: string;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
  }
}

let csrfToken = "";

export function setCsrfToken(token: string) {
  csrfToken = token;
  if (typeof window !== "undefined") {
    if (token) {
      sessionStorage.setItem("xtream_csrf", token);
    } else {
      sessionStorage.removeItem("xtream_csrf");
    }
  }
}

export function loadCsrfToken(): string {
  if (!csrfToken && typeof window !== "undefined") {
    csrfToken = sessionStorage.getItem("xtream_csrf") || "";
  }
  return csrfToken;
}

type RequestOptions = {
  method?: "GET" | "POST" | "PUT" | "DELETE";
  body?: unknown;
};

export async function api<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const method = options.method ?? "GET";
  const headers: Record<string, string> = {};
  if (options.body !== undefined) {
    headers["Content-Type"] = "application/json";
  }
  if (method !== "GET") {
    const token = loadCsrfToken();
    if (token) {
      headers["X-CSRF-Token"] = token;
    }
  }

  let res: Response;
  try {
    res = await fetch(`/api/v1${path}`, {
      method,
      headers,
      credentials: "include",
      cache: "no-store",
      body: options.body !== undefined ? JSON.stringify(options.body) : undefined,
    });
  } catch {
    throw new ApiError(0, "network_error", "تعذّر الاتصال بالخادم");
  }

  let payload: { data?: T; error?: { code?: string; message?: string } } | null = null;
  try {
    payload = await res.json();
  } catch {
    payload = null;
  }

  if (!res.ok) {
    const code = payload?.error?.code ?? "error";
    const message = payload?.error?.message ?? `خطأ ${res.status}`;
    throw new ApiError(res.status, code, message);
  }
  return (payload?.data ?? ({} as T)) as T;
}
