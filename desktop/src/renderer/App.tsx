import { useCallback, useEffect, useRef, useState } from "react";

import { TrafficScreen, type TrafficFocus } from "./screens/TrafficScreen.tsx";
import { VercelScreen } from "./screens/VercelScreen.tsx";
import { DatabasesScreen } from "./screens/DatabasesScreen.tsx";
import { bridge, type Profile } from "./bridge.ts";
import { ConsolePanel } from "./components/console/ConsolePanel.tsx";
import { Rail, type FleetView } from "./components/Rail.tsx";
import { SearchDialog } from "./components/SearchDialog.tsx";
import { ServerDialog, type ServerDraft } from "./components/ServerDialog.tsx";
import { ServerPage, type ServerView } from "./components/ServerPage.tsx";
import { Tabs } from "./components/Tabs.tsx";
import { TopBar } from "./components/TopBar.tsx";
import { useAppearance } from "./appearance/AppearanceProvider.tsx";
import { useT } from "./i18n/I18nProvider.tsx";
import { ConsoleCommandContext } from "./hooks/useConsoleCommand.ts";
import { useConsole } from "./hooks/useConsole.ts";
import { afterRemoval } from "./lib/app-jobs.ts";
import { action as consoleAction } from "./lib/consoleKeys.ts";
import { bump, isLoginLine, isConnectionLine, isSecurityLine, isSessionLine, isSignInLine, prepareLine, nextTarget, setRunning, type ConsoleTarget } from "./lib/consoleTarget.ts";
import { useApplications } from "./hooks/useApplications.ts";
import { useFleet } from "./hooks/useFleet.ts";
import { useFleetFollow } from "./hooks/useFleetFollow.ts";
import { InventoryContext } from "./hooks/useInventory.ts";
import { usePlatforms } from "./hooks/usePlatforms.ts";
import { useServer } from "./hooks/useServer.ts";
import { errorText, serverListError } from "./lib/errors.ts";
import { alarmCount, classifyFailure } from "./lib/fleet.ts";
import { healthOf, healthReason } from "./lib/health.ts";
import { createProfileStore } from "./lib/profile-store.ts";
import type { Destination } from "./lib/overview.ts";
import { PLATFORM_KEYS, isPlatform, type Platform } from "./lib/providers.ts";
import { searchItems, type SearchTarget, type SettingsSection } from "./lib/search.ts";
import type { VersionPayload } from "./lib/types.ts";
import { AgentsScreen } from "./screens/AgentsScreen.tsx";
import { AlarmsScreen } from "./screens/AlarmsScreen.tsx";
import { AppsScreen } from "./screens/AppsScreen.tsx";
import { AuditScreen } from "./screens/AuditScreen.tsx";
import { BackupsScreen } from "./screens/BackupsScreen.tsx";
import { GitHubScreen } from "./screens/GitHubScreen.tsx";
import { ApplicationsScreen } from "./screens/ApplicationsScreen.tsx";
import { DeploymentsScreen } from "./screens/DeploymentsScreen.tsx";
import { DomainsScreen } from "./screens/DomainsScreen.tsx";
import { FleetBackupsScreen } from "./screens/FleetBackupsScreen.tsx";
import { FleetAlarms, FleetAudit } from "./screens/FleetLists.tsx";
import { HelpScreen } from "./screens/HelpScreen.tsx";
import { IntegrationsScreen } from "./screens/IntegrationsScreen.tsx";
import { OverviewScreen } from "./screens/OverviewScreen.tsx";
import { RailwayScreen } from "./screens/RailwayScreen.tsx";
import { SecurityScreen } from "./screens/SecurityScreen.tsx";
import { ServersScreen } from "./screens/ServersScreen.tsx";
import { SettingsScreen } from "./screens/SettingsScreen.tsx";
import { StoreScreen } from "./screens/StoreScreen.tsx";
import { StatusScreen } from "./screens/StatusScreen.tsx";
import { useToast } from "./toast/ToastProvider.tsx";

type Dialog = { kind: "add" } | { kind: "edit"; profile: Profile } | null;

export function App() {
  const t = useT();
  const toast = useToast();
  const { appearance, update: updateAppearance } = useAppearance();
  const server = useServer();
  const [view, setView] = useState<FleetView>("overview");
  const [serverView, setServerView] = useState<ServerView>("status");
  const [tabs, setTabs] = useState<readonly string[]>([]);
  const [active, setActive] = useState<string | null>(null);
  /** Sunucunun Applications sayfasından istenen: bir uygulamanın ayarı ya da (app yoksa) yeni uygulama. */
  const [appRequest, setAppRequest] = useState<{ target: string; app?: string } | null>(null);
  /** Her istekte artar; o sayfa zaten açıksa da baştan açılır. */
  const [appPick, setAppPick] = useState(0);
  const [dialog, setDialog] = useState<Dialog>(null);
  const [dialogPending, setDialogPending] = useState(false);
  const [dialogError, setDialogError] = useState<string | null>(null);
  const [profiles, setProfiles] = useState<Profile[]>([]);
  // Ortak liste (servers.json, K-162): tek değişiklik gönderilir, sırada uygulanır (lib/profile-store.ts).
  const [store] = useState(() =>
    createProfileStore({
      load: () => bridge.listServers(),
      add: (profile) => bridge.addServer(profile),
      update: (target, change) => bridge.updateServer(target, change),
      remove: (target) => bridge.removeServer(target),
      onChange: setProfiles,
    }),
  );
  const [version, setVersion] = useState<VersionPayload | null>(null);
  const { cards, refresh: refreshCards } = useFleet(profiles, active === null);
  // Filo yoklaması etkin sunucunun düştüğünü görürse rozet "Healthy" kalmasın (R6).
  useFleetFollow(cards, server.state.target, server.refresh);
  // Odakta yeniden okuma düşerse aynı hata her pencere geçişinde yinelenmesin.
  const reloadFailed = useRef(false);

  useEffect(() => {
    store.load().catch((err: unknown) => toast("toast.profiles_failed", { error: errorText(err) }));
    bridge.serversImportStatus().then(
      (status) => {
        if (status?.result === "failed") toast("servers.import_failed");
        else if (status?.skipped.length) toast("servers.import_skipped", { targets: status.skipped.join(", ") });
      },
      (err: unknown) => toast("toast.profiles_failed", { error: errorText(err) }),
    );
    bridge.version().then(setVersion, (err: unknown) => toast("toast.sidecar_failed", { error: errorText(err) }));
  }, [toast, store]);

  // CLI'da eklenen ya da silinen sunucu pencereye dönünce görünür.
  useEffect(() => {
    const onFocus = () => {
      store.reload().then(
        () => (reloadFailed.current = false),
        (err: unknown) => {
          if (!reloadFailed.current) toast("toast.profiles_failed", { error: errorText(err) });
          reloadFailed.current = true;
        },
      );
    };
    window.addEventListener("focus", onFocus);
    return () => window.removeEventListener("focus", onFocus);
  }, [toast, store]);

  const openServer = useCallback(
    async (target: string, next?: ServerView) => {
      // Sayfaya varmadan vazgeçilen istek, sonraki açılışta ortaya çıkmaz. Açık
      // sekmeye yeniden basmak vazgeçmek değildir.
      if (active !== target || next) setAppRequest(null);
      setTabs((list) => (list.includes(target) ? list : [...list, target]));
      if (next) setServerView(next);
      if (active === target) return;
      setActive(target);
      // Her açılışta baştan okunur: eski değerler "Sağlıklı" diye kalmasın.
      // Bağlanamazsa sebep bildirimde; sekme kapanır, kart zaten durumu gösterir.
      if ((await server.connect(target)) === "failed") {
        setTabs((list) => list.filter((x) => x !== target));
        setActive((current) => (current === target ? null : current));
        setAppRequest((current) => (current?.target === target ? null : current));
      }
    },
    [active, server],
  );

  const appsStarted = useCallback(() => setAppRequest(null), []);

  const closeTab = useCallback((target: string) => {
    setTabs((list) => list.filter((x) => x !== target));
    setActive((current) => (current === target ? null : current));
  }, []);

  const [settingsSection, setSettingsSection] = useState<SettingsSection>("appearance");
  const navigate = useCallback((next: FleetView) => {
    setView(next);
    setSettingsSection("appearance");
    setActive(null);
    setAppRequest(null);
  }, []);

  const showServerPage = (next: ServerView) => {
    if (next !== "apps") setAppRequest(null);
    setServerView(next);
  };

  const requestApp = useCallback(
    (target: string, app?: string) => {
      void openServer(target, "apps");
      setAppRequest({ target, app });
      setAppPick((n) => n + 1);
    },
    [openServer],
  );
  const newApp = useCallback((target: string) => requestApp(target), [requestApp]);

  const removeProfile = useCallback(
    async (target: string) => {
      try {
        await store.remove(target);
        closeTab(target);
      } catch (err) {
        toast("toast.save_failed", { error: serverListError(t, err) });
      }
    },
    [store, closeTab, toast, t],
  );

  const openDialog = (next: Dialog) => {
    setDialogError(null);
    setDialog(next);
  };

  const submitDialog = useCallback(
    async (draft: ServerDraft) => {
      setDialogPending(true);
      setDialogError(null);
      try {
        if (dialog?.kind === "edit") {
          await store.update(draft.target, { name: draft.name, provider: draft.provider });
          setDialog(null);
          return;
        }
        const profile: Profile = { name: draft.name, target: draft.target, ...(draft.provider ? { provider: draft.provider } : {}) };
        // Önce denenir: ulaşılamayan hedef kaydedilmez, sebep kutunun içinde görünür.
        try {
          await bridge.status(draft.target);
        } catch (err) {
          const message = errorText(err);
          if (classifyFailure(message) !== "totp") {
            setDialogError(message);
            return;
          }
          // Sunucu yerinde, giriş bekliyor: kart "TOTP girişi gerekli" der.
          await store.add(profile);
          setDialog(null);
          return;
        }
        await store.add(profile);
        setDialog(null);
        void openServer(draft.target);
      } catch (err) {
        setDialogError(serverListError(t, err));
      } finally {
        setDialogPending(false);
      }
    },
    [dialog, store, openServer, t],
  );

  // Konsol: oturum App icinde yasar; panel kapansa ya da ekran degisse de calisma surer.
  // Sunucusu GUI baglantisindan bagimsizdir (lib/consoleTarget.ts): oturumu dusmus
  // sunucuda GUI baglanamasa da `use` + `login` konsoldan calisir.
  const profileByName = useCallback((name: string) => profiles.find((p) => p.name === name), [profiles]);
  const [target, setTarget] = useState<ConsoleTarget>({ server: "", pending: null, running: false });
  const { installed, check: checkPlatforms } = usePlatforms();
  /** Başka bir sayfadan seçilen uygulama; Applications o satırla açılır. */
  const [focusApp, setFocusApp] = useState<{ key: string; pick: number } | null>(null);
  const [focusTraffic, setFocusTraffic] = useState<(TrafficFocus & { pick: number }) | null>(null);
  const [platformTabs, setPlatformTabs] = useState<Platform[]>([]);
  const openPlatform = (platform: Platform) => {
    setDialog(null);
    setPlatformTabs((list) => (list.includes(platform) ? list : [...list, platform]));
    navigate(platform);
  };
  const closePlatform = (platform: Platform) => {
    setPlatformTabs((list) => list.filter((p) => p !== platform));
    if (active === null && view === platform) navigate("servers");
  };
  // Hazırlanan bir komut konsolda bitince o sunucununki artar: verisi yeniden okunur.
  const [consoleRevisions, setConsoleRevisions] = useState<Record<string, number>>({});
  const [signInRevisions, setSignInRevisions] = useState<Record<string, number>>({});
  const [sessionRevisions, setSessionRevisions] = useState<Record<string, number>>({});
  const [gitHubRevision, setGitHubRevision] = useState(0);
  // Ayrı sayaç: uygulama sayfasındaki yarım form başka bir komut bitince silinmesin.
  const [followUp, setFollowUp] = useState<{ name: string; line: string } | null>(null);
  const [deletedRevisions, setDeletedRevisions] = useState<Record<string, number>>({});
  const activeName = profiles.find((p) => p.target === active)?.name ?? null;
  useEffect(() => {
    setTarget((c) => nextTarget(c, { kind: "gui", server: activeName }));
  }, [activeName]);
  const consoleApi = useConsole({
    server: target.server,
    target: profileByName(target.server)?.target ?? "",
    onUse: (name) => {
      setTarget((c) => nextTarget(c, { kind: "use", server: name }));
      const profile = profileByName(name);
      // Baglanamasa da konsolun sunucusu degismis kalir.
      if (profile) void openServer(profile.target);
    },
    secretNote: t("console.secret_shown"),
    answerNote: t("console.answer_invalid"),
    onFinish: (line, name, exit, prepared) => {
      if (prepared) setConsoleRevisions((all) => bump(all, name));
      if (isSignInLine(line)) setSignInRevisions((all) => bump(all, name));
      if (isSessionLine(line)) setSessionRevisions((all) => bump(all, name));
      if (isConnectionLine(line) || isSessionLine(line)) setGitHubRevision((n) => n + 1);
      if (isSecurityLine(line)) refreshCards();
      if (prepared && exit === 0 && line.startsWith("app delete ")) {
        setDeletedRevisions((all) => bump(all, name));
        const next = afterRemoval(line);
        if (next) setFollowUp({ name, line: next });
      }
      // Oturum alindi: GUI o sunucuyu yeniden acmayi dener.
      if (exit !== 0 || !isLoginLine(line)) return;
      const profile = profileByName(name);
      if (profile) void openServer(profile.target);
    },
  });
  const { busy: consoleBusy, setPanelOpen } = consoleApi;
  useEffect(() => {
    setTarget((c) => setRunning(c, consoleBusy));
  }, [consoleBusy]);
  const consoleShown = appearance.consoleOpen;
  const toggleConsole = useCallback(() => {
    updateAppearance({ consoleOpen: !appearance.consoleOpen });
  }, [updateAppearance, appearance.consoleOpen]);

  // Gizli kart yalniz panel gorunurken yasar; kapaninca silinir.
  useEffect(() => {
    setPanelOpen(consoleShown);
  }, [consoleShown, setPanelOpen]);

  // Ctrl+` paneli acar ve kapatir (her ekranda).
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const act = consoleAction({ key: e.key, code: e.code, ctrlKey: e.ctrlKey, shiftKey: e.shiftKey, altKey: e.altKey, metaKey: e.metaKey, running: false });
      if (act !== "toggle") return;
      e.preventDefault();
      toggleConsole();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [toggleConsole]);

  const [searching, setSearching] = useState(false);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!e.ctrlKey || e.shiftKey || e.altKey || e.metaKey || e.key.toLowerCase() !== "k") return;
      e.preventDefault();
      // Açık bir onay ya da form kutusunun üstüne arama açılmaz.
      setSearching((on) => !on && document.querySelector("dialog[open]") === null);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const healthStale = server.state.stale || server.state.verifyStale;
  const health = healthOf(server.state.status, server.state.verify, healthStale);
  const reason = healthReason(server.state.status, server.state.verify, healthStale);
  const currentProfile = profiles.find((p) => p.target === active) ?? null;
  const editServer = (target: string) => {
    const profile = profiles.find((p) => p.target === target);
    if (profile) openDialog({ kind: "edit", profile });
  };
  const [promptFocus, setPromptFocus] = useState(0);
  const prepare = (name: string, line: string, database = true) => {
    const draft = prepareLine(name, line, consoleApi);
    if (!consoleShown) updateAppearance({ consoleOpen: true });
    if (!draft) {
      toast(consoleApi.busy || consoleApi.held || consoleApi.awaitingInput ? "db.busy" : "db.draft");
      return;
    }
    setTarget((c) => nextTarget(c, { kind: "use", server: draft.server }));
    consoleApi.prepare({ ...draft, target: profileByName(name)?.target ?? "", database });
    setPromptFocus((n) => n + 1);
  };
  // Bütün verisiyle kaldırma: dosyaları silen komut, konsol boşalınca yazılır.
  useEffect(() => {
    if (!followUp || consoleBusy) return;
    setFollowUp(null);
    prepare(followUp.name, followUp.line);
  }, [followUp, consoleBusy]);
  const toConsole = useRef((_: string) => {});
  toConsole.current = (line) => {
    if (activeName) prepare(activeName, line);
  };
  const [runInConsole] = useState(() => (line: string) => toConsole.current(line));
  const onLogin = (name: string) => prepare(name, "login", false);
  const fleetActions = { onLogin, onOpen: (target: string) => void openServer(target), onNewApp: newApp, onEdit: editServer, onAdd: () => openDialog({ kind: "add" }) };
  const listProps = { profiles, cards, onLogin, onServers: () => navigate("servers"), onOpen: (target: string, next?: ServerView) => void openServer(target, next) };
  const clientVersion = version?.version ?? null;
  const installedPlatforms = PLATFORM_KEYS.filter((p) => installed[p]);
  const consoleRevision = Object.values(consoleRevisions).reduce((a, b) => a + b, 0);
  const shownView = active === null ? view : null;
  const inventory = useApplications({ profiles, cards, installed, revision: consoleRevision, view: shownView, watchSites: shownView === "overview" || shownView === "apps" || shownView === "domains" });
  const databases = [...inventory.servers.values()].reduce((sum, s) => sum + s.links.length, 0);
  // Her seçim yeni bir sayı alır: sayfa açıkken başka sunucudaki aynı adlı uygulama da seçilir.
  const openApp = (key: string) => { setFocusApp((last) => ({ key, pick: (last?.pick ?? 0) + 1 })); navigate("apps"); };
  const openTraffic = (target: string, app: string) => { setFocusTraffic((last) => ({ target, app, pick: (last?.pick ?? 0) + 1 })); navigate("traffic"); };
  const go = (to: Destination) => (to.to === "app" ? openApp(to.key) : to.to === "login" ? onLogin(to.name) : void openServer(to.target, to.view));
  const openFound = (found: SearchTarget) => {
    setSearching(false);
    switch (found.to) {
      case "app": return openApp(found.key);
      case "server": return void openServer(found.target, found.view);
      case "new_app": return newApp(found.target);
      case "view": return navigate(found.view);
      case "platform": return openPlatform(found.platform);
      case "settings": navigate("settings"); return setSettingsSection(found.section);
      case "add_server": return openDialog({ kind: "add" });
      case "console": return toggleConsole();
      case "theme": return updateAppearance({ theme: appearance.theme === "dark" ? "light" : "dark" });
    }
  };
  const activeCard = cards.find((c) => c.profile.target === active) ?? null;
  const ready = active !== null && server.state.target === active && server.state.status !== null;

  return (
    <InventoryContext.Provider value={inventory}>
    <div className="app" data-testid="app">
      <div className="shell">
        <Rail view={shownView} serverOpen={active !== null} counts={{ apps: inventory.loading && inventory.rows.length === 0 ? null : inventory.rows.length, databases, domains: inventory.rows.filter((row) => row.domain).length, servers: profiles.length, alarms: alarmCount(cards) }} version={version} onNavigate={navigate} onSearch={() => setSearching(true)} />
        <div className="main">
          <TopBar profiles={profiles} tabs={tabs} consoleOpen={consoleShown} onOpenServer={fleetActions.onOpen} onConsole={toggleConsole}>
            <Tabs tabs={tabs} active={active} profiles={profiles} cards={cards} onSelect={(target) => void openServer(target)} onClose={closeTab} platforms={platformTabs} activePlatform={active === null && isPlatform(view) ? view : null} onPlatform={openPlatform} onClosePlatform={closePlatform} />
          </TopBar>
          {active === null ? (
            <main className="stage">
              {view === "overview" ? (
                <OverviewScreen profiles={profiles} cards={cards} clientVersion={clientVersion} {...fleetActions} platforms={installedPlatforms} onPlatform={openPlatform} onNavigate={navigate} onGo={go} onApp={openApp} />
              ) : view === "deployments" ? (
                <DeploymentsScreen onApp={openApp} />
              ) : view === "domains" ? (
                <DomainsScreen onApp={openApp} />
              ) : view === "backups" ? (
                <FleetBackupsScreen profiles={profiles} revision={consoleRevision} onOpen={(target) => void openServer(target, "backups")} onLogin={onLogin} onDatabases={() => navigate("databases")} prepare={prepare} />
              ) : view === "help" ? (
                <HelpScreen profiles={profiles} version={version} />
              ) : view === "integrations" ? (
                <IntegrationsScreen profiles={profiles} cards={cards} onRefresh={refreshCards} revision={gitHubRevision} prepare={(name, line) => prepare(name, line, false)} onGitHub={(target) => void openServer(target, "github")} onLogin={onLogin} />
              ) : view === "agents" ? (
                <AgentsScreen profiles={profiles} rows={inventory.rows} />
              ) : view === "security" ? (
                <SecurityScreen profiles={profiles} cards={cards} onRefresh={refreshCards} prepare={(name, line) => prepare(name, line, false)} onLogin={onLogin} />
              ) : view === "servers" ? (
                <ServersScreen profiles={profiles} cards={cards} clientVersion={clientVersion} {...fleetActions} platforms={installedPlatforms} onPlatform={openPlatform} />
              ) : view === "apps" ? (
                <ApplicationsScreen key={focusApp?.pick ?? 0} {...listProps} prepare={prepare} onSettings={requestApp} onTraffic={openTraffic} onStore={() => navigate("store")} focus={focusApp?.key ?? null} platforms={installedPlatforms} onPlatform={openPlatform} />
              ) : view === "store" ? (
                <StoreScreen profiles={profiles} cards={cards} prepare={prepare} onApps={() => navigate("apps")} onServers={() => navigate("servers")} />
              ) : view === "databases" ? (
                <DatabasesScreen {...listProps} revision={consoleRevision} prepare={prepare} onApps={() => navigate("apps")} />
              ) : view === "vercel" ? (
                <VercelScreen onServers={listProps.onServers} />
              ) : view === "railway" ? (
                <RailwayScreen onServers={listProps.onServers} />
              ) : view === "traffic" ? (
                <TrafficScreen key={focusTraffic?.pick ?? 0} focus={focusTraffic} profiles={profiles} cards={cards} sessions={sessionRevisions} onLogin={onLogin} onServers={listProps.onServers} />
              ) : view === "alarms" ? (
                <FleetAlarms {...listProps} onIntegrations={() => navigate("integrations")} />
              ) : view === "audit" ? (
                <FleetAudit {...listProps} />
              ) : (
                <SettingsScreen section={settingsSection} onSection={setSettingsSection} profiles={profiles} version={version} cards={cards} installed={installed} onRemoveProfile={(target) => void removeProfile(target)} onPlatform={openPlatform} onOpen={listProps.onOpen} onLogin={onLogin} onServers={setProfiles} prepare={prepare} />
              )}
            </main>
          ) : (
            <ConsoleCommandContext.Provider value={runInConsole}>
              <ServerPage view={serverView} target={active} profile={currentProfile} health={health} healthReason={reason} onNavigate={showServerPage} onServers={() => navigate("servers")} card={activeCard} onLogin={onLogin}>
                {/* Bağlantı kurulmadan ekran veri istemez: bağlanamayan sunucuda tek bildirim çıksın. */}
                {!ready ? (
                  <p className="meta" role="status" data-testid="server-loading">{t("resource.loading")}</p>
                ) : serverView === "status" ? (
                  <StatusScreen server={server} profile={currentProfile} revision={signInRevisions[activeName ?? ""] ?? 0} onEdit={editServer} card={activeCard} onNavigate={showServerPage} />
                ) : serverView === "audit" ? (
                  <AuditScreen target={server.state.target} />
                ) : serverView === "apps" ? (
                  <AppsScreen revision={consoleRevisions[activeName ?? ""] ?? 0} key={`${server.state.target}:${deletedRevisions[activeName ?? ""] ?? 0}:${appPick}`} target={server.state.target} request={appRequest?.target === active ? appRequest : null} onStarted={appsStarted} />
                ) : serverView === "github" ? (
                  <GitHubScreen key={`${server.state.target}:${consoleRevisions[activeName ?? ""] ?? 0}:${gitHubRevision}`} target={server.state.target} />
                ) : serverView === "alarms" ? (
                  <AlarmsScreen key={server.state.target} target={server.state.target} />
                ) : (
                  <BackupsScreen key={`${server.state.target}:${consoleRevisions[activeName ?? ""] ?? 0}`} target={server.state.target} />
                )}
              </ServerPage>
            </ConsoleCommandContext.Provider>
          )}
          <ConsolePanel promptFocus={promptFocus} api={consoleApi} profiles={profiles} open={appearance.consoleOpen} height={appearance.consoleHeight} onToggle={toggleConsole} onHeight={(consoleHeight) => updateAppearance({ consoleHeight })} />
        </div>
      </div>
      {searching ? <SearchDialog items={searchItems({ rows: inventory.rows, profiles, platforms: installedPlatforms, dark: appearance.theme === "dark", consoleOpen: consoleShown }, t)} onChoose={openFound} onClose={() => setSearching(false)} /> : null}
      {dialog ? <ServerDialog profile={dialog.kind === "edit" ? dialog.profile : null} pending={dialogPending} error={dialogError} onSubmit={(draft) => void submitDialog(draft)} onClose={() => setDialog(null)} installed={installed} onCheckPlatforms={checkPlatforms} onPlatform={openPlatform} /> : null}
    </div>
    </InventoryContext.Provider>
  );
}
