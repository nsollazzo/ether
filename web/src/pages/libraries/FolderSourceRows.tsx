import { Button, confirmDialog, toast } from "@braedonsaunders/appkit-ui";
import { Folder } from "lucide-react";
import { useState } from "react";
import { Drawer } from "../../components/Drawer";
import { ErrorPanel } from "../../components/feedback";
import { t, tn } from "../../i18n";
import { errorMessage } from "../../lib/api";
import { formatNumber, parseTime } from "../../lib/format";
import { useAsync, useInterval } from "../../lib/hooks";
import { FolderSourceBrowser } from "./FolderSourceBrowser";
import { LocalNeedsLookTab } from "./LocalFoldersLibrary";
import { localFoldersApi, plainOfflineReason, type LocalFolderRoot } from "./localFoldersApi";

export function FolderSourceRows({
  libraryId,
  sources,
  onChanged,
}: {
  libraryId: number;
  sources: string[];
  onChanged?: () => void;
}) {
  const folderIDs = sources.filter((id) => id.startsWith("folder:")).join(",");
  const roots = useAsync(
    (signal) => (folderIDs ? localFoldersApi.listRoots(libraryId, signal) : Promise.resolve([])),
    [libraryId, folderIDs],
  );
  const [drawer, setDrawer] = useState<{
    root: LocalFolderRoot;
    mode: "change" | "links" | "unmatched";
  } | null>(null);
  const [busy, setBusy] = useState<number | null>(null);
  const scanning = (root: LocalFolderRoot) =>
    (parseTime(root.lastScanStarted)?.getTime() ?? 0) >
    (parseTime(root.lastScanFinished)?.getTime() ?? 0);
  useInterval(() => void roots.reload(), roots.data?.some(scanning) ? 3000 : null);
  const mutate = async (root: LocalFolderRoot, action: () => Promise<unknown>) => {
    setBusy(root.id);
    try {
      await action();
      await roots.reload();
      onChanged?.();
    } catch (error) {
      toast.error(errorMessage(error));
    } finally {
      setBusy(null);
    }
  };
  const remove = async (root: LocalFolderRoot) => {
    const confirmed = await confirmDialog({
      title: t("Remove folder"),
      message: t("Stop using “{path}” in this library?", { path: root.path }),
      confirmLabel: t("Remove folder"),
      cancelLabel: t("Cancel"),
      tone: "danger",
    });
    if (confirmed) await mutate(root, () => localFoldersApi.removeRoot(root.id));
  };
  return (
    <>
      {roots.error ? <ErrorPanel error={roots.error} onRetry={() => void roots.reload()} /> : null}
      {roots.data?.length ? (
        <ul aria-label={t("Library folders")}>
          {roots.data.map((root) => (
            <li
              key={root.id}
              className="flex flex-wrap items-center justify-between gap-3 border-t border-border px-5 py-4"
            >
              <div className="min-w-0 space-y-1">
                <div className="flex items-center gap-2 font-medium">
                  <Folder size={16} className="shrink-0 text-fg-muted" aria-hidden />
                  <span className="break-all">{root.path}</span>
                </div>
                <div className="flex flex-wrap gap-x-3 text-sm text-fg-muted">
                  <span title={root.online ? undefined : plainOfflineReason(root.offlineReason)}>
                    {!root.online ? t("Offline") : scanning(root) ? t("Scanning…") : t("Online")}
                  </span>
                  {root.needsLookCount > 0 ? (
                    <button
                      type="button"
                      className="text-link hover:underline"
                      onClick={() => setDrawer({ root, mode: "unmatched" })}
                    >
                      {tn(
                        root.needsLookCount,
                        "{count} file not matched",
                        "{count} files not matched",
                        { count: formatNumber(root.needsLookCount, 0) },
                      )}
                    </button>
                  ) : null}
                  {root.unreadableCount > 0 ? (
                    <span>
                      {tn(
                        root.unreadableCount,
                        "{count} unreadable file",
                        "{count} unreadable files",
                        {
                          count: formatNumber(root.unreadableCount, 0),
                        },
                      )}
                    </span>
                  ) : null}
                </div>
                {root.linkMount ? (
                  <p className="break-all text-sm text-fg-muted">
                    {t("Links can point to {path}", { path: root.linkMount })}
                  </p>
                ) : null}
              </div>
              <div className="flex flex-wrap gap-2">
                <Button
                  size="sm"
                  variant="outline"
                  disabled={busy === root.id || scanning(root)}
                  onClick={() => void mutate(root, () => localFoldersApi.rescanRoot(root.id))}
                >
                  {t("Rescan")}
                </Button>
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => setDrawer({ root, mode: "change" })}
                >
                  {t("Change folder")}
                </Button>
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => setDrawer({ root, mode: "links" })}
                >
                  {t("Link folder")}
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  disabled={busy === root.id}
                  onClick={() => void remove(root)}
                >
                  {t("Remove")}
                </Button>
              </div>
            </li>
          ))}
        </ul>
      ) : null}
      {drawer ? (
        <Drawer
          open
          size="lg"
          onClose={() => setDrawer(null)}
          title={
            drawer.mode === "unmatched"
              ? t("Unmatched files")
              : drawer.mode === "links"
                ? t("Link folder")
                : t("Change folder")
          }
        >
          {drawer.mode === "unmatched" ? (
            <LocalNeedsLookTab
              libraryId={libraryId}
              rootId={drawer.root.id}
              roots={[drawer.root]}
              onResolved={async () => {
                await roots.reload();
              }}
            />
          ) : (
            <>
              {drawer.mode === "links" && drawer.root.linkMount ? (
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() =>
                    void mutate(drawer.root, async () => {
                      await localFoldersApi.setLinkMount(drawer.root.id, "");
                      setDrawer(null);
                    })
                  }
                >
                  {t("Clear link folder")}
                </Button>
              ) : null}
              <FolderSourceBrowser
                initialPath={drawer.mode === "links" ? drawer.root.linkMount : drawer.root.path}
                submitLabel={t("Save folder")}
                onClose={() => setDrawer(null)}
                onSave={async (path) => {
                  if (drawer.mode === "links")
                    await localFoldersApi.setLinkMount(drawer.root.id, path);
                  else await localFoldersApi.editRoot(drawer.root.id, path);
                  await roots.reload();
                  onChanged?.();
                }}
              />
            </>
          )}
        </Drawer>
      ) : null}
    </>
  );
}
