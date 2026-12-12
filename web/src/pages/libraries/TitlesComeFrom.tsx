import { Folder } from "lucide-react";
import { FolderSourceBrowser } from "./FolderSourceBrowser";
import { FolderSourceRows } from "./FolderSourceRows";
import { ArrReleasePolicy } from "./ArrReleasePolicy";
import { LibraryListSourceFields, libraryListSourceID } from "./LibraryListSource";
import { isSourceComplete, newSourceFromDescriptor } from "../../lib/rules";
import type { Source } from "../../lib/contract";
import { sourceName, sourceLabel, tvdbSourceError } from "./CatalogueSources";
import {
  Badge,
  Button,
  Checkbox,
  SettingsSection,
  buttonVariants,
  toast,
} from "@braedonsaunders/appkit-ui";
import { useState, type ReactNode } from "react";
import { Link } from "react-router-dom";
import { Drawer } from "../../components/Drawer";
import { SettingsRow } from "../../components/SettingsRow";
import { ErrorPanel } from "../../components/feedback";
import { t } from "../../i18n";
import { formatNumber } from "../../lib/format";
import { errorMessage } from "../../lib/api";
import { useAsync, useInterval } from "../../lib/hooks";
import { librariesApi, type Library } from "./api";
import { SourceIcon, catalogueCapNote, catalogueCountLabel, sourceOwner } from "./CatalogueSources";
export function TitlesComeFrom({
  library,
  sources,
  onChange,
  children,
  onFoldersChanged,
  folders = [],
  onFolderPaths,
}: {
  library: Library;
  sources: string[];
  onChange: (sources: string[]) => void;
  children?: ReactNode;
  onFoldersChanged?: () => void;
  folders?: string[];
  onFolderPaths?: (paths: string[]) => void;
}) {
  const pluginCatalogue =
    library.source === "plugin" && Boolean(library.kind?.library.catalogueField);
  const registry = useAsync(
    (signal) => librariesApi.catalogueSources(signal, { librarySources: pluginCatalogue }),
    [JSON.stringify(sources), pluginCatalogue],
  );
  const [browsing, setBrowsing] = useState(false);
  const [draft, setDraft] = useState<string[] | null>(null);
  const [pending, setPending] = useState<string[]>([]);
  const editing = draft !== null;
  const picker = useAsync(
    (signal) =>
      editing
        ? librariesApi.catalogueSources(signal, { picker: true, librarySources: pluginCatalogue })
        : Promise.resolve(undefined),
    [editing, pluginCatalogue],
  );
  const [edited, setEdited] = useState<Record<string, Source>>({});
  const busy = false;
  const [syncing, setSyncing] = useState(false);
  const ids = sources;
  const attached =
    registry.data?.filter((source) => source.group !== "folder" && ids.includes(source.id)) ?? [];
  const failedAttached = attached.filter((source) => Boolean(source.lastError));
  // A list cut off at its "Titles per list" limit is never silent.
  const cappedAttached = attached.filter(
    (source) => !source.lastError && Boolean(catalogueCapNote(source)),
  );
  const plugin = ids.length === 1 ? attached[0] : undefined;
  const arr = ids.some((id) => id.startsWith("arr:"));
  const arrSource = attached.find((source) => source.group === "arr");
  const refreshable = arrSource || attached.some((source) => source.parameters);
  const arrRunning = arrSource?.health === "loading";
  const listPending = attached.some((source) => source.parameters && source.health === "unknown");
  useInterval(() => void registry.reload(), arrRunning || listPending ? 3000 : arr ? 15000 : null);
  const sync = async () => {
    setSyncing(true);
    try {
      await librariesApi.sync(library.id);
      await registry.reload();
      toast.success(t("Sync started in the background."));
    } catch (e) {
      toast.error(errorMessage(e));
    } finally {
      setSyncing(false);
    }
  };
  const manageHref = arrSource?.integrationId
    ? `/services/overview?arr=${encodeURIComponent(arrSource.integrationId)}`
    : plugin?.pluginId && !pluginCatalogue
      ? `/plugins/installed?plugin=${encodeURIComponent(plugin.pluginId)}&tab=setup`
      : ids.length > 0 && ids.every((id) => id === "tmdb-movies" || id === "tmdb-tv")
        ? "/services/tmdb"
        : "/services/overview";
  const manageLabel =
    plugin?.pluginId && !pluginCatalogue
      ? t("Manage {app}", { app: plugin.owner })
      : t("Manage in Integrations");
  const mediaType = String(library.mediaType ?? "movie");
  const canHaveFolders = !!onFolderPaths;
  const fixed = (id: string) =>
    library.source === "builtin" && id === (mediaType === "show" ? "tmdb-tv" : "tmdb-movies");
  const close = () => {
    setDraft(null);
    setBrowsing(false);
  };
  const save = () => {
    if (draft) {
      onFolderPaths?.(pending);
      onChange(draft.map((id) => (edited[id] ? libraryListSourceID(mediaType, edited[id]) : id)));
      setEdited({});
      setDraft(null);
    }
  };
  if (library.source === "collection")
    return <SettingsSection title={t("Titles come from")}>{children}</SettingsSection>;
  return (
    <>
      <SettingsSection title={t("Titles come from")}>
        <SettingsRow
          title={t("Catalogue sources")}
          description={
            library.source === "builtin" ? (
              attached[0] ? (
                t("Always {source}.", { source: sourceLabel(attached[0]) })
              ) : undefined
            ) : library.source === "plugin" && !pluginCatalogue ? (
              t("Comes from the {plugin} plugin.", {
                plugin: attached[0]?.owner ?? library.pluginName ?? t("Plugin"),
              })
            ) : arr ? (
              <ArrReleasePolicy
                kind={mediaType === "show" ? "sonarr" : "radarr"}
                status={
                  arrRunning
                    ? arrSource?.listed
                      ? t("Syncing… Added {count} of {total}", {
                          count: formatNumber(arrSource.itemCount ?? 0, 0),
                          total: formatNumber(arrSource.listed, 0),
                        })
                      : t("Syncing…")
                    : arrSource?.health === "ok"
                      ? arrSource.listed
                        ? t("Sync complete. Added {count} of {total}", {
                            count: formatNumber(arrSource.itemCount ?? 0, 0),
                            total: formatNumber(arrSource.listed, 0),
                          })
                        : t("Sync complete")
                      : undefined
                }
              />
            ) : undefined
          }
          control={
            <div className="flex flex-wrap items-center justify-end gap-2">
              {ids
                .filter((id) => !id.startsWith("folder:"))
                .map((id) => {
                  const source = registry.data?.find((item) => item.id === id);
                  return (
                    <Badge key={id} variant={source?.lastError ? "warning" : "secondary"}>
                      {source ? sourceLabel(source) : t("Unavailable")}
                    </Badge>
                  );
                })}
              {refreshable ? (
                <Button
                  size="sm"
                  variant="outline"
                  disabled={syncing || arrRunning}
                  onClick={() => void sync()}
                >
                  {syncing || arrRunning ? t("Syncing…") : t("Sync now")}
                </Button>
              ) : null}
              {canHaveFolders || pluginCatalogue ? (
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    setEdited({});
                    setPending(folders);
                    setDraft([...ids]);
                  }}
                >
                  {t("Change")}
                </Button>
              ) : null}
              <Link className={buttonVariants({ variant: "outline", size: "sm" })} to={manageHref}>
                {manageLabel}
              </Link>
            </div>
          }
        />
        {failedAttached.length ? (
          <div className="space-y-1 px-5 pb-4 text-sm text-danger">
            {failedAttached.map((source) => (
              <p key={source.id}>
                {sourceLabel(source)}:{" "}
                {source.id === "tvdb"
                  ? tvdbSourceError(source.lastError)
                  : source.group === "arr"
                    ? `${t("Sync failed")} — ${source.lastError === "Could not save changes" ? t("Could not save changes") : source.lastError}`
                    : source.lastError}
              </p>
            ))}
          </div>
        ) : null}
        {cappedAttached.length ? (
          <div
            className="space-y-1 px-5 pb-4 text-sm text-fg-muted"
            data-testid="catalogue-cap-notes"
          >
            {cappedAttached.map((source) => (
              <p key={source.id}>
                {sourceLabel(source)}: {catalogueCountLabel(source)}. {catalogueCapNote(source)}{" "}
                {source.pluginId ? (
                  <Link
                    className="text-primary underline-offset-2 hover:underline"
                    to={`/plugins/installed?plugin=${encodeURIComponent(source.pluginId)}&tab=setup`}
                  >
                    {t("Open {plugin}", { plugin: source.owner })}
                  </Link>
                ) : null}
              </p>
            ))}
          </div>
        ) : null}
        {canHaveFolders ? (
          <FolderSourceRows
            libraryId={library.id}
            sources={library.sources ?? []}
            onChanged={onFoldersChanged}
          />
        ) : null}
        {folders.map((path) => (
          <SettingsRow
            key={path}
            title={path}
            control={
              <Button
                size="sm"
                variant="ghost"
                onClick={() => onFolderPaths?.(folders.filter((value) => value !== path))}
              >
                {t("Remove")}
              </Button>
            }
          />
        ))}
        {children}
      </SettingsSection>
      {draft ? (
        <Drawer
          open
          onClose={close}
          title={t("Titles come from")}
          footer={
            <div className="flex justify-end gap-2">
              <Button variant="ghost" onClick={close}>
                {t("Cancel")}
              </Button>
              <Button
                disabled={
                  busy ||
                  browsing ||
                  (!draft.length && !pending.length) ||
                  draft.some((id) => edited[id] && !isSourceComplete(edited[id]))
                }
                onClick={() => void save()}
              >
                {t("Apply")}
              </Button>
            </div>
          }
        >
          {browsing ? (
            <FolderSourceBrowser
              submitLabel={t("Add folder")}
              onClose={() => setBrowsing(false)}
              onSave={async (path) => {
                if (
                  !pending.includes(path) &&
                  !registry.data?.some(
                    (source) =>
                      source.group === "folder" &&
                      draft.includes(source.id) &&
                      source.name === path,
                  )
                ) {
                  setPending([...pending, path]);
                }
              }}
            />
          ) : (
            <div className="space-y-3">
              {canHaveFolders ? (
                <Button variant="outline" onClick={() => setBrowsing(true)}>
                  <Folder size={16} /> {t("Folder on this server")}
                </Button>
              ) : null}
              {pending.map((path) => (
                <label
                  key={path}
                  className="flex cursor-pointer items-center gap-3 rounded-xl border border-border p-4"
                >
                  <Folder size={18} />
                  <Checkbox
                    checked
                    onChange={() => setPending(pending.filter((item) => item !== path))}
                  />
                  {path}
                </label>
              ))}
              {draft
                .filter((id) => id.startsWith("folder:"))
                .map((id) => (
                  <div
                    key={id}
                    className="flex items-center gap-3 rounded-xl border border-border p-4"
                  >
                    <Folder size={18} />
                    {registry.data?.find((source) => source.id === id)?.name ?? t("Folder")}
                  </div>
                ))}
              {registry.error ? (
                <ErrorPanel error={registry.error} onRetry={() => void registry.reload()} />
              ) : null}
              {(picker.data ?? registry.data)
                ?.filter((source) =>
                  pluginCatalogue
                    ? source.selectable &&
                      source.pluginId === library.pluginId &&
                      source.kindKey === library.kindKey &&
                      (source.enabled || ids.includes(source.id))
                    : source.group !== "plugin" &&
                      source.group !== "folder" &&
                      source.group !== "collection" &&
                      !source.parameters &&
                      (!library.mediaType
                        ? source.mediaTypes.some((kind) => kind === "movie" || kind === "show")
                        : source.mediaTypes.includes(mediaType)),
                )
                .map((source) => (
                  <label
                    key={source.id}
                    className="flex cursor-pointer items-center gap-3 rounded-xl border border-border p-4 hover:bg-surface-hover"
                  >
                    <SourceIcon source={source} />
                    <Checkbox
                      disabled={busy || fixed(source.id)}
                      checked={draft.includes(source.id)}
                      onChange={(e) => {
                        if (e.target.checked && source.descriptor && !edited[source.id]) {
                          setEdited({
                            ...edited,
                            [source.id]: newSourceFromDescriptor(
                              source.descriptor,
                              mediaType === "show" ? "show" : "movie",
                            ),
                          });
                        }
                        setDraft(
                          e.target.checked
                            ? [...draft, source.id]
                            : draft.filter((id) => id !== source.id),
                        );
                      }}
                    />
                    <span>
                      <span className="block font-medium">{sourceName(source)}</span>
                      <span className="block text-sm text-fg-muted">{sourceOwner(source)}</span>
                      {source.lastError ? (
                        <span className="block text-sm text-danger">
                          {source.id === "tvdb"
                            ? tvdbSourceError(source.lastError)
                            : source.lastError}
                        </span>
                      ) : null}
                    </span>
                  </label>
                ))}
              {[
                ...attached,
                ...(picker.data ?? []).filter((source) => source.descriptor && !source.parameters),
              ].map((source) => {
                const fields = edited[source.id] ?? source.parameters;
                return fields && draft.includes(source.id) ? (
                  <div key={source.id} className="space-y-2">
                    <LibraryListSourceFields
                      choice={source}
                      source={fields}
                      type={mediaType === "show" ? "show" : "movie"}
                      onChange={(next) => setEdited({ ...edited, [source.id]: next })}
                    />
                    <Button
                      variant="ghost"
                      size="sm"
                      onClick={() => setDraft(draft.filter((id) => id !== source.id))}
                    >
                      {t("Remove")}
                    </Button>
                  </div>
                ) : null;
              })}
              {registry.data
                ? draft
                    .filter(
                      (id) =>
                        !id.startsWith("folder:") &&
                        !registry.data?.some((source) => source.id === id) &&
                        !picker.data?.some((source) => source.id === id),
                    )
                    .map((id) => (
                      <label
                        key={id}
                        className="flex items-center gap-3 rounded-xl border border-border p-4"
                      >
                        <Checkbox
                          checked
                          disabled={busy}
                          onChange={() => setDraft(draft.filter((value) => value !== id))}
                        />
                        {t("Unavailable")}
                      </label>
                    ))
                : null}
            </div>
          )}
        </Drawer>
      ) : null}
    </>
  );
}
