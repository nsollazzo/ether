import { ConsoleImage } from "../../components/ConsoleImage";
import {
  ConnectionField,
  ConnectionQR,
  PairingCodeField,
  PairingRequests,
  useConnectApps,
} from "../../components/AdapterPairing";
import { Drawer } from "../../components/Drawer";
import { useState } from "react";
import { Button, buttonVariants } from "@braedonsaunders/appkit-ui";
import {
  PlexMark,
  JellyfinMark,
  EmbyMark,
  SiloMark,
  householdIcon,
  protocolMark,
} from "../../components/integration-brands";
import { StremioMark } from "../sources/marks";
import { t } from "../../i18n";

type Connection = {
  surface: string;
  url: string;
  username?: string;
  password?: string;
  token?: string;
  qr: string;
};
const names: Record<string, string> = {
  plex: "Plex",
  jellyfin: "Jellyfin",
  emby: "Emby",
  silo: "Silo",
  stremio: "Stremio",
  webdav: "WebDAV",
  m3u: "M3U",
  xtream: "Xtream",
};

function isSafeLogo(logo?: string): logo is string {
  return typeof logo === "string" && /^(https?:|data:image\/|\/)/.test(logo);
}

export function ConnectApps(props: { base: string; token: string; manageLogins?: boolean }) {
  // A secret belongs to one viewer, even if a mint finishes after navigation.
  return <ConnectAppsSession key={`${props.base}\u0000${props.token}`} {...props} />;
}

function ConnectAppsSession({
  base,
  token,
  manageLogins = false,
}: {
  base: string;
  token: string;
  manageLogins?: boolean;
}) {
  const { apps, adapters, error: loadError, refreshApps } = useConnectApps(base, token);
  const [connection, setConnection] = useState<Connection>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  function appName(id: string): string {
    if (id === "xtream") return t("IPTV apps (Xtream)");
    if (names[id]) return names[id];
    const adapterName = adapters[id]?.name?.trim();
    if (adapterName) return adapterName;
    if (id.startsWith("plugin:")) return id.split(":").at(-1) || id;
    return id;
  }
  async function create(surface: string) {
    setConnection(undefined);
    setError("");
    setBusy(true);
    try {
      const response = await fetch(`/ether/api${base}/apps/${encodeURIComponent(surface)}`, {
        method: "POST",
        headers: { Authorization: `Bearer ${token}`, "X-Ether-Request": "1" },
      });
      if (!response.ok) {
        const body = (await response.json().catch(() => ({}))) as {
          error?: { code?: string; message?: string };
        };
        if (body.error?.code === "stremio_https_required") {
          setError(
            t(
              "Stremio needs HTTPS. Ask the server owner to give this server a secure (HTTPS) address, then try again.",
            ),
          );
          return;
        }
        if (body.error?.code === "address_unavailable") {
          setError(
            t(
              "Server address unavailable. Ask the server owner to set a reachable server address, then try again.",
            ),
          );
          return;
        }
        throw new Error();
      }
      setConnection((await response.json()) as Connection);
    } catch {
      setError(t("The request could not be completed. Try again."));
    } finally {
      setBusy(false);
    }
  }
  const visibleApps = apps.filter(
    (id) =>
      Boolean(names[id] || adapters[id] || id.startsWith("plugin:")) &&
      !(manageLogins && (id === "xtream" || adapters[id]?.auth === "query_credentials")),
  );
  if (!visibleApps.length && !error && !loadError) return null;
  return (
    <section className="space-y-3">
      <div className="space-y-1">
        <h2 className="text-lg font-semibold">{t("Connect apps")}</h2>
      </div>
      <ul className="divide-y divide-border overflow-hidden rounded-xl border border-border bg-surface">
        {visibleApps.map((id) => (
          <li
            key={id}
            className="flex min-w-0 flex-wrap items-center justify-between gap-3 px-4 py-3"
          >
            <div className="flex min-w-0 items-center gap-3 font-semibold">
              {id === "plex" ? (
                <PlexMark />
              ) : id === "jellyfin" ? (
                <JellyfinMark />
              ) : id === "emby" ? (
                <EmbyMark />
              ) : id === "silo" ? (
                <SiloMark />
              ) : id === "stremio" ? (
                <StremioMark />
              ) : isSafeLogo(adapters[id]?.logo) ? (
                <ConsoleImage
                  src={adapters[id]?.logo}
                  alt=""
                  aria-hidden
                  className="block size-7 rounded-md object-contain"
                />
              ) : (
                (protocolMark(adapters[id]?.protocolHint) ?? householdIcon(id))
              )}
              <div className="min-w-0">
                <div className="truncate">{appName(id)}</div>
              </div>
            </div>
            {id === "plex" ? (
              <a
                className={buttonVariants({ variant: "default", size: "sm" })}
                href="https://app.plex.tv"
                target="_blank"
                rel="noreferrer"
              >
                {t("Open Plex")}
              </a>
            ) : (
              <Button
                className="max-w-full whitespace-normal"
                size="sm"
                disabled={busy}
                onClick={() => void create(id)}
              >
                {t("Create connection")}
              </Button>
            )}
            <PairingRequests
              base={base}
              surface={id}
              token={token}
              pending={adapters[id]?.pending}
              refreshApps={refreshApps}
              disabled={busy}
            />
          </li>
        ))}
      </ul>
      <Drawer
        open={!!connection}
        onClose={() => setConnection(undefined)}
        title={t("Connection created")}
        description={connection ? appName(connection.surface) : undefined}
        size="lg"
        footer={<Button onClick={() => setConnection(undefined)}>{t("Done")}</Button>}
      >
        {connection && (
          <div className="min-w-0 space-y-5">
            <p className="text-sm text-fg-muted">{t("This secret is shown only once.")}</p>
            <ConnectionField label={t("Server URL")} value={connection.url} />
            {connection.username && (
              <ConnectionField label={t("Username")} value={connection.username} />
            )}
            {connection.password && (
              <ConnectionField label={t("Password")} value={connection.password} />
            )}
            {connection.token && <ConnectionField label={t("Token")} value={connection.token} />}
            {adapters[connection.surface]?.pairing && (
              <PairingCodeField
                key={connection.surface}
                base={base}
                surface={connection.surface}
                token={token}
              />
            )}
            {connection.qr && <ConnectionQR key={connection.qr} src={connection.qr} />}
            {connection.surface === "stremio" && (
              <a
                className={buttonVariants({ variant: "outline" })}
                href={connection.url.replace(/^https?:\/\//, "stremio://")}
              >
                {t("Open in Stremio")}
              </a>
            )}
          </div>
        )}
      </Drawer>
      {(error || loadError) && <p role="alert">{error || loadError}</p>}
    </section>
  );
}
