import Editor, { loader, type OnMount } from '@monaco-editor/react';
import * as monaco from 'monaco-editor';
import { useTheme } from '../stores/theme';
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
  value,
  onChange,
  readOnly = false,
  onMount,
  options,
  editorTheme,
  keepCurrentModel = false,
}: {
  path: string;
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
