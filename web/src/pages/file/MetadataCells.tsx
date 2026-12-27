import { t as translate } from '../../i18n';
import { Button, Tooltip } from 'antd';
import { useQuery } from '@tanstack/react-query';
import { directorySize, saveFileRemark, type FileEntry } from '../../api/file';
import { formatSize } from '../../utils/format';
import InlineRemark from '../../components/InlineRemark';

export function DirectorySize({ entry }: { entry: FileEntry }) {
  const size = useQuery({
    queryKey: ['file-directory-size', entry.path, entry.modTime],
    queryFn: ({ signal }) => directorySize(entry.path, signal),
    enabled: false,
    retry: false,
  });
  return (
    <Tooltip
      title={
        size.error?.message ||
        (size.data
          ? translate('ui.click_to_recalculate_not_expand_the_symbol_link')
          : translate('ui.compute_folder_sizes_in_the_background'))
      }
    >
      <Button
        type="link"
        size="small"
        loading={size.isFetching}
        onClick={() => void size.refetch()}
      >
        {size.isFetching
          ? translate('ui.calculating')
          : size.error
            ? translate('ui.retry')
            : size.data
              ? formatSize(size.data.size)
              : translate('ui.calculator')}
      </Button>
    </Tooltip>
  );
}
export function FileRemark({
  entry,
  onSaved,
}: {
  entry: FileEntry;
  onSaved: () => void;
}) {
  return (
    <InlineRemark
      value={entry.remark}
      label={translate('ui.edit_remarks', entry.name)}
      disabled={entry.protected || entry.readOnly || entry.remarkReadonly}
      onSave={async (value) => {
        await saveFileRemark(entry.path, value);
        onSaved();
      }}
    />
  );
}
