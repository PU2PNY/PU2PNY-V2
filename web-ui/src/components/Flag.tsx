// Crisp inline SVG country flags (renders full-color on Windows Chrome, Linux, macOS,
// Android & iOS — even completely offline — avoiding Windows' "BR"/"US" emoji letter fallback).

const COUNTRY_NAMES: Record<string, string> = {
  BR: 'Brasil', US: 'Estados Unidos', PT: 'Portugal', ES: 'Espanha',
  AR: 'Argentina', UY: 'Uruguai', PY: 'Paraguai', CL: 'Chile',
  CO: 'Colômbia', MX: 'México', CA: 'Canadá', GB: 'Reino Unido',
  FR: 'França', DE: 'Alemanha', IT: 'Itália', JP: 'Japão',
  NL: 'Holanda', BE: 'Bélgica', CH: 'Suíça', AU: 'Austrália',
  PL: 'Polônia', SE: 'Suécia', NO: 'Noruega', PE: 'Peru',
  BO: 'Bolívia', VE: 'Venezuela', EC: 'Equador',
};

export function countryName(cc?: string, fallback?: string): string {
  const c = String(cc || '').toUpperCase().trim();
  return COUNTRY_NAMES[c] || fallback || c || '';
}

export function Flag({ code, size = 18 }: { code?: string; size?: number }) {
  const cc = String(code || '').toUpperCase().trim();
  if (cc.length !== 2) return null;
  const h = Math.round(size * 0.72);
  const title = COUNTRY_NAMES[cc] || cc;

  const svgProps = {
    width: size,
    height: h,
    viewBox: '0 0 24 17',
    class: 'flag-svg',
    role: 'img' as const,
    'aria-label': title,
  };

  switch (cc) {
    case 'BR':
      return (
        <svg {...svgProps}><title>{title}</title>
          <rect width="24" height="17" rx="2" fill="#009c3b" />
          <polygon points="12,2.2 21.5,8.5 12,14.8 2.5,8.5" fill="#ffdf00" />
          <circle cx="12" cy="8.5" r="3.6" fill="#002776" />
          <path d="M8.7,7.8 Q12,6.4 15.3,9.2" stroke="#ffffff" stroke-width="0.9" fill="none" />
        </svg>
      );
    case 'US':
      return (
        <svg {...svgProps}><title>{title}</title>
          <rect width="24" height="17" rx="2" fill="#b22234" />
          <rect y="2.4" width="24" height="1.8" fill="#fff" />
          <rect y="6" width="24" height="1.8" fill="#fff" />
          <rect y="9.6" width="24" height="1.8" fill="#fff" />
          <rect y="13.2" width="24" height="1.8" fill="#fff" />
          <rect width="10.5" height="9.2" rx="1" fill="#3c3b6e" />
        </svg>
      );
    case 'PT':
      return (
        <svg {...svgProps}><title>{title}</title>
          <rect width="24" height="17" rx="2" fill="#ff0000" />
          <rect width="9.6" height="17" rx="2" fill="#006600" />
          <circle cx="9.6" cy="8.5" r="3" fill="#ffdf00" />
          <rect x="8.2" y="7" width="2.8" height="3.2" rx="0.6" fill="#fff" stroke="#d00" stroke-width="0.6" />
        </svg>
      );
    case 'ES':
      return (
        <svg {...svgProps}><title>{title}</title>
          <rect width="24" height="17" rx="2" fill="#aa151b" />
          <rect y="4.2" width="24" height="8.6" fill="#f1bf00" />
          <rect x="5" y="6.2" width="3" height="4.2" rx="0.6" fill="#aa151b" />
        </svg>
      );
    case 'AR':
      return (
        <svg {...svgProps}><title>{title}</title>
          <rect width="24" height="17" rx="2" fill="#74acdf" />
          <rect y="5.6" width="24" height="5.8" fill="#ffffff" />
          <circle cx="12" cy="8.5" r="1.8" fill="#f6b40e" />
        </svg>
      );
    case 'DE':
      return (
        <svg {...svgProps}><title>{title}</title>
          <rect width="24" height="17" rx="2" fill="#ffce00" />
          <rect width="24" height="11.3" fill="#dd0000" />
          <rect width="24" height="5.7" rx="1" fill="#111111" />
        </svg>
      );
    case 'FR':
      return (
        <svg {...svgProps}><title>{title}</title>
          <rect width="24" height="17" rx="2" fill="#ffffff" />
          <rect width="8" height="17" rx="1" fill="#002395" />
          <rect x="16" width="8" height="17" rx="1" fill="#ed2939" />
        </svg>
      );
    case 'IT':
      return (
        <svg {...svgProps}><title>{title}</title>
          <rect width="24" height="17" rx="2" fill="#ffffff" />
          <rect width="8" height="17" rx="1" fill="#009246" />
          <rect x="16" width="8" height="17" rx="1" fill="#ce2b37" />
        </svg>
      );
    case 'GB':
      return (
        <svg {...svgProps}><title>{title}</title>
          <rect width="24" height="17" rx="2" fill="#012169" />
          <path d="M0,0 L24,17 M24,0 L0,17" stroke="#fff" stroke-width="3.2" />
          <path d="M0,0 L24,17 M24,0 L0,17" stroke="#c8102e" stroke-width="1.4" />
          <path d="M12,0 V17 M0,8.5 H24" stroke="#fff" stroke-width="4.4" />
          <path d="M12,0 V17 M0,8.5 H24" stroke="#c8102e" stroke-width="2.4" />
        </svg>
      );
    case 'JP':
      return (
        <svg {...svgProps}><title>{title}</title>
          <rect width="24" height="17" rx="2" fill="#ffffff" />
          <circle cx="12" cy="8.5" r="4.5" fill="#bc002d" />
        </svg>
      );
    case 'PY':
      return (
        <svg {...svgProps}><title>{title}</title>
          <rect width="24" height="17" rx="2" fill="#0038a8" />
          <rect width="24" height="11.3" fill="#ffffff" />
          <rect width="24" height="5.7" fill="#d52b1e" />
          <circle cx="12" cy="8.5" r="1.4" fill="#ffdf00" />
        </svg>
      );
    case 'UY':
      return (
        <svg {...svgProps}><title>{title}</title>
          <rect width="24" height="17" rx="2" fill="#ffffff" />
          <rect y="2.2" width="24" height="2" fill="#0038a8" />
          <rect y="6.2" width="24" height="2" fill="#0038a8" />
          <rect y="10.2" width="24" height="2" fill="#0038a8" />
          <rect y="14.2" width="24" height="2" fill="#0038a8" />
          <rect width="9" height="8.5" fill="#ffffff" />
          <circle cx="4.5" cy="4.2" r="2.2" fill="#fcd116" />
        </svg>
      );
    case 'CL':
      return (
        <svg {...svgProps}><title>{title}</title>
          <rect width="24" height="17" rx="2" fill="#d52b1e" />
          <rect width="24" height="8.5" fill="#ffffff" />
          <rect width="8.5" height="8.5" fill="#0039a6" />
          <circle cx="4.2" cy="4.2" r="1.4" fill="#ffffff" />
        </svg>
      );
    case 'CO':
      return (
        <svg {...svgProps}><title>{title}</title>
          <rect width="24" height="17" rx="2" fill="#ce1126" />
          <rect width="24" height="12.7" fill="#003893" />
          <rect width="24" height="8.5" fill="#fcd116" />
        </svg>
      );
    case 'MX':
      return (
        <svg {...svgProps}><title>{title}</title>
          <rect width="24" height="17" rx="2" fill="#ffffff" />
          <rect width="8" height="17" fill="#006847" />
          <rect x="16" width="8" height="17" fill="#ce1126" />
          <circle cx="12" cy="8.5" r="1.8" fill="#8c6239" />
        </svg>
      );
    case 'CA':
      return (
        <svg {...svgProps}><title>{title}</title>
          <rect width="24" height="17" rx="2" fill="#ffffff" />
          <rect width="6" height="17" fill="#ff0000" />
          <rect x="18" width="6" height="17" fill="#ff0000" />
          <polygon points="12,4 14,9 12,13 10,9" fill="#ff0000" />
        </svg>
      );
    default:
      return (
        <span class="flag-fallback" title={title}>{cc}</span>
      );
  }
}
