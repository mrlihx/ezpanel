import Editor, { loader, type OnMount } from '@monaco-editor/react';
import * as monaco from 'monaco-editor';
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
