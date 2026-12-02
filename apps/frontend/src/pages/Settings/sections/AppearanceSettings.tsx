import { Radio } from 'antd';
import { useSettingsStore } from '@/stores/settingsStore';
import SettingSectionHeader from '../components/SettingSectionHeader';
import SettingRow from '../components/SettingRow';
import { useTranslation } from 'react-i18next';

const AppearanceSettings = () => {
  const { t } = useTranslation();
  const theme = useSettingsStore((state) => state.theme);
  const setTheme = useSettingsStore((state) => state.setTheme);

  return (
    <div className="settings-section settings-section--compact">
      <SettingSectionHeader title={t('appearanceSettings.sectionTitle')} />

      <div className="settings-row-list">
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
      </div>
    </div>
  );
};

export default AppearanceSettings;
