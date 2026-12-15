import { Select, Typography, Button, Popconfirm, App } from 'antd';
import { useSettingsStore } from '@/stores/settingsStore';
import { ReloadOutlined } from '@ant-design/icons';
import SettingSectionHeader from '../components/SettingSectionHeader';
import SettingGroup from '../components/SettingGroup';
import AppearanceSettings from './AppearanceSettings';
import SettingRow from '../components/SettingRow';
import { useTranslation } from 'react-i18next';

const { Text } = Typography;

const GeneralSettings = () => {
  const { t } = useTranslation();
  const { message } = App.useApp();
  const language = useSettingsStore((state) => state.language);
  const setLanguage = useSettingsStore((state) => state.setLanguage);
  const resetToDefaults = useSettingsStore((state) => state.resetToDefaults);

  const handleReset = () => {
    resetToDefaults();
    message.success(t('generalSettings.resetSuccess'));
  };

  return (
    <div className="settings-section settings-section--compact">
      <SettingSectionHeader title={t('generalSettings.sectionTitle')} />

      <div className="settings-row-list">
        <SettingRow
          left={t('generalSettings.languageLabel')}
          right={(
            <Select
              className="settings-select-compact"
              aria-label={t('generalSettings.languageLabel')}
              value={language}
              onChange={setLanguage}
              options={[
                { value: 'ko', label: t('generalSettings.languageKo') },
                { value: 'en', label: t('generalSettings.languageEn') },
              ]}
            />
          )}
        />
        <AppearanceSettings />
      </div>

      <SettingGroup title={t('generalSettings.dataCardTitle')}>
        <SettingRow
          left={<Text type="secondary">{t('generalSettings.dataDescription')}</Text>}
          right={(
            <Popconfirm
              title={t('generalSettings.resetTitle')}
              description={t('generalSettings.resetDescription')}
              onConfirm={handleReset}
              okText={t('generalSettings.resetOk')}
              cancelText={t('generalSettings.resetCancel')}
              okButtonProps={{ danger: true }}
            >
              <Button icon={<ReloadOutlined />} danger>
                {t('generalSettings.resetButton')}
              </Button>
            </Popconfirm>
          )}
        />
      </SettingGroup>
    </div>
  );
};

export default GeneralSettings;
