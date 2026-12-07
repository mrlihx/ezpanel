import type { PanelAPIError, PanelSDK } from "./panel-sdk";
import type { Translate } from "./i18n";

export function formatAPIError(err: unknown, t: Translate): string {
  const fallback = t("请求失败", "Request failed");
  if (err && typeof err === "object" && "message" in err) {
    const apiErr = err as Partial<PanelAPIError>;
    const msg = String(apiErr.message || fallback);
    if (apiErr.status === 403 || apiErr.code === 4030) {
      const hint = t(
        "请检查插件的资源授权、凭据绑定或文件路径（fsRoots: /tmp）。",
        "Check the plugin's resource grants, credential bindings, or file path (fsRoots: /tmp).",
      );
      return `${msg}\n${hint}`;
    }
    return msg;
  }
  return fallback;
}

export async function postJSON<T = unknown>(
  sdk: PanelSDK,
  path: string,
  body: unknown,
  signal?: AbortSignal,
): Promise<T> {
  return sdk.api<T>(path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
    signal,
  });
}

export async function putJSON<T = unknown>(
  sdk: PanelSDK,
  path: string,
  body: unknown,
  signal?: AbortSignal,
): Promise<T> {
  return sdk.api<T>(path, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
    signal,
  });
}

export function formatBytes(bytes?: number): string {
  if (bytes == null || Number.isNaN(bytes)) return "-";
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KiB", "MiB", "GiB", "TiB"];
  let value = bytes;
  let idx = -1;
  while (value >= 1024 && idx < units.length - 1) {
    value /= 1024;
    idx++;
  }
  return `${value.toFixed(1)} ${units[idx]}`;
}
