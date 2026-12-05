import type en from './en.json';

export type Language = 'zh-CN' | 'en';

function browserLanguage(): Language {
  const preferred = [...navigator.languages, navigator.language].find((tag) =>
    /^(zh|en)(?:-|$)/i.test(tag),
  );
  return preferred?.toLowerCase().startsWith('zh') ? 'zh-CN' : 'en';
}

const frameLanguage = document.getElementById('root')?.dataset.language;
export const language: Language =
  frameLanguage === 'en' || frameLanguage === 'zh-CN'
    ? frameLanguage
    : browserLanguage();

export type MessageCode = keyof typeof en;

let dictionary: typeof en;
let loading: Promise<void> | undefined;

export function loadLanguage(): Promise<void> {
  return (loading ??= (
    language === 'en' ? import('./en.json') : import('./zh.json')
  ).then((module) => {
    dictionary = module.default;
  }));
}

export function t(code: MessageCode, ...values: unknown[]): string {
  const translated = dictionary[code];
  return translated.replace(/\{(\d+)\}/g, (match, index: string) =>
    Number(index) < values.length ? String(values[Number(index)]) : match,
  );
}

export const confirmations = {
  database: {
    code: 'confirm.database',
    get label() {
      return t('confirm.database');
    },
  },
  rootPassword: {
    code: 'confirm.rootPassword',
    get label() {
      return t('confirm.rootPassword');
    },
  },
  trash: {
    code: 'confirm.trash',
    get label() {
      return t('confirm.trash');
    },
  },
};
