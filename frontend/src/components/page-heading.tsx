import type { ReactNode } from "react";

export function PageHeading({
  eyebrow,
  title,
  description,
  compact = false,
  children,
}: {
  eyebrow: string;
  title: string;
  description: string;
  compact?: boolean;
  // Rendered to the right of the title (status pills, action buttons).
  children?: ReactNode;
}) {
  return (
    <div className={`page-heading${compact ? " compact" : ""}`}>
      <div>
        <p className="eyebrow">{eyebrow}</p>
        <h1>{title}</h1>
        <p>{description}</p>
      </div>
      {children}
    </div>
  );
}
