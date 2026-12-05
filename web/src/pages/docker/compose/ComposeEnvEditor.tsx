import { t as translate } from '../../../i18n';
import { useState } from 'react';
import { App, Button, Flex, Input, Segmented, Space } from 'antd';
import { Minus, Plus } from 'lucide-react';

type EnvRow = { id: number; line: string; key?: string; value?: string };
const assignment =
  /^(\s*(?:export\s+)?)([a-zA-Z_][a-zA-Z0-9_]*)(\s*[=:]\s*)(.*)$/;
const envName = /^[a-zA-Z_][a-zA-Z0-9_]*$/;
const closingQuote = /^(?:[^'\\]|\\.)*'/;

function envRows(text: string) {
  let quoted = false;
  return (text ? text.split(/\r?\n/) : []).map((line, id) => {
    // 多行单引号值保留原样，避免把值中的 KEY=value 识别成变量。
    const match = quoted ? null : line.match(assignment);
    const value = match?.[4];
    if (quoted) quoted = !closingQuote.test(line);
    else if (value?.startsWith("'") && !closingQuote.test(value.slice(1))) {
      quoted = true;
      return { id, line };
    }
    return {
      id,
      line,
      key: match?.[2],
      value: match?.[4],
    };
  });
}

export default function ComposeEnvEditor({
  value,
  onChange,
  readOnly = false,
  masked = false,
}: {
  value: string;
  onChange: (value: string) => void;
  readOnly?: boolean;
  masked?: boolean;
}) {
  const { message } = App.useApp();
  const [rows, setRows] = useState<EnvRow[]>();
  const [nextId, setNextId] = useState(0);
  const table = !!rows && !masked;
  const setTable = (enabled: boolean) => {
    if (enabled) {
      const parsed = envRows(value);
      setNextId(parsed.length);
      setRows(parsed);
    } else {
      setRows(undefined);
    }
  };
  const edit = (nextRows: EnvRow[]) => {
    setRows(nextRows);
    onChange(
      nextRows
        .map((row) => row.line)
        .join(value.includes('\r\n') ? '\r\n' : '\n'),
    );
  };
  const editRow = (row: EnvRow, part: 'key' | 'value', value: string) => {
    const key = part === 'key' ? value : row.key;
    const field = part === 'value' ? value : row.value;
    const match = row.line.match(assignment);
    const line = `${match?.[1] ?? ''}${key ?? ''}${match?.[3] ?? '='}${field ?? ''}`;
    edit(
      (rows ?? []).map((entry) =>
        entry.id === row.id ? { ...row, key, value: field, line } : entry,
      ),
    );
  };
  return (
    <Space direction="vertical" size={12} style={{ width: '100%' }}>
      {!masked && (
        <Segmented
          aria-label={translate('ui.environment_variable_edit_mode')}
          value={table ? 'table' : 'text'}
          options={[
            { label: translate('ui.text'), value: 'text' },
            { label: translate('ui.key_pairing'), value: 'table' },
          ]}
          onChange={(mode) => setTable(mode === 'table')}
        />
      )}
      {table ? (
        <Flex vertical gap={8} className="compose-env-rows">
          {rows?.map((row) =>
            row.key === undefined ? (
              <Input
                key={row.id}
                aria-label={translate(
                  'ui.original_row_for_environment_variables',
                )}
                value={row.line}
                readOnly
                placeholder={translate('ui.empty_lines')}
              />
            ) : (
              <Flex key={row.id} gap={8}>
                <Input
                  aria-label={translate('ui.variable_name')}
                  className="compose-env-key"
                  readOnly={readOnly}
                  status={envName.test(row.key) ? undefined : 'error'}
                  value={row.key}
                  placeholder={translate('ui.variable_name')}
                  onChange={(event) => editRow(row, 'key', event.target.value)}
                />
                <Input
                  aria-label={translate(
                    'ui.value',
                    row.key || translate('ui.environmental_variables'),
                  )}
                  readOnly={readOnly}
                  value={row.value}
                  placeholder={translate('ui.variable_value')}
                  onChange={(event) =>
                    editRow(row, 'value', event.target.value)
                  }
                />
                {!readOnly && (
                  <Button
                    aria-label={translate(
                      'ui.delete_5',
                      row.key || translate('ui.variables'),
                    )}
                    icon={<Minus size={15} />}
                    onClick={() =>
                      edit(rows.filter((item) => item.id !== row.id))
                    }
                  />
                )}
              </Flex>
            ),
          )}
          {!readOnly && (
            <Button
              icon={<Plus size={15} />}
              onClick={() => {
                if (
                  rows?.some(
                    (row) => row.key !== undefined && !envName.test(row.key),
                  )
                ) {
                  void message.warning(
                    translate('ui.enter_a_valid_environment_variable_name'),
                  );
                  return;
                }
                edit([
                  ...(rows ?? []),
                  { id: nextId, line: '=', key: '', value: '' },
                ]);
                setNextId(nextId + 1);
              }}
            >
              {translate('ui.add_variable')}
            </Button>
          )}
        </Flex>
      ) : (
        <Input.TextArea
          aria-label={translate('ui.env_content')}
          autoComplete="off"
          spellCheck={false}
          className="compose-env-text"
          value={value}
          onChange={(event) => onChange(event.target.value)}
          readOnly={readOnly}
          autoSize={{ minRows: 6, maxRows: 14 }}
          placeholder="KEY=value"
        />
      )}
    </Space>
  );
}
