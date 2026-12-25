import Editor, { loader, type OnMount } from '@monaco-editor/react';
import * as monaco from 'monaco-editor/editor/editor.api.js';
import 'monaco-editor/features/register.all.js';
import 'monaco-editor/editor/browser/coreCommands.js';
import 'monaco-editor/editor/contrib/caretOperations/browser/caretOperations.js';
import 'monaco-editor/editor/contrib/dropOrPasteInto/browser/copyPasteContribution.js';
import 'monaco-editor/editor/contrib/find/browser/findController.js';
import 'monaco-editor/editor/contrib/suggest/browser/suggestController.js';
import 'monaco-editor/editor/common/standaloneStrings.js';
import 'monaco-editor/languages/features/css/register.js';
import 'monaco-editor/languages/features/html/register.js';
import 'monaco-editor/languages/features/json/register.js';
import 'monaco-editor/languages/features/typescript/register.js';
import 'monaco-editor/languages/definitions/cpp/register.js';
import 'monaco-editor/languages/definitions/css/register.js';
import 'monaco-editor/languages/definitions/dockerfile/register.js';
import 'monaco-editor/languages/definitions/go/register.js';
import 'monaco-editor/languages/definitions/html/register.js';
import 'monaco-editor/languages/definitions/ini/register.js';
import 'monaco-editor/languages/definitions/java/register.js';
import 'monaco-editor/languages/definitions/javascript/register.js';
import 'monaco-editor/languages/definitions/less/register.js';
import 'monaco-editor/languages/definitions/lua/register.js';
import 'monaco-editor/languages/definitions/markdown/register.js';
import 'monaco-editor/languages/definitions/mysql/register.js';
import 'monaco-editor/languages/definitions/pgsql/register.js';
import 'monaco-editor/languages/definitions/php/register.js';
import 'monaco-editor/languages/definitions/python/register.js';
import 'monaco-editor/languages/definitions/redis/register.js';
import 'monaco-editor/languages/definitions/ruby/register.js';
import 'monaco-editor/languages/definitions/rust/register.js';
import 'monaco-editor/languages/definitions/scss/register.js';
import 'monaco-editor/languages/definitions/shell/register.js';
import 'monaco-editor/languages/definitions/sql/register.js';
import 'monaco-editor/languages/definitions/typescript/register.js';
import 'monaco-editor/languages/definitions/xml/register.js';
import 'monaco-editor/languages/definitions/yaml/register.js';
import { useTheme } from '../stores/theme';

monaco.languages.register({ id: 'nginx' });
monaco.languages.setLanguageConfiguration('nginx', {
  comments: { lineComment: '#' },
  brackets: [['{', '}']],
  autoClosingPairs: [{ open: '{', close: '}' }],
});
monaco.languages.setMonarchTokensProvider('nginx', {
  tokenizer: {
    root: [
      [/#.*$/, 'comment'],
      [/\$\{[\w]+\}|\$\w+/, 'variable'],
      [/"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'/, 'string'],
      [/^\s*[a-z][a-z0-9_]*(?=\s|;)/, 'keyword'],
      [/\b\d+(?:[kKmMgGsmhd])?\b/, 'number'],
      [/[{};]/, 'delimiter'],
    ],
  },
});
self.MonacoEnvironment = {
  async getWorker(_id, label) {
    const { default: WorkerClass } = await (label === 'json'
      ? import('monaco-editor/language/json/json.worker.js?worker')
      : ['css', 'scss', 'less'].includes(label)
        ? import('monaco-editor/language/css/css.worker.js?worker')
        : ['html', 'handlebars', 'razor'].includes(label)
          ? import('monaco-editor/language/html/html.worker.js?worker')
          : ['typescript', 'javascript'].includes(label)
            ? import('monaco-editor/language/typescript/ts.worker.js?worker')
            : import('monaco-editor/editor/editor.worker.js?worker'));
    return new WorkerClass();
  },
};
loader.config({ monaco });

function inferLanguageFromPath(path: string): string | undefined {
  const normalized = path.replace(/\\/g, '/').toLowerCase();
  const base = normalized.split('/').pop() ?? '';
  if (
    base === 'nginx.conf' ||
    base.endsWith('.nginx') ||
    /\/nginx\/.*\.conf$/.test(normalized)
  ) {
    return 'nginx';
  }
  if (
    base === 'mongod.conf' ||
    base.endsWith('.yaml') ||
    base.endsWith('.yml')
  ) {
    return 'yaml';
  }
  if (base.endsWith('.json')) return 'json';
  if (base.endsWith('.xml')) return 'xml';
  if (base.endsWith('.sh') || base.endsWith('.bash') || base.endsWith('.zsh')) {
    return 'shell';
  }
  if (base.endsWith('.sql')) return 'sql';
  if (base.endsWith('.py')) return 'python';
  if (
    base.endsWith('.cnf') ||
    base.endsWith('.ini') ||
    base.endsWith('.conf') ||
    base.endsWith('.toml') ||
    base.endsWith('.cfg') ||
    base.endsWith('.properties') ||
    base.endsWith('.service') ||
    base.endsWith('.env') ||
    base.startsWith('.env')
  ) {
    return 'ini';
  }
  return undefined;
}

export default function CodeEditor({
  path,
  language,
  value,
  onChange,
  readOnly = false,
  onMount,
  options,
  editorTheme,
  keepCurrentModel = false,
}: {
  path: string;
  language?: string;
  value: string;
  onChange?: (value: string) => void;
  readOnly?: boolean;
  onMount?: OnMount;
  options?: monaco.editor.IStandaloneEditorConstructionOptions;
  editorTheme?: string;
  keepCurrentModel?: boolean;
}) {
  const { mode, systemDark } = useTheme();
  const dark = mode === 'dark' || (mode === 'system' && systemDark);
  const resolvedLanguage = language ?? inferLanguageFromPath(path);
  return (
    <Editor
      path={path}
      language={resolvedLanguage}
      value={value}
      onChange={(value) => onChange?.(value ?? '')}
      theme={editorTheme ?? (dark ? 'vs-dark' : 'vs')}
      onMount={onMount}
      keepCurrentModel={keepCurrentModel}
      options={{
        readOnly,
        minimap: { enabled: false },
        automaticLayout: true,
        scrollBeyondLastLine: false,
        ...options,
      }}
    />
  );
}
