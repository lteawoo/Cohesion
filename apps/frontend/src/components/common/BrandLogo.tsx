import React, { useId } from 'react';

interface BrandLogoProps {
  size?: number;
  className?: string;
}

const BrandLogo: React.FC<BrandLogoProps> = ({ size = 24, className }) => {
  const maskId = useId();

  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      viewBox="12 12 40 40"
      width={size}
      height={size}
      fill="none"
      aria-hidden="true"
      focusable="false"
      className={className}
    >
      <defs>
        <mask id={maskId}>
          <rect x="12" y="12" width="40" height="40" fill="white" />
          <path d="M26 22H38M22 26V38M42 26V38M26 42H38" stroke="black" strokeWidth="2.5" strokeLinecap="round" />
        </mask>
      </defs>
      <g mask={`url(#${maskId})`}>
        <rect x="14" y="14" width="16" height="16" rx="4" fill="#38bdf8" />
        <rect x="34" y="14" width="16" height="16" rx="4" fill="#e2e8f0" />
        <rect x="14" y="34" width="16" height="16" rx="4" fill="#94a3b8" />
        <rect x="35" y="35" width="14" height="14" rx="3" fill="#38bdf8" fillOpacity="0.35" stroke="#38bdf8" strokeWidth="2" />
      </g>
    </svg>
  );
};

export default BrandLogo;
