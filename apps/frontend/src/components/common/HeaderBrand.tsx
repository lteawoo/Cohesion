import React from 'react';
import BrandLogo from './BrandLogo';

interface HeaderBrandProps {
  text: string;
  color?: string;
  className?: string;
  onClick?: () => void;
  ariaLabel?: string;
  title?: string;
}

const HeaderBrand: React.FC<HeaderBrandProps> = ({ text, color, className, onClick, ariaLabel, title }) => {
  const interactiveProps = onClick
    ? {
        role: 'button' as const,
        tabIndex: 0,
        onClick,
        onKeyDown: (event: React.KeyboardEvent<HTMLSpanElement>) => {
          if (event.key === 'Enter' || event.key === ' ') {
            event.preventDefault();
            onClick();
          }
        },
        'aria-label': ariaLabel,
        title,
        style: {
          ...(color ? { color } : {}),
          cursor: 'pointer',
        },
      }
    : {
        style: color ? { color } : undefined,
      };

  return (
    <span
      className={`layout-header-brand${className ? ` ${className}` : ''}`}
      {...interactiveProps}
    >
      <BrandLogo size={24} className="layout-header-brand-icon" />
      <span>{text}</span>
    </span>
  );
};

export default HeaderBrand;
