// Canonical status color tones shared by every page. Pages previously each
// invented their own success/error colors (green-500 vs emerald-600, etc.) -
// keep them all pointing at this one source so a color change lands everywhere.
export const STATUS_TONES = {
  emerald: {
    text: "text-emerald-600 dark:text-emerald-400",
    pill: "text-emerald-600 bg-emerald-50 dark:bg-emerald-950/30 dark:text-emerald-400",
    dot: "bg-emerald-500",
  },
  red: {
    text: "text-red-600 dark:text-red-400",
    pill: "text-red-600 bg-red-50 dark:bg-red-950/30 dark:text-red-400",
    dot: "bg-red-500",
  },
  orange: {
    text: "text-orange-600 dark:text-orange-400",
    pill: "text-orange-600 bg-orange-50 dark:bg-orange-950/30 dark:text-orange-400",
    dot: "bg-orange-500",
  },
  yellow: {
    text: "text-yellow-600 dark:text-yellow-400",
    pill: "text-yellow-600 bg-yellow-50 dark:bg-yellow-950/30 dark:text-yellow-400",
    dot: "bg-yellow-500",
  },
  blue: {
    text: "text-blue-600 dark:text-blue-400",
    pill: "text-blue-600 bg-blue-50 dark:bg-blue-950/30 dark:text-blue-400",
    dot: "bg-blue-500",
  },
  purple: {
    text: "text-purple-600 dark:text-purple-400",
    pill: "text-purple-600 bg-purple-50 dark:bg-purple-950/30 dark:text-purple-400",
    dot: "bg-purple-500",
  },
  gray: {
    text: "text-gray-600 dark:text-gray-400",
    pill: "text-gray-600 bg-gray-50 dark:bg-gray-950/30 dark:text-gray-400",
    dot: "bg-gray-500",
  },
} as const;

export type StatusTone = keyof typeof STATUS_TONES;
