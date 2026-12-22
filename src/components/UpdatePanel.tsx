import React, { useEffect, useState } from "react";
import { AlertTriangle, Check, Download, ExternalLink, RefreshCw, X } from "lucide-react";
import { UpdateService } from "../mygo";
import { formatErrorMessage, useI18n } from "../i18n";
import { useAppStore } from "../stores/useAppStore";
import { useTransferStore } from "../stores/useTransferStore";
import { Select } from "./Select";
import { Switch } from "./Switch";

const INTERVAL_OPTIONS = ["1h", "6h", "12h", "24h", "168h"];

type Plan = { supported: boolean; reason?: string; reasonCode?: string };

/**
 * Update settings and status. All network, signature and file work happens in the
 * Go backend; this panel only renders the persisted status and sends intents.
 */
export const UpdatePanel: React.FC = () => {
  const dict = useI18n();
  const {
    settings,
    updateStatus,
    appInfo,
    updateSettings,
    addToast,
    checkForUpdate,
    startUpdateDownload,
    cancelUpdateDownload,
    clearUpdateDownload,
    installUpdate,
    ignoreUpdate,
    clearIgnoredUpdate,
    refreshUpdateStatus,
  } = useAppStore();
  const [plan, setPlan] = useState<Plan | null>(null);
  const [busy, setBusy] = useState(false);
  const tasks = useTransferStore((s) => s.tasks);

  useEffect(() => {
    void refreshUpdateStatus();
  }, [refreshUpdateStatus]);

  const status = updateStatus;
  // Installing quits the app, so unfinished transfers are interrupted. The UI
  // says so explicitly instead of surprising the user.
  const activeTransfers = tasks.filter((task) =>
    ["queued", "scanning", "running", "paused", "conflict"].includes(task.status),
  ).length;
  const phase = status?.phase ?? "idle";
  const errorDict = dict.errors as Record<string, string>;

  const describeCode = (code?: string, fallback?: string) => {
    if (code && errorDict[code]) return errorDict[code];
    return fallback ?? "";
  };

  const phaseLabels: Record<string, string> = {
    idle: dict.updates.phaseIdle,
    checking: dict.updates.phaseChecking,
    update_available: dict.updates.phaseUpdateAvailable,
    up_to_date: dict.updates.phaseUpToDate,
    downloading: dict.updates.phaseDownloading,
    ready_to_install: dict.updates.phaseReadyToInstall,
    installing: dict.updates.phaseInstalling,
    installed: dict.updates.phaseInstalled,
    failed: dict.updates.phaseFailed,
    manual_only: dict.updates.phaseManualOnly,
    disabled: dict.updates.phaseDisabled,
    manual_intervention: dict.updates.phaseManualIntervention,
  };
  const phaseLabel = phaseLabels[phase] ?? phase;
  const intervalLabel: Record<string, string> = {
    "1h": dict.updates.intervalHourly,
    "6h": dict.updates.interval6h,
    "12h": dict.updates.interval12h,
    "24h": dict.updates.interval24h,
    "168h": dict.updates.intervalWeekly,
  };

  const patchSettings = async (patch: Partial<typeof settings>) => {
    try {
      await updateSettings({ ...settings, ...patch });
    } catch (err) {
      addToast("error", formatErrorMessage(err, settings.language));
    }
  };

  const progress =
    status && status.download.totalBytes > 0
      ? Math.min(100, Math.floor((status.download.downloadedBytes / status.download.totalBytes) * 100))
      : 0;

  const runAction = async (fn: () => Promise<void>) => {
    setBusy(true);
    try {
      await fn();
    } catch (err) {
      addToast("error", formatErrorMessage(err, settings.language));
    } finally {
      setBusy(false);
    }
  };

  const beginInstall = async () => {
    setBusy(true);
    try {
      const prepared = await UpdateService.prepareUpdateInstall();
      setPlan(prepared);
      if (!prepared.supported) {
        addToast("error", formatErrorMessage(`[${prepared.reasonCode ?? "UPDATE_INSTALL_NOT_SUPPORTED"}] ${prepared.reason ?? ""}`, settings.language));
      }
    } catch (err) {
      addToast("error", formatErrorMessage(err, settings.language));
    } finally {
      setBusy(false);
    }
  };

  const confirmInstall = async () => {
    setBusy(true);
    try {
      await installUpdate();
    } catch (err) {
      addToast("error", formatErrorMessage(err, settings.language));
      setBusy(false);
    }
  };

  const phaseToneClass =
    phase === "failed" || phase === "manual_intervention"
      ? "text-rose-600 dark:text-rose-400"
      : phase === "update_available" || phase === "ready_to_install"
        ? "text-sky-600 dark:text-sky-400"
        : "";
  const phaseToneStyle = phaseToneClass ? undefined : { color: "var(--text-secondary)" };

  return (
    <>
      <div
        className="rounded-xl border divide-y divide-[var(--border-color)] overflow-hidden"
        style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
      >
        <div className="flex items-center justify-between px-5 py-3 gap-4">
          <div className="space-y-0.5">
            <div className="font-medium text-[13.5px]">{dict.updates.autoCheck}</div>
            <div className="text-xs" style={{ color: "var(--text-muted)" }}>
              {dict.updates.autoCheckDesc}
            </div>
          </div>
          <Switch
            checked={settings.updateCheckEnabled}
            onChange={(v) => void patchSettings({ updateCheckEnabled: v })}
          />
        </div>

        <div className="flex items-center justify-between px-5 py-3 gap-4">
          <div className="space-y-0.5">
            <div className="font-medium text-[13.5px]">{dict.updates.autoDownload}</div>
            <div className="text-xs" style={{ color: "var(--text-muted)" }}>
              {dict.updates.autoDownloadDesc}
            </div>
          </div>
          <Switch
            checked={settings.updateAutoDownload}
            onChange={(v) => void patchSettings({ updateAutoDownload: v })}
          />
        </div>

        <div className="flex items-center justify-between px-5 py-3 gap-4">
          <div className="font-medium text-[13.5px]">{dict.updates.checkInterval}</div>
          <div className="w-40">
            <Select
              size="md"
              value={settings.updateCheckInterval || "24h"}
              onChange={(val) => void patchSettings({ updateCheckInterval: val })}
              options={INTERVAL_OPTIONS.map((value) => ({ value, label: intervalLabel[value] ?? value }))}
            />
          </div>
        </div>
      </div>

      <div
        className="rounded-xl border overflow-hidden"
        style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
      >
        <div className="px-5 py-4 space-y-3">
          <div className="flex items-center justify-between gap-4">
            <div className="space-y-0.5">
              <div className="font-medium text-[13.5px]">{dict.updates.title}</div>
              <div className="text-xs font-mono" style={{ color: "var(--text-muted)" }}>
                {dict.updates.currentVersion}: {appInfo?.version ?? status?.currentVersion ?? "-"}
                {status?.targetVersion ? ` → ${status.targetVersion}` : ""}
              </div>
            </div>
            <div className={`flex items-center gap-2 text-xs font-semibold ${phaseToneClass}`} style={phaseToneStyle}>
              {phase === "up_to_date" && <Check className="w-3.5 h-3.5" />}
              {(phase === "failed" || phase === "manual_intervention") && <AlertTriangle className="w-3.5 h-3.5" />}
              <span>{phaseLabel}</span>
            </div>
          </div>

          {phase === "disabled" && (
            <div className="text-xs rounded-lg px-3 py-2" style={{ backgroundColor: "var(--bg-app)", color: "var(--text-secondary)" }}>
              {status?.errorCode === "UPDATE_TRUST_ROOT_MISSING" ? dict.updates.noTrustRoot : dict.updates.disabledDev}
            </div>
          )}

          {(phase === "failed" || phase === "manual_intervention") && status?.errorCode && (
            <div className="text-xs rounded-lg px-3 py-2 text-rose-600 dark:text-rose-400" style={{ backgroundColor: "var(--bg-app)" }}>
              {describeCode(status.errorCode, status.errorMessage)}
            </div>
          )}

          {status?.targetVersion && status.phase !== "up_to_date" && status.phase !== "idle" && (
            <div className="text-xs space-y-1" style={{ color: "var(--text-secondary)" }}>
              <div>
                {dict.updates.latestVersion}: <span className="font-mono">{status.targetVersion}</span>
              </div>
              {status.publishedAt && (
                <div>
                  {dict.updates.publishedAt}: {new Date(status.publishedAt).toLocaleString()}
                </div>
              )}
              {status.ignored && (
                <div>{dict.updates.ignoredNotice.replace("{version}", status.targetVersion)}</div>
              )}
              {!status.installSupported && status.installBlockedReason && status.phase !== "disabled" && (
                <div>{describeCode(status.installBlockedReason, dict.updates.manualOnly)}</div>
              )}
            </div>
          )}

          {phase === "downloading" && (
            <div className="space-y-1.5">
              <div className="h-1.5 w-full rounded-full overflow-hidden" style={{ backgroundColor: "var(--bg-app)" }}>
                <div
                  className="h-full rounded-full bg-sky-500 transition-all"
                  style={{ width: `${progress}%` }}
                />
              </div>
              <div className="text-[11px] flex justify-between" style={{ color: "var(--text-muted)" }}>
                <span>
                  {status && status.download.totalBytes > 0
                    ? dict.updates.downloading.replace("{percent}", String(progress))
                    : dict.updates.downloadingUnknown}
                </span>
                <span>{dict.updates.downloadResumable}</span>
              </div>
            </div>
          )}

          <div className="flex flex-wrap gap-2 pt-1">
            <button
              type="button"
              disabled={busy || phase === "checking" || phase === "downloading" || phase === "installing"}
              onClick={() => void runAction(checkForUpdate)}
              className="ftpgo-btn-secondary h-8 px-3.5 rounded-lg text-xs font-medium cursor-pointer flex items-center gap-1.5 disabled:opacity-50"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${phase === "checking" ? "animate-spin" : ""}`} />
              <span>{phase === "checking" ? dict.updates.checking : dict.updates.checkNow}</span>
            </button>

            {status?.installSupported && (phase === "update_available" || phase === "manual_only") && (
              <button
                type="button"
                disabled={busy}
                onClick={() => void runAction(startUpdateDownload)}
                className="ftpgo-btn-secondary h-8 px-3.5 rounded-lg text-xs font-medium cursor-pointer flex items-center gap-1.5 disabled:opacity-50"
              >
                <Download className="w-3.5 h-3.5" />
                <span>{dict.updates.download}</span>
              </button>
            )}

            {phase === "downloading" && (
              <button
                type="button"
                disabled={busy}
                onClick={() => void runAction(cancelUpdateDownload)}
                className="ftpgo-btn-secondary h-8 px-3.5 rounded-lg text-xs font-medium cursor-pointer flex items-center gap-1.5 disabled:opacity-50"
              >
                <X className="w-3.5 h-3.5" />
                <span>{dict.updates.cancelDownload}</span>
              </button>
            )}

            {(phase === "downloading" || phase === "ready_to_install" || status?.download.state === "paused") && (
              <button
                type="button"
                disabled={busy}
                onClick={() =>
                  void runAction(async () => {
                    setPlan(null);
                    await clearUpdateDownload();
                  })
                }
                className="ftpgo-btn-secondary h-8 px-3.5 rounded-lg text-xs font-medium cursor-pointer disabled:opacity-50"
              >
                {dict.updates.clearDownload}
              </button>
            )}

            {phase === "ready_to_install" && (
              <button
                type="button"
                disabled={busy}
                onClick={() => void beginInstall()}
                className="ftpgo-btn-primary h-8 px-3.5 rounded-lg text-xs font-semibold cursor-pointer disabled:opacity-50"
              >
                {dict.updates.install}
              </button>
            )}

            <button
              type="button"
              onClick={() => void UpdateService.openReleasePage().catch((err) => addToast("error", formatErrorMessage(err, settings.language)))}
              className="ftpgo-btn-secondary h-8 px-3.5 rounded-lg text-xs font-medium cursor-pointer flex items-center gap-1.5"
            >
              <ExternalLink className="w-3.5 h-3.5" />
              <span>{dict.updates.openRelease}</span>
            </button>

            {status?.targetVersion && !status.ignored && (
              <button
                type="button"
                onClick={() => void runAction(() => ignoreUpdate(status.targetVersion ?? ""))}
                className="ftpgo-btn-secondary h-8 px-3.5 rounded-lg text-xs font-medium cursor-pointer"
              >
                {dict.updates.ignoreVersion}
              </button>
            )}
            {settings.updateIgnoredVersion && (
              <button
                type="button"
                onClick={() => void runAction(clearIgnoredUpdate)}
                className="ftpgo-btn-secondary h-8 px-3.5 rounded-lg text-xs font-medium cursor-pointer"
              >
                {dict.updates.clearIgnored}
              </button>
            )}
          </div>

          {plan?.supported && (
            <div className="rounded-lg border px-3 py-2.5 space-y-2" style={{ borderColor: "var(--border-color)" }}>
              <div className="text-xs" style={{ color: "var(--text-secondary)" }}>
                {dict.updates.installConfirm}
              </div>
              {activeTransfers > 0 && (
                <div className="text-xs text-amber-600 dark:text-amber-400">
                  {dict.updates.activeTransfers.replace("{count}", String(activeTransfers))}
                </div>
              )}
              <div className="flex gap-2">
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => void confirmInstall()}
                  className="ftpgo-btn-primary h-7 px-3 rounded-lg text-xs font-semibold cursor-pointer disabled:opacity-50"
                >
                  {dict.updates.installConfirmOk}
                </button>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => setPlan(null)}
                  className="ftpgo-btn-secondary h-7 px-3 rounded-lg text-xs cursor-pointer"
                >
                  {activeTransfers > 0 ? dict.updates.waitTransfers : dict.common.cancel}
                </button>
              </div>
            </div>
          )}
        </div>
      </div>
    </>
  );
};
