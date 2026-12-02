import React from 'react';

interface SettingSectionHeaderProps {
  title: string;
  subtitle?: string;
}

const SettingSectionHeader: React.FC<SettingSectionHeaderProps> = ({ title, subtitle }) => {
  return (
    <header className="settings-section-heading">
      <h1>{title}</h1>
      {subtitle && <p>{subtitle}</p>}
    </header>
  );
};

export default SettingSectionHeader;
