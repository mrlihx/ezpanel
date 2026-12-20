import type en from './en.json';
import { language } from './locale';
export { language, type Language } from './locale';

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

export function bi(zhText: string, enText: string): string {
  return language === 'en' ? enText : zhText;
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
