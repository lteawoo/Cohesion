import React from 'react';

interface BrandLogoProps {
  size?: number;
  className?: string;
}

const BrandLogo: React.FC<BrandLogoProps> = ({ size = 24, className }) => (
  <svg
    xmlns="http://www.w3.org/2000/svg"
    viewBox="0 0 64 64"
    width={size}
    height={size}
    fill="none"
    aria-hidden="true"
    focusable="false"
    className={className}
  >
    <rect x="2" y="2" width="60" height="60" rx="14" fill="#0f172a" stroke="#334155" strokeWidth="2" />
    <rect x="14" y="16" width="16" height="14" rx="4" fill="#38bdf8" />
    <rect x="34" y="16" width="16" height="14" rx="4" fill="#e2e8f0" />
    <rect x="14" y="34" width="16" height="14" rx="4" fill="#94a3b8" />
    <rect x="34" y="34" width="16" height="14" rx="4" fill="#38bdf8" fillOpacity="0.35" stroke="#38bdf8" strokeWidth="2" />
    <path d="M26 23H38M22 26V38M42 26V38M26 41H38" stroke="#0f172a" strokeWidth="2.5" strokeLinecap="round" />
  </svg>
);

export default BrandLogo;
