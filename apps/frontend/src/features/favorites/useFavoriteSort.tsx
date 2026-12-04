import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { SearchFileResult } from '@/features/search/types';
import type { SortConfig } from '@/features/browse/types';
import { useSortedContent } from '@/features/browse/hooks/useSortedContent';
import FileSortSelect from '@/features/browse/components/FolderContent/FileSortSelect';

export function useFavoriteSort(items: SearchFileResult[]) {
  const [order, setOrder] = useState<SortConfig | null>(null);
  const { t } = useTranslation();
  const sorted = useSortedContent(items, order);
  const control = <FileSortSelect value={order} onChange={setOrder}
    defaultOrder={{ label: t('browseMenu.pinnedOrder'), select: () => setOrder(null) }} />;
  return { sorted, control };
}
