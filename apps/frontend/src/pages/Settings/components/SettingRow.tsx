import React from 'react';

interface SettingRowProps {
  left: React.ReactNode;
  right: React.ReactNode;
}

const SettingRow: React.FC<SettingRowProps> = ({ left, right }) => {
  return (
    <div className="settings-row">
      <div className="settings-row-label">{left}</div>
      <div className="settings-row-control">{right}</div>
    </div>
  );
};

export default SettingRow;
