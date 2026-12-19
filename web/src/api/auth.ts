/**
 * 本地凭据存取。Token 只放 localStorage，不打印、不写 URL、不进错误信息。
 */
const TOKEN_KEY = 'lens.token';
const API_BASE_KEY = 'lens.api_base';

export const DEFAULT_API_BASE = 'http://127.0.0.1:8080';

export function getToken(): string {
  try {
    return localStorage.getItem(TOKEN_KEY) ?? '';
  } catch {
    return '';
  }
}

export function saveToken(token: string): void {
  localStorage.setItem(TOKEN_KEY, token);
}

export function clearToken(): void {
  localStorage.removeItem(TOKEN_KEY);
}

export function getApiBase(): string {
  try {
    return localStorage.getItem(API_BASE_KEY) ?? import.meta.env.VITE_API_BASE ?? DEFAULT_API_BASE;
  } catch {
    return DEFAULT_API_BASE;
  }
}

export function saveApiBase(base: string): void {
  localStorage.setItem(API_BASE_KEY, base);
}

/** 最多回显末 4 位，其余用圆点遮住。 */
export function maskToken(token: string): string {
  if (!token) return '';
  const chars = Array.from(token);
  const tail = chars.slice(-4).join('');
  return `••••••••${tail}`;
}
