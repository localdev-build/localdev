import { useState } from "react";

import type { APIError } from "@/api/api";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { Icon } from "@/components/icon";
import { pluralize } from "@/lib/format";
import { useProjectStore } from "@/stores/projectStore";

const MAX_NAMES_SHOWN = 3;

// listNames writes "a, b and c", shortening long lists: "a, b, c and 7 more".
function listNames(names: string[]): string {
  if (names.length <= 1) return names.join("");
  const shown = names.slice(0, Math.min(MAX_NAMES_SHOWN, names.length - 1));
  const rest = names.length - shown.length;
  return `${shown.join(", ")} and ${rest === 1 ? names[names.length - 1] : `${rest} more`}`;
}

// EnvironmentChangesBar says what the environment edits haven't reached yet: the Projectfile
// (unsaved) and the running processes (restart required), with the actions that fix each.
export function EnvironmentChangesBar() {
  const project = useProjectStore((state) => state.project);
  const restarting = useProjectStore((state) => state.restarting);
  const saveEnvironment = useProjectStore((state) => state.saveEnvironment);
  const discardEnvironmentChanges = useProjectStore((state) => state.discardEnvironmentChanges);
  const restartServices = useProjectStore((state) => state.restartServices);

  const [confirming, setConfirming] = useState<"save" | "discard" | null>(null);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<APIError | null>(null);

  const services = Array.from(project.binaries.values());
  const unsavedScopes = [
    ...(project.environmentUnsaved ? ["shared environment"] : []),
    ...services.filter((service) => service.environmentUnsaved).map((service) => service.name),
  ];
  const restartPending = services.filter((service) => service.restartPending).map((service) => service.name);
  const restartingPending = restartPending.some((name) => restarting.has(name));

  if (!project.unsavedChanges && restartPending.length === 0 && !failure) return null;

  const run = async (action: () => Promise<APIError | null>) => {
    setConfirming(null);
    setBusy(true);
    setFailure(await action());
    setBusy(false);
  };

  return (
    <div className="env-changes">
      {project.unsavedChanges && (
        <div className="env-changes-row">
          <Icon name="edit" size={16} />
          <p>
            <b>Unsaved changes</b>
            <span>{listNames(unsavedScopes)}: not in the Projectfile yet.</span>
          </p>
          <button type="button" className="button secondary" disabled={busy} onClick={() => setConfirming("discard")}>
            Discard
          </button>
          <button type="button" className="button primary" disabled={busy} onClick={() => setConfirming("save")}>
            <Icon name="save" size={15} /> Save to Projectfile
          </button>
        </div>
      )}

      {restartPending.length > 0 && (
        <div className="env-changes-row">
          <Icon name="refresh" size={16} />
          <p>
            <b>Restart required</b>
            <span>{listNames(restartPending)}: still running with the previous environment.</span>
          </p>
          <button
            type="button"
            className="button secondary"
            disabled={restartingPending}
            onClick={() => void run(() => restartServices(restartPending))}
          >
            {restartingPending ? "Restarting…" : `Restart ${pluralize(restartPending.length, "service")}`}
          </button>
        </div>
      )}

      {failure && (
        <div className="env-changes-error" role="alert">
          <Icon name="alert" size={16} />
          {failure.status === 409 ? (
            <p>
              <b>The Projectfile changed on disk, so nothing was written.</b>
              <span>
                Your edits are still here. Discard them to load the file as it is now, or make the same changes in the
                file by hand.
              </span>
            </p>
          ) : (
            <p>
              <b>That didn't work.</b>
              <span>{failure.message}</span>
            </p>
          )}
          <button type="button" className="icon-button" aria-label="Dismiss this message" onClick={() => setFailure(null)}>
            <Icon name="close" size={15} />
          </button>
        </div>
      )}

      {confirming === "save" && (
        <ConfirmDialog
          title="Save to Projectfile?"
          confirmLabel="Save to Projectfile"
          onCancel={() => setConfirming(null)}
          onConfirm={() => void run(saveEnvironment)}
        >
          <p>The variables of {listNames(unsavedScopes)} will be written to:</p>
          <code>{project.projectfile}</code>
          <p>Comments and formatting are kept. Running services are not restarted.</p>
        </ConfirmDialog>
      )}
      {confirming === "discard" && (
        <ConfirmDialog
          title="Discard your changes?"
          confirmLabel="Discard changes"
          onCancel={() => setConfirming(null)}
          onConfirm={() => void run(discardEnvironmentChanges)}
        >
          <p>Your edits to {listNames(unsavedScopes)} will be lost, and the variables will be read again from:</p>
          <code>{project.projectfile}</code>
        </ConfirmDialog>
      )}
    </div>
  );
}
