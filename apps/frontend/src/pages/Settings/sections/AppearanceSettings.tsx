import { Radio } from 'antd';
import { useSettingsStore } from '@/stores/settingsStore';
import SettingRow from '../components/SettingRow';
import { useTranslation } from 'react-i18next';

const AppearanceSettings = () => {
  const { t } = useTranslation();
  const theme = useSettingsStore((state) => state.theme);
  const setTheme = useSettingsStore((state) => state.setTheme);

  return (
    <SettingRow
      left={t('appearanceSettings.themeLabel')}
      right={(
        <Radio.Group
          aria-label={t('appearanceSettings.themeLabel')}
          value={theme}
          onChange={(e) => setTheme(e.target.value)}
          buttonStyle="solid"
        >
          <Radio.Button value="light">{t('appearanceSettings.themeLight')}</Radio.Button>
          <Radio.Button value="dark">{t('appearanceSettings.themeDark')}</Radio.Button>
        </Radio.Group>
      )}
    />
  );
};

export default AppearanceSettings;
