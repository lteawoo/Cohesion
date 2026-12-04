import { Select } from 'antd';
import { useTranslation } from 'react-i18next';
import { buildSortOptions } from '../../constants';
import type { SortConfig } from '../../types';

interface Props {
  value: SortConfig | null;
  onChange: (value: SortConfig) => void;
  defaultOrder?: { label: string; select: () => void };
}

export default function FileSortSelect({ value, onChange, defaultOrder }: Props) {
  const { t } = useTranslation();
  const options = buildSortOptions((key, params) => String(t(key, params)));
  if (defaultOrder) options.unshift({ value: 'default', label: defaultOrder.label });
  return <Select
    aria-label={t('browseMenu.sortLabel')}
    popupMatchSelectWidth={false}
    style={{ width: 'fit-content' }}
    value={value ? value.sortBy + '-' + value.sortOrder : 'default'}
    options={options}
    onChange={(id: string) => {
      if (id === 'default') {
        defaultOrder?.select();
        return;
      }
      const [sortBy, sortOrder] = id.split('-') as [SortConfig['sortBy'], SortConfig['sortOrder']];
      onChange({ sortBy, sortOrder });
    }}
  />;
}
