import type { PanelSDK } from "./panel-sdk";

export type Translate = (zh: string, en: string) => string;

const chinese: Translate = (zh) => zh;
const english: Translate = (_, en) => en;

// 旧版面板可能没有注入 language，此时沿用插件原有的中文。
export function translator(language: PanelSDK["language"]): Translate {
  return language === "en" ? english : chinese;
}
