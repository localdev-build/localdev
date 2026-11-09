export function Logo() {
  return (
    <a
      className="brand"
      href="https://localdev.build"
      target="_blank"
      rel="noreferrer noopener"
      aria-label="localdev.build website"
    >
      <svg className="brand-mark" viewBox="0 0 256 256" aria-hidden="true">
        <g className="logo-main">
          {[12, 60, 108, 156, 204].map((y) => (
            <rect key={y} x="60" y={y} width="40" height="40" rx="6" />
          ))}
          <rect x="108" y="60" width="40" height="40" rx="6" />
          <rect x="108" y="156" width="40" height="40" rx="6" />
        </g>
        <rect className="logo-tip" x="156" y="108" width="40" height="40" rx="6" />
      </svg>
      <span className="brand-name">
        localdev<span>.build</span>
      </span>
    </a>
  );
}
