import { useId, type ReactNode } from 'react';

interface SettingGroupProps {
  title: string;
  action?: ReactNode;
  children: ReactNode;
}

export default function SettingGroup({ title, action, children }: SettingGroupProps) {
  const headingId = useId();

  return (
    <section className="settings-group" aria-labelledby={headingId}>
      <div className="settings-group-heading">
        <h2 id={headingId}>{title}</h2>
        {action}
      </div>
      {children}
    </section>
  );
}
