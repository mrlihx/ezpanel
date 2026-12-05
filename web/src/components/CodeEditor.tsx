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
  return (
    <Editor
      path={path}
      language={language}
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
