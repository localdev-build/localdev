import { useEffect, useId, useRef, useState, type KeyboardEvent } from "react";

import { Icon } from "@/components/icon";

// ServiceFilter is a dropdown for choosing which services to show. It stays usable with dozens
// of services: the list is searchable and scrolls, and the button sums up the choice ("All
// services", "checkout", "3 of 24 services").
export function ServiceFilter({
  services,
  selected,
  onChange,
}: {
  services: string[];
  // null means all services, including ones that appear later.
  selected: Set<string> | null;
  onChange: (next: Set<string> | null) => void;
}) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const wrapRef = useRef<HTMLDivElement>(null);
  const buttonRef = useRef<HTMLButtonElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const menuId = useId();

  useEffect(() => {
    if (!open) return;
    searchRef.current?.focus();
    function closeOnOutsideClick(event: MouseEvent) {
      if (wrapRef.current && !wrapRef.current.contains(event.target as Node)) setOpen(false);
    }
    document.addEventListener("mousedown", closeOnOutsideClick);
    return () => document.removeEventListener("mousedown", closeOnOutsideClick);
  }, [open]);

  const words = query.trim().toLowerCase();
  const matches = words ? services.filter((service) => service.toLowerCase().includes(words)) : services;
  const isOn = (service: string) => !selected || selected.has(service);

  // A selection that covers every service becomes null, so services that appear later are shown.
  function choose(next: Set<string>) {
    onChange(services.length > 0 && services.every((service) => next.has(service)) ? null : next);
  }

  function toggle(service: string) {
    const next = new Set(selected ?? services);
    if (next.has(service)) {
      next.delete(service);
    } else {
      next.add(service);
    }
    choose(next);
  }

  function setMatching(on: boolean) {
    if (!words) {
      onChange(on ? null : new Set());
      return;
    }
    const next = new Set(selected ?? services);
    for (const service of matches) {
      if (on) next.add(service);
      else next.delete(service);
    }
    choose(next);
  }

  function close() {
    setOpen(false);
    setQuery("");
    buttonRef.current?.focus();
  }

  function handleKeyDown(event: KeyboardEvent) {
    if (event.key === "Escape") {
      event.stopPropagation();
      close();
    }
  }

  let summary: string;
  if (!selected) summary = "All services";
  else if (selected.size === 0) summary = "No services";
  else if (selected.size === 1) summary = Array.from(selected)[0];
  else summary = `${selected.size} of ${services.length} services`;

  return (
    <div className="service-filter" ref={wrapRef} onKeyDown={handleKeyDown}>
      <button
        ref={buttonRef}
        className={`button secondary${selected ? " toggled" : ""}`}
        aria-haspopup="true"
        aria-expanded={open}
        aria-controls={menuId}
        onClick={() => (open ? close() : setOpen(true))}
        title={selected ? Array.from(selected).join(", ") || "No services" : undefined}
      >
        <Icon name="filter" />
        <span className="service-filter-summary">{summary}</span>
        <Icon name="chevron" size={14} />
      </button>
      {open && (
        <div className="service-filter-menu" id={menuId} role="group" aria-label="Services to show">
          <input
            ref={searchRef}
            className="service-filter-search"
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder={`Search ${services.length} services…`}
            aria-label="Search services"
          />
          <div className="service-filter-actions">
            <button className="text-button" onClick={() => setMatching(true)}>
              {words ? "Select matching" : "All"}
            </button>
            <button className="text-button" onClick={() => setMatching(false)}>
              {words ? "Clear matching" : "None"}
            </button>
          </div>
          <ul className="service-filter-list">
            {matches.map((service) => (
              <li key={service}>
                <label>
                  <input type="checkbox" checked={isOn(service)} onChange={() => toggle(service)} />
                  <span title={service}>{service}</span>
                </label>
                <button className="service-filter-only" onClick={() => choose(new Set([service]))}>
                  Only
                </button>
              </li>
            ))}
            {matches.length === 0 && (
              <li className="service-filter-empty">
                {services.length === 0 ? "No services yet." : `No services match “${query.trim()}”.`}
              </li>
            )}
          </ul>
        </div>
      )}
    </div>
  );
}
