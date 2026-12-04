import { AppstoreOutlined, UnorderedListOutlined } from '@ant-design/icons';
import { Button, Space, theme } from 'antd';
import { useTranslation } from 'react-i18next';
import type { ViewMode } from '../types';

interface Props {
  viewMode: ViewMode;
  onChange: (mode: ViewMode) => void;
}

export function ExplorerViewSwitch({ viewMode, onChange }: Props) {
  const { t } = useTranslation();
  const { token } = theme.useToken();

  return (
    <Space.Compact style={{ flexShrink: 0 }}>
      {(['table', 'grid'] as const).map(mode => {
        const active = viewMode === mode;
        const label = t(mode === 'table' ? 'folderContentToolbar.tableView' : 'folderContentToolbar.gridView');
        return (
          <Button key={mode} icon={mode === 'table' ? <UnorderedListOutlined /> : <AppstoreOutlined />}
            aria-label={label} title={label} aria-pressed={active} onClick={() => onChange(mode)}
            style={{
              background: active ? token.colorPrimary : token.colorBgContainer,
              borderColor: active ? token.colorPrimary : token.colorBorder,
              color: active ? token.colorTextLightSolid : token.colorText,
            }} />
        );
      })}
    </Space.Compact>
  );
}
