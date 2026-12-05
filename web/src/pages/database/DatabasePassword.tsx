import { t as translate } from '../../i18n';
import { useState } from 'react';
import { Button, Space, Tooltip, Typography } from 'antd';
import { Eye, EyeOff } from 'lucide-react';
import { request } from '../../api/client';

export default function DatabasePassword({
  serverId,
  name,
  recorded,
  revealUrl,
}: {
  serverId: string;
  name: string;
  recorded: boolean;
  revealUrl?: string;
}) {
  const [value, setValue] = useState<string>();
  const [busy, setBusy] = useState(false);
  const endpoint =
    revealUrl ??
    `/api/db/servers/${encodeURIComponent(serverId)}/databases/${encodeURIComponent(name)}/password/reveal`;
  if (!recorded)
    return (
      <Tooltip
        title={translate(
          'ui.only_the_unique_account_password_that_is_recorded',
        )}
      >
        {translate('ui.not_recorded')}
      </Tooltip>
    );
  const toggle = async () => {
    if (value !== undefined) {
      setValue(undefined);
      return;
    }
    setBusy(true);
    try {
      const result = await request<{ password: string }>(endpoint, {
        method: 'POST',
      });
      setValue(result.password);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Space size={0}>
      <Typography.Text
        copyable={{
          text: async () =>
            value ??
            (
              await request<{ password: string }>(endpoint, {
                method: 'POST',
              })
            ).password,
          tooltips: [translate('ui.copy_password'), translate('ui.copied')],
        }}
      >
        {value === undefined
          ? '********'
          : value || translate('ui.empty_password')}
      </Typography.Text>
      <Button
        type="text"
        size="small"
        aria-label={
          value === undefined
            ? translate('ui.show_password')
            : translate('ui.hide_password')
        }
        loading={busy}
        icon={
          value === undefined ? (
            <Eye size={14} strokeWidth={1.9} />
          ) : (
            <EyeOff size={14} strokeWidth={1.9} />
          )
        }
        onClick={() => void toggle().catch(() => {})}
      />
    </Space>
  );
}
