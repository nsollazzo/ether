import { Button, Input } from "@braedonsaunders/appkit-ui";
import { ArrowUp, ChevronRight, Folder } from "lucide-react";
import { useEffect, useState } from "react";
import { MutationError } from "../../components/feedback";
import { t } from "../../i18n";
import { localFoldersApi, type ServerFolderListing } from "./localFoldersApi";

function ServerFolderBrowser({
  listing,
  busy,
  error,
  onBrowse,
  pathDraft,
  onPathDraft,
}: {
  listing: ServerFolderListing | null;
  busy: boolean;
  error: unknown;
  onBrowse: (path: string) => void;
  pathDraft: string;
  onPathDraft: (next: string) => void;
}) {
  return (
    <div className="space-y-4">
      <form
        className="flex items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          const target = pathDraft.trim();
          if (target) onBrowse(target);
        }}
      >
        <Button
          type="button"
          size="sm"
          variant="ghost"
          aria-label={t("Up")}
          title={t("Up")}
          disabled={busy || !listing || !listing.parent || listing.parent === listing.path}
          onClick={() => {
            if (listing?.parent) onBrowse(listing.parent);
          }}
        >
          <ArrowUp size={16} />
        </Button>
        <div className="min-w-0 flex-1">
          <Input
            value={pathDraft}
            onChange={(e) => onPathDraft(e.target.value)}
            placeholder={t("/mnt/media or \\\\nas\\share")}
            aria-label={t("Go to folder path")}
          />
        </div>
        <Button type="submit" size="sm" variant="outline" disabled={busy || !pathDraft.trim()}>
          {t("Go")}
        </Button>
      </form>

      {error ? <MutationError error={error} /> : null}

      {listing ? (
        listing.folders.length === 0 ? (
          <p className="py-4 text-center text-sm text-fg-muted">
            {t("No subfolders in this folder.")}
          </p>
        ) : (
          <ul
            aria-label={t("Subfolders")}
            className="max-h-96 divide-y divide-border overflow-auto rounded-xl border border-border bg-surface"
          >
            {listing.folders.map((entry) => (
              <li key={entry.path}>
                <button
                  type="button"
                  disabled={busy}
                  className="flex w-full items-center gap-3 px-4 py-3 text-left text-sm text-fg hover:bg-surface-hover disabled:opacity-50"
                  onClick={() => onBrowse(entry.path)}
                >
                  <Folder size={18} className="shrink-0 text-fg-muted" aria-hidden />
                  <span className="min-w-0 flex-1 break-words">{entry.name}</span>
                  <ChevronRight size={16} className="shrink-0 text-fg-subtle" aria-hidden />
                </button>
              </li>
            ))}
          </ul>
        )
      ) : null}
    </div>
  );
}

export function FolderSourceBrowser({
  initialPath = "",
  submitLabel,
  onClose,
  onSave,
}: {
  initialPath?: string;
  submitLabel: string;
  onClose: () => void;
  onSave: (path: string) => Promise<void>;
}) {
  const [listing, setListing] = useState<ServerFolderListing | null>(null);
  const [pathDraft, setPathDraft] = useState(initialPath);
  const [browseBusy, setBrowseBusy] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<unknown>(null);

  const loadFolder = async (path: string) => {
    setBrowseBusy(true);
    setError(null);
    try {
      const res = await localFoldersApi.folders(path);
      setListing(res);
      setPathDraft(res.path);
    } catch (e) {
      setError(e);
    } finally {
      setBrowseBusy(false);
    }
  };

  useEffect(() => {
    setPathDraft(initialPath);
    void loadFolder(initialPath);
  }, [initialPath]);

  const chosen = pathDraft.trim() || listing?.path || "";

  const submit = async () => {
    if (!chosen) return;
    setSaving(true);
    setError(null);
    try {
      await onSave(chosen);
      onClose();
    } catch (e) {
      setError(e);
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="space-y-4">
      <ServerFolderBrowser
        listing={listing}
        busy={browseBusy || saving}
        error={error}
        onBrowse={(p) => void loadFolder(p)}
        pathDraft={pathDraft}
        onPathDraft={setPathDraft}
      />
      <div className="flex justify-between gap-2">
        <Button variant="ghost" disabled={saving} onClick={onClose}>
          {t("Back")}
        </Button>
        <Button disabled={saving || browseBusy || !chosen} onClick={() => void submit()}>
          {submitLabel}
        </Button>
      </div>
    </div>
  );
}
