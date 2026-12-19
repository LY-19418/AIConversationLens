/**
 * Token 存储：**只允许 background/** 与 options/** 引用**。
 *
 * 边界说明（docs/09 §2、03 L5）：
 * - 只写 chrome.storage.local 的单一键，不写 localStorage / DOM / 日志；
 * - 不随批次写入 IndexedDB，发送时由 Background 现取；
 * - Content Script 与适配器不得 import 本文件（`npm run check:token-boundary` 强制）。
 *
 * 诚实说明：MV3 下同一扩展的 Content Script 与 Background 共享 storage 权限，
 * 浏览器没有提供对单个 storage 键的访问控制。因此这里的隔离是**模块级 + 构建期检查**，
 * 不是密码学隔离；运行期再配合「Token 永不进入消息通道 / DOM / 日志」。
 */
import { localArea } from './storage';

const TOKEN_KEY = 'acl.token.v1';

let cached: string | null | undefined;

export async function readToken(): Promise<string | null> {
  if (cached !== undefined) return cached;
  const got = await localArea().get(TOKEN_KEY);
  const value = got?.[TOKEN_KEY];
  cached = typeof value === 'string' && value.trim().length > 0 ? value.trim() : null;
  return cached;
}

export async function writeToken(token: string): Promise<void> {
  const trimmed = token.trim();
  if (trimmed.length === 0) {
    await clearToken();
    return;
  }
  await localArea().set({ [TOKEN_KEY]: trimmed });
  cached = trimmed;
}

export async function clearToken(): Promise<void> {
  await localArea().remove(TOKEN_KEY);
  cached = null;
}

export async function hasToken(): Promise<boolean> {
  return (await readToken()) !== null;
}

/** 测试用：清掉模块内缓存，模拟 Service Worker 被回收。 */
export function resetTokenCache(): void {
  cached = undefined;
}
