// Formatting of metric values by the UCUM unit OpenTelemetry instruments report ("ms", "By",
// "{request}", …).

export interface FormattedValue {
  value: string;
  unit: string;
  // True when the value was converted to a more readable unit (1,500 ms → 1.5 s), so axis ticks
  // must show the unit next to each value.
  scaled: boolean;
}

const SECONDS_PER_UNIT: Record<string, number> = {
  ns: 1e-9,
  us: 1e-6,
  ms: 1e-3,
  s: 1,
  min: 60,
  h: 3600,
  d: 86400,
};

const BYTES_PER_UNIT: Record<string, number> = {
  By: 1,
  KiBy: 1024,
  MiBy: 1024 ** 2,
  GiBy: 1024 ** 3,
  KBy: 1e3,
  MBy: 1e6,
  GBy: 1e9,
};

// formatMetricValue formats value for display. perSecond marks a rate (a counter's increase per
// second): "/s" is appended to the unit.
export function formatMetricValue(value: number, unit: string, perSecond = false): FormattedValue {
  const rate = perSecond ? "/s" : "";

  if (!perSecond && unit in SECONDS_PER_UNIT) {
    return { ...formatSeconds(value * SECONDS_PER_UNIT[unit]), scaled: true };
  }
  if (unit in BYTES_PER_UNIT) {
    const bytes = formatBytes(value * BYTES_PER_UNIT[unit]);
    return { value: bytes.value, unit: bytes.unit + rate, scaled: true };
  }
  if (unit === "1") {
    // Dimensionless (a ratio or a plain count).
    return { value: formatNumber(value), unit: rate.replace("/", "per "), scaled: false };
  }
  return { value: formatNumber(value), unit: displayUnit(unit) + rate, scaled: false };
}

// formatAxisTick formats a y-axis tick: compact, with the unit only when it varies by tick.
export function formatAxisTick(value: number, unit: string, perSecond = false): string {
  const formatted = formatMetricValue(value, unit, perSecond);
  return formatted.scaled ? `${formatted.value} ${formatted.unit}` : formatted.value;
}

// displayUnit makes a UCUM unit readable: "{request}" → "requests", "By/s" → "B/s",
// "Cel" → "°C".
export function displayUnit(unit: string): string {
  return unit
    .replace(/\{([^}]*)\}/g, (_, word: string) => plural(word))
    .replace(/\bBy\b/g, "B")
    .replace(/\bCel\b/g, "°C");
}

// plural turns a UCUM annotation, by convention a singular noun ("{request}", "{query}"), into
// its plural. Annotations already in the plural ("{requests}") are kept.
function plural(word: string): string {
  if (/[^s]s$/i.test(word)) return word; // requests, packets
  if (/(s|x|z|ch|sh)$/i.test(word)) return `${word}es`; // process → processes, class → classes
  if (/[^aeiou]y$/i.test(word)) return `${word.slice(0, -1)}ies`; // query → queries, puppy → puppies
  return `${word}s`; // request → requests, day → days
}

export function formatNumber(value: number): string {
  const abs = Math.abs(value);
  if (abs >= 1e5) {
    return value.toLocaleString(undefined, { notation: "compact", maximumFractionDigits: 1 });
  }
  if (abs !== 0 && abs < 0.001) {
    return value.toExponential(1);
  }
  const fractionDigits = abs >= 100 ? 0 : abs >= 10 ? 1 : abs >= 1 ? 2 : 3;
  return value.toLocaleString(undefined, { maximumFractionDigits: fractionDigits });
}

function formatSeconds(seconds: number): { value: string; unit: string } {
  const abs = Math.abs(seconds);
  if (abs === 0) return { value: "0", unit: "s" };
  if (abs < 1e-6) return { value: formatNumber(seconds * 1e9), unit: "ns" };
  if (abs < 1e-3) return { value: formatNumber(seconds * 1e6), unit: "µs" };
  if (abs < 1) return { value: formatNumber(seconds * 1e3), unit: "ms" };
  if (abs < 60) return { value: formatNumber(seconds), unit: "s" };
  if (abs < 3600) return { value: formatNumber(seconds / 60), unit: "min" };
  return { value: formatNumber(seconds / 3600), unit: "h" };
}

function formatBytes(bytes: number): { value: string; unit: string } {
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let scaled = bytes;
  let index = 0;
  while (Math.abs(scaled) >= 1024 && index < units.length - 1) {
    scaled /= 1024;
    index++;
  }
  return { value: formatNumber(scaled), unit: units[index] };
}
