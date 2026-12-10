import type { ChangeEvent } from 'react';
import { Input } from 'antd';
import { useTranslation } from 'react-i18next';
import type { SMBConfig } from './api';

type Props = { value: SMBConfig; onChange: (value: SMBConfig) => void; disabled: boolean };

export default function SMBFields({ value, onChange, disabled }: Props) {
  const { t } = useTranslation();
  const fields = ['name', 'host', 'share', 'username', 'domain', 'password'] as const;
  return <div className="storage-fields">
    {fields.map(field => {
      const Control = field === 'password' ? Input.Password : Input;
      return <label key={field}>
        {t('externalStorage.' + field)}
        <Control disabled={disabled} value={value[field]} autoComplete={field === 'password' ? 'new-password' : 'off'}
          onChange={(event: ChangeEvent<HTMLInputElement>) => onChange({ ...value, [field]: event.target.value })} />
      </label>;
    })}
  </div>;
}
