import { useRef, type InputHTMLAttributes, type RefObject } from "react";

import { Icon } from "@/components/icon";
import { SEARCH_SHORTCUT_LABEL, useSearchShortcut } from "@/hooks/use-search-shortcut";

type SearchFieldProps = Omit<InputHTMLAttributes<HTMLInputElement>, "type" | "onChange"> & {
  value: string;
  onValueChange: (value: string) => void;
  inputRef?: RefObject<HTMLInputElement | null>;
  // Register the ⌘K / Ctrl+K shortcut for this field. Only one field per page should.
  shortcut?: boolean;
};

// The design's toolbar search box: icon, borderless input, and shortcut hint.
export function SearchField({
  value,
  onValueChange,
  inputRef,
  shortcut = true,
  ...inputProps
}: SearchFieldProps) {
  const localRef = useRef<HTMLInputElement>(null);
  const ref = inputRef ?? localRef;
  useSearchShortcut(shortcut ? ref : NO_REF);

  return (
    <label className="search">
      <Icon name="search" />
      <input
        ref={ref}
        type="text"
        autoComplete="off"
        spellCheck={false}
        value={value}
        onChange={(event) => onValueChange(event.target.value)}
        {...inputProps}
      />
      {shortcut && <kbd>{SEARCH_SHORTCUT_LABEL}</kbd>}
    </label>
  );
}

const NO_REF: RefObject<HTMLInputElement | null> = { current: null };
