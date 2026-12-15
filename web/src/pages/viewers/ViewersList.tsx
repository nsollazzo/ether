import { ConsoleAvatar } from "../../components/ConsoleImage";
import {
  Button,
  EmptyState,
  PagedTable,
  Popover,
  Skeleton,
  toast,
} from "@braedonsaunders/appkit-ui";
import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { Ellipsis, Filter, MonitorSmartphone, Plus, RefreshCw, Users } from "lucide-react";
import { Navigate, useNavigate } from "react-router-dom";
import { useAppOptional } from "../../app-context";
import { ErrorPanel } from "../../components/feedback";
import { DomainPage } from "../../components/layout";
import { ToolbarPicker } from "../../components/ToolbarPicker";
import { loadViewers, viewerName } from "../../components/pickers";
import { localized, t, tn } from "../../i18n";
import { api, errorMessage } from "../../lib/api";
import { ratingLevelLabel } from "../../lib/contentRatings";
import type { Viewer } from "../../lib/contract";
import {
  formatDateTime,
  formatNumber,
  isPlainObject,
  parseTime,
  relativeTime,
} from "../../lib/format";
import { useAsync } from "../../lib/hooks";
import type { EtherUser } from "../../lib/types";
import { pagedTableLabels } from "../../i18n/appkit-labels";
import { isActiveViewer, isPlexSource, KidBadge, LifecycleBadges, lifecycleOf } from "./lifecycle";
import { ViewerGroups } from "./ViewerGroups";
import { AddViewerDrawer } from "./ManageViewers";
import { ImportPlexViewersDrawer } from "./ImportPlexViewersDrawer";
import { SignInProviders, useSignInProviders } from "./sections/SignInProviders";
import { SignInLockouts } from "./sections/SignInLockouts";
import Admins from "./Administrators";
import { WatchlistAlerts } from "./sections/WatchlistDefaults";
import "../../components/paged-table-toolbar.css";
import "./people.css";

type PeopleFilter = "all" | "active" | "paused" | "plex";

const TABS = localized(
  () =>
    [
      { key: "people", label: t("People") },
      { key: "groups", label: t("Groups") },
      { key: "access", label: t("Access") },
      { key: "watchlists", label: t("Watchlists") },
      { key: "security", label: t("Security") },
      { key: "admins", label: t("Administrators") },
    ] as const,
);

type ViewersTab = (typeof TABS)[number]["key"];
const tabHref = (key: string) => (key === "people" ? "/viewers" : `/viewers/${key}`);

export default function ViewersList({ tab = "people" }: { tab?: ViewersTab }) {
  const app = useAppOptional();
  const remote = app?.dashboard?.sections?.remote;
  const canSyncPlex =
    app?.boot.plexEnabled !== false && isPlainObject(remote) && remote.claimed === true;
  const admins = app?.boot.admins;
  const signInProviders = useSignInProviders(!admins);
  const access = signInProviders.data;
  const hasAccess = !admins && Boolean(access?.plugins.length || access?.providers?.length);
  const tabs = TABS.filter((item) => {
    if (item.key === "access") return hasAccess;
    if (item.key === "groups" || item.key === "security") return !admins;
    if (item.key === "admins") {
      return !admins || admins.role.fullAccess || admins.role.permissions.includes("admins.manage");
    }
    return true;
  });
  const [adding, setAdding] = useState(false);
  const [syncing, setSyncing] = useState(false);
  const [importing, setImporting] = useState(false);
  const [version, setVersion] = useState(0);
  const syncPlex = async () => {
    setSyncing(true);
    try {
      await api.syncPlexFriends();
      setVersion((v) => v + 1);
      void app?.refreshDashboard();
      toast.success(t("Shared users synced"));
    } catch (e) {
      toast.error(errorMessage(e));
    } finally {
      setSyncing(false);
    }
  };
  if (tab === "groups") {
    return admins ? (
      <Navigate to="/viewers" replace />
    ) : (
      <ViewerGroups tabs={tabs} tabHref={tabHref} />
    );
  }
  if (
    tab === "access" &&
    (admins || (!hasAccess && !signInProviders.loading && !signInProviders.error))
  ) {
    return <Navigate to="/viewers" replace />;
  }
  return (
    <DomainPage
      title={t("Viewers")}
      base="/viewers"
      tabs={tabs}
      active={tab === "access" && !hasAccess ? "people" : tab}
      tabHref={tabHref}
    >
      {tab === "people" && (
        <>
          <People
            key={version}
            canSyncPlex={canSyncPlex}
            syncing={syncing}
            onSync={() => void syncPlex()}
            onImport={() => setImporting(true)}
            onAdd={() => setAdding(true)}
          />
          <AddViewerDrawer
            open={adding}
            onClose={() => setAdding(false)}
            onCreated={() => setVersion((v) => v + 1)}
            onOpenPlexImport={() => {
              setAdding(false);
              setImporting(true);
            }}
          />
          <ImportPlexViewersDrawer
            open={importing}
            onClose={() => setImporting(false)}
            onImported={() => setVersion((v) => v + 1)}
          />
        </>
      )}
      {tab === "access" && <SignInProviders settings={signInProviders} />}
      {tab === "watchlists" && <WatchlistAlerts />}
      {tab === "security" && <SignInLockouts />}
      {tab === "admins" && <Admins />}
    </DomainPage>
  );
}

/** A short "what's limited" line from the viewer's user record. */
function limitsSummary(u: EtherUser | undefined): string {
  if (!u) return "—";
  const parts: string[] = [];
  if (u.streamLimit > 0) parts.push(tn(u.streamLimit, "{count} stream", "{count} streams"));
  if (u.maxContentRating && !u.isOwner)
    parts.push(
      t("Up to {rating}", {
        rating: ratingLevelLabel(u.maxContentRating).split(" · ").join("/"),
      }),
    );
  if (!u.maxContentRating && !u.isOwner) parts.push(t("No content rating limit"));
  return parts.length ? parts.join(" · ") : "—";
}

function ViewerFieldLabel({ children }: { children: ReactNode }) {
  return (
    <span className="people-field-label text-[11px] font-medium text-fg-subtle">{children}</span>
  );
}

function People({
  canSyncPlex,
  syncing,
  onSync,
  onImport,
  onAdd,
}: {
  canSyncPlex: boolean;
  syncing: boolean;
  onSync: () => void;
  onImport: () => void;
  onAdd: () => void;
}) {
  const navigate = useNavigate();
  const plexConnected = useAppOptional()?.boot.plexEnabled !== false;
  const [status, setStatus] = useState<PeopleFilter>("active");
  const [moreOpen, setMoreOpen] = useState(false);
  const [compact, setCompact] = useState(false);
  const tableRef = useRef<HTMLDivElement>(null);
  const expandedActionsRef = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const table = tableRef.current;
    const expandedActions = expandedActionsRef.current;
    if (!table || !expandedActions) return;
    const measure = () => {
      const width = table.clientWidth;
      if (!width) return;
      const gap = parseFloat(getComputedStyle(table).columnGap);
      const searchMin = 12 * parseFloat(getComputedStyle(document.documentElement).fontSize);
      setCompact(expandedActions.getBoundingClientRect().width + gap + searchMin > width);
    };
    measure();
    const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(measure);
    observer?.observe(table);
    observer?.observe(expandedActions);
    return () => observer?.disconnect();
  }, []);
  const state = useAsync(() => loadViewers(true), []);
  // Limits come from the user records; the list still works without them.
  const users = useAsync(() => api.users().catch(() => [] as EtherUser[]), []);
  const byId = new Map((users.data ?? []).map((u) => [u.id, u]));
  const viewers = state.data ?? [];
  const isPaused = (v: Viewer) => lifecycleOf(v).paused;
  const fromPlex = (v: Viewer) => isPlexSource(lifecycleOf(v).source);
  const filtered = viewers.filter((v) =>
    status === "all"
      ? true
      : status === "active"
        ? isActiveViewer(v)
        : status === "paused"
          ? isPaused(v)
          : fromPlex(v),
  );
  const filters: { value: PeopleFilter; label: string }[] = [
    {
      value: "active",
      label: t("Active ({count})", { count: viewers.filter(isActiveViewer).length }),
    },
    { value: "all", label: t("All ({count})", { count: viewers.length }) },
    { value: "paused", label: t("Paused ({count})", { count: viewers.filter(isPaused).length }) },
    ...(plexConnected
      ? [
          {
            value: "plex" as PeopleFilter,
            label: t("From Plex ({count})", { count: viewers.filter(fromPlex).length }),
          },
        ]
      : []),
  ];
  const plexActions = [
    ...(canSyncPlex
      ? [
          {
            key: "sync",
            label: syncing ? t("Syncing…") : t("Sync shared users"),
            icon: <RefreshCw size={14} />,
            disabled: syncing,
            run: onSync,
          },
        ]
      : []),
    {
      key: "import",
      label: t("Import from Plex"),
      icon: <MonitorSmartphone size={14} />,
      disabled: false,
      run: onImport,
    },
  ];
  return (
    <div ref={tableRef} className="people-table grid items-center gap-3">
      <div className="people-actions">
        <div className={compact ? "people-measure-actions" : undefined} inert={compact}>
          <div ref={expandedActionsRef} className="flex w-max items-center gap-3">
            <div
              role="group"
              aria-label={t("Viewer status")}
              className="flex gap-1.5 whitespace-nowrap"
            >
              {filters.map((f) => (
                <button
                  key={f.value}
                  type="button"
                  aria-pressed={status === f.value}
                  onClick={() => setStatus(f.value)}
                  className={
                    status === f.value
                      ? "rounded-full border border-primary/40 bg-primary-subtle px-3 py-1 text-sm font-medium text-primary"
                      : "rounded-full border border-border bg-surface px-3 py-1 text-sm font-medium text-fg-muted hover:border-border-strong hover:text-fg"
                  }
                >
                  {f.label}
                </button>
              ))}
            </div>
            <div className="flex items-center gap-2">
              {plexActions.map((action) => (
                <Button
                  key={action.key}
                  variant="outline"
                  size="sm"
                  disabled={action.disabled}
                  onClick={action.run}
                >
                  {action.icon} {action.label}
                </Button>
              ))}
              <Button size="sm" onClick={onAdd}>
                <Plus size={14} aria-hidden /> {t("Add viewer")}
              </Button>
            </div>
          </div>
        </div>
        {compact && (
          <div className="flex items-center gap-1.5">
            <ToolbarPicker
              ariaLabel={t("Viewer status")}
              value={status}
              options={filters}
              onChange={setStatus}
              trigger={
                <span className="relative">
                  <Filter size={14} aria-hidden />
                  {status !== "active" && (
                    <span
                      aria-hidden
                      className="absolute -right-1 -top-1 size-2 rounded-full bg-primary"
                    />
                  )}
                </span>
              }
              iconOnly
              className={
                status === "active"
                  ? "px-2"
                  : "border-primary/40 bg-primary-subtle px-2 text-primary"
              }
            />
            <Button
              size="icon"
              className="size-8"
              onClick={onAdd}
              aria-label={t("Add viewer")}
              title={t("Add viewer")}
            >
              <Plus size={14} aria-hidden />
            </Button>
            <Popover
              open={moreOpen}
              onOpenChange={setMoreOpen}
              align="end"
              className="w-max max-w-[calc(100vw-1rem)] p-1"
              trigger={
                <Button
                  variant="outline"
                  size="icon"
                  className="size-8"
                  aria-label={t("More actions")}
                  aria-expanded={moreOpen}
                  onClick={() => setMoreOpen((open) => !open)}
                >
                  <Ellipsis size={16} aria-hidden />
                </Button>
              }
            >
              <div className="grid">
                {plexActions.map((action) => (
                  <Button
                    key={action.key}
                    variant="ghost"
                    size="sm"
                    className="justify-start"
                    disabled={action.disabled}
                    onClick={() => {
                      setMoreOpen(false);
                      action.run();
                    }}
                  >
                    {action.icon} {action.label}
                  </Button>
                ))}
              </div>
            </Popover>
          </div>
        )}
      </div>
      {state.error ? (
        <div className="col-span-full">
          <ErrorPanel error={state.error} onRetry={() => void state.reload()} />
        </div>
      ) : !state.data ? (
        <div className="col-span-full space-y-2" role="status" aria-label={t("Loading viewers")}>
          {Array.from({ length: 4 }, (_, i) => (
            <Skeleton key={i} className="h-14 w-full rounded-lg" />
          ))}
        </div>
      ) : (
        <div className="paged-table-results">
          <PagedTable<Viewer>
            rows={filtered}
            rowKey={(v) => String(v.id)}
            searchable
            pageSize={15}
            onRowClick={(v) => navigate(`/viewers/${v.id}`)}
            defaultSort={{ key: "name", dir: "asc" }}
            empty={
              <EmptyState
                icon={<Users />}
                title={viewers.length ? t("No viewers match this filter") : t("No viewers yet")}
              />
            }
            labels={pagedTableLabels({
              searchLabel: t("Search viewers"),
              searchPlaceholder: compact ? t("Search…") : t("Search viewers…"),
            })}
            columns={[
              {
                key: "name",
                header: t("Viewer"),
                search: (v) => `${v.title} ${v.username}`,
                // The owner ("You") always leads the default name sort.
                sortValue: (v) => `${v.isOwner ? "0" : "1"}${viewerName(v).toLowerCase()}`,
                cell: (v) => (
                  <span className="flex items-center gap-3">
                    <ConsoleAvatar src={v.thumb} name={viewerName(v)} size={34} />
                    <span className="min-w-0">
                      <span className="flex flex-wrap items-center gap-1.5 font-medium text-fg">
                        {v.isOwner ? t("You") : viewerName(v)} {v.kidProfile && <KidBadge />}
                        <LifecycleBadges viewer={v} plexConnected={plexConnected} />
                      </span>
                      <span className="block text-xs text-fg-muted">
                        {v.isOwner ? `${viewerName(v)} · ${v.username}` : v.username}
                      </span>
                    </span>
                  </span>
                ),
              },
              {
                key: "active",
                header: t("Last active"),
                sortValue: (v) => parseTime(v.lastActive) ?? null,
                cell: (v) => (
                  <span title={formatDateTime(v.lastActive)} className="text-fg-muted">
                    <ViewerFieldLabel>{t("Last active")}</ViewerFieldLabel>
                    {relativeTime(v.lastActive)}
                  </span>
                ),
              },
              {
                key: "plays",
                header: t("Plays · 30d"),
                align: "right",
                sortValue: (v) => v.plays30d,
                cell: (v) => (
                  <span className="tabular-nums">
                    <ViewerFieldLabel>{t("Plays · 30d")}</ViewerFieldLabel>
                    {formatNumber(v.plays30d, 0)}
                  </span>
                ),
              },
              {
                key: "hours",
                header: t("Hours · 30d"),
                align: "right",
                sortValue: (v) => v.hoursWatched30d,
                cell: (v) => (
                  <span className="tabular-nums">
                    <ViewerFieldLabel>{t("Hours · 30d")}</ViewerFieldLabel>
                    {formatNumber(v.hoursWatched30d, 1)}
                  </span>
                ),
              },
              {
                key: "limits",
                header: t("Viewing limits"),
                cell: (v) => (
                  <span className="text-fg-muted">
                    <ViewerFieldLabel>{t("Viewing limits")}</ViewerFieldLabel>
                    {users.data ? limitsSummary(byId.get(v.id)) : ""}
                  </span>
                ),
              },
            ]}
          />
        </div>
      )}
    </div>
  );
}
