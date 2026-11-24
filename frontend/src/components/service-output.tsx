import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { toast } from "sonner";

import { APIError, GetServiceOutput, type OutputStream, type ServiceOutput } from "@/api/api";
import { Icon } from "@/components/icon";
import { pluralize } from "@/lib/format";

const OUTPUT_POLL_MS = 2000;
const OUTPUT_TAIL_LINES = 500;
// How close to the bottom (in pixels) still counts as following the output.
const FOLLOW_THRESHOLD_PX = 24;

const STREAMS: ReadonlyArray<{ key: OutputStream; label: string }> = [
  { key: "stdout", label: "stdout" },
  { key: "stderr", label: "stderr" },
];

// Terminal escape sequences (colours, cursor movement) that services write for a terminal.
// eslint-disable-next-line no-control-regex
const TERMINAL_ESCAPES = /\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[@-Z\\-_]/g;

function withoutTerminalEscapes(line: string): string {
  return line.replace(TERMINAL_ESCAPES, "");
}

type OutputState =
  | { state: "loading" }
  | { state: "error"; message: string }
  | { state: "ready"; output: ServiceOutput };

// ServiceOutputPanel shows the end of what a service wrote to stdout or stderr, and keeps it
// current while it is shown. Output that services send over OTLP is on the Logs page instead.
export function ServiceOutputPanel({ service, initialStream }: { service: string; initialStream: OutputStream }) {
  const [stream, setStream] = useState<OutputStream>(initialStream);
  const output = useServiceOutput(service, stream);
  const scroller = useRef<HTMLPreElement>(null);
  const following = useRef(true);

  // Keep the newest line in view, unless the reader has scrolled up to read something.
  useLayoutEffect(() => {
    const element = scroller.current;
    if (element && following.current) element.scrollTop = element.scrollHeight;
  }, [output]);

  function changeStream(next: OutputStream) {
    following.current = true;
    setStream(next);
  }

  async function copyPath(path: string) {
    try {
      await navigator.clipboard.writeText(path);
      toast.success("Copied the file path to clipboard");
    } catch {
      toast.error("Could not copy to clipboard");
    }
  }

  const ready = output.state === "ready" ? output.output : null;
  const lines = ready ? ready.lines.map(withoutTerminalEscapes) : [];

  return (
    <div className="service-output">
      <div className="service-output-head">
        <span>Output</span>
        <div className="level-tabs" role="tablist" aria-label={`${service} output stream`}>
          {STREAMS.map((tab) => (
            <button
              key={tab.key}
              type="button"
              role="tab"
              aria-selected={stream === tab.key}
              className={stream === tab.key ? "active" : ""}
              onClick={() => changeStream(tab.key)}
            >
              {tab.label}
            </button>
          ))}
        </div>
      </div>
      {output.state === "loading" && <div className="service-output-empty">Loading output…</div>}
      {output.state === "error" && (
        <div className="service-output-empty danger">Could not load the output: {output.message}</div>
      )}
      {ready && lines.length === 0 && (
        <div className="service-output-empty">Nothing written to {stream} yet.</div>
      )}
      {ready && lines.length > 0 && (
        <pre
          ref={scroller}
          className="service-output-lines"
          tabIndex={0}
          aria-label={`${service} ${stream}`}
          onScroll={(event) => {
            const element = event.currentTarget;
            following.current =
              element.scrollHeight - element.scrollTop - element.clientHeight < FOLLOW_THRESHOLD_PX;
          }}
        >
          {lines.join("\n")}
        </pre>
      )}
      {ready?.path && (
        <div className="service-output-foot">
          <span>
            {ready.truncated
              ? `The last ${pluralize(ready.lines.length, "line")}; the whole output is in`
              : "Also written to"}
          </span>
          <code title={ready.path}>{ready.path}</code>
          <button
            type="button"
            className="row-action"
            onClick={() => void copyPath(ready.path)}
            aria-label="Copy the file path"
            title="Copy the file path"
          >
            <Icon name="copy" size={14} />
          </button>
        </div>
      )}
    </div>
  );
}

// useServiceOutput polls the end of a service's output while the page is visible.
function useServiceOutput(service: string, stream: OutputStream): OutputState {
  const [output, setOutput] = useState<OutputState>({ state: "loading" });

  useEffect(() => {
    let cancelled = false;
    setOutput({ state: "loading" });

    async function load() {
      if (document.hidden) return;
      let result: ServiceOutput | APIError;
      try {
        result = await GetServiceOutput(service, stream, OUTPUT_TAIL_LINES);
      } catch {
        result = new APIError("the Localdev backend may be unreachable");
      }
      if (cancelled) return;
      if (result instanceof APIError) {
        const message = result.message;
        // Keep showing the last output if a later poll fails.
        setOutput((previous) => (previous.state === "ready" ? previous : { state: "error", message }));
        return;
      }
      setOutput((previous) =>
        previous.state === "ready" && sameOutput(previous.output, result) ? previous : { state: "ready", output: result },
      );
    }

    void load();
    const id = window.setInterval(() => void load(), OUTPUT_POLL_MS);
    return () => {
      cancelled = true;
      window.clearInterval(id);
    };
  }, [service, stream]);

  return output;
}

function sameOutput(a: ServiceOutput, b: ServiceOutput): boolean {
  return (
    a.path === b.path &&
    a.truncated === b.truncated &&
    a.lines.length === b.lines.length &&
    a.lines.every((line, i) => line === b.lines[i])
  );
}
