import React, { useEffect, useRef, useState } from "react";
import { CheckCircle2, ChevronDown, ChevronRight, Eye, EyeOff, FolderOpen, X } from "lucide-react";
import {
  AppService,
  AuthType,
  Charset,
  FTPSMode,
  ProtocolType,
  SiteConfig,
  SiteService,
} from "../mygo";
import { formatErrorMessage, useI18n } from "../i18n";
import { useAppStore } from "../stores/useAppStore";
import { Select } from "./Select";
import { SegmentedControl } from "./SegmentedControl";
import { Switch } from "./Switch";

const COLOR_SWATCHES = ["#16A34A", "#F5B700", "#D97706", "#DC2626", "#257BFF", "#64748B"];

export const SiteModal: React.FC = () => {
  const dict = useI18n();
  const {
    settings,
    groups,
    siteModalOpen,
    editingSite,
    closeSiteModal,
    refreshSites,
    addToast,
  } = useAppStore();

  const [name, setName] = useState("");
  const [groupId, setGroupId] = useState("");
  const [envTag, setEnvTag] = useState("");
  const [color, setColor] = useState("#257BFF");
  const [protocol, setProtocol] = useState<ProtocolType>("sftp");
  const [webdavUrl, setWebdavUrl] = useState("");
  const [host, setHost] = useState("");
  const [port, setPort] = useState("22");
  const [username, setUsername] = useState("");
  const [authType, setAuthType] = useState<AuthType>("password");
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [privateKeyPath, setPrivateKeyPath] = useState("");
  const [passphrase, setPassphrase] = useState("");
  const [ftpsMode, setFtpsMode] = useState<FTPSMode>("explicit");
  const [passiveMode, setPassiveMode] = useState(true);
  const [allowInsecureTls, setAllowInsecureTls] = useState(false);
  const [charset, setCharset] = useState<Charset>("utf-8");
  const [defaultLocalDir, setDefaultLocalDir] = useState("");
  const [defaultRemoteDir, setDefaultRemoteDir] = useState("/");
  const [maxConcurrency, setMaxConcurrency] = useState(3);
  const [forceListHidden, setForceListHidden] = useState(false);
  const [advancedOpen, setAdvancedOpen] = useState(false);

  const [testing, setTesting] = useState(false);
  const [testOk, setTestOk] = useState(false);
  const [saving, setSaving] = useState(false);
  const [errorMsg, setErrorMsg] = useState("");
  const [secretsLoaded, setSecretsLoaded] = useState(false);
  const passwordTouchedRef = useRef(false);
  const passphraseTouchedRef = useRef(false);

  useEffect(() => {
    if (!siteModalOpen) return;
    let canceled = false;
    setErrorMsg("");
    setTestOk(false);
    setPassword("");
    setPassphrase("");
    setShowPassword(false);
    passwordTouchedRef.current = false;
    passphraseTouchedRef.current = false;

    if (editingSite) {
      setName(editingSite.name);
      setGroupId(editingSite.groupId || "");
      setEnvTag(editingSite.envTag || "");
      setColor(editingSite.color || "");
      setProtocol(editingSite.protocol || "sftp");
      setWebdavUrl(editingSite.webdavUrl || "");
      setHost(editingSite.host || "");
      setPort(String(editingSite.port || (editingSite.protocol === "sftp" ? 22 : 21)));
      setUsername(editingSite.username || "");
      setAuthType(editingSite.authType || "password");
      setPrivateKeyPath(editingSite.privateKeyPath || "");
      setFtpsMode(editingSite.ftpsMode || "explicit");
      setPassiveMode(editingSite.passiveMode ?? true);
      setAllowInsecureTls(editingSite.allowInsecureTls ?? false);
      setCharset(editingSite.charset || "utf-8");
      setDefaultLocalDir(editingSite.defaultLocalDir || "");
      setDefaultRemoteDir(editingSite.defaultRemoteDir || "/");
      setMaxConcurrency(editingSite.maxConcurrency || settings.maxConcurrency);
      setForceListHidden(Boolean(editingSite.forceListHidden));
      setAdvancedOpen(
        Boolean(
          editingSite.defaultLocalDir ||
            (editingSite.defaultRemoteDir && editingSite.defaultRemoteDir !== "/") ||
            editingSite.allowInsecureTls ||
            editingSite.webdavUrl ||
            editingSite.forceListHidden
        )
      );

      if (editingSite.id) {
        setSecretsLoaded(false);
        SiteService.getSiteSecrets(editingSite.id)
          .then((sec) => {
            if (canceled) return;
            if (!passwordTouchedRef.current && sec.password) {
              setPassword(sec.password);
            }
            if (!passphraseTouchedRef.current && sec.passphrase) {
              setPassphrase(sec.passphrase);
            }
            setSecretsLoaded(true);
          })
          .catch(() => {
            if (!canceled) setSecretsLoaded(true);
          });
      } else {
        setSecretsLoaded(true);
      }
    } else {
      setSecretsLoaded(true);
      setName("");
      setGroupId("");
      setEnvTag("");
      setColor("#257BFF");
      setProtocol("sftp");
      setWebdavUrl("");
      setHost("");
      setPort("22");
      setUsername("root");
      setAuthType("password");
      setPrivateKeyPath("");
      setFtpsMode("explicit");
      setPassiveMode(true);
      setAllowInsecureTls(false);
      setCharset("utf-8");
      setDefaultLocalDir("");
      setDefaultRemoteDir("/");
      setMaxConcurrency(settings.maxConcurrency);
      setForceListHidden(false);
      setAdvancedOpen(false);
    }

    return () => {
      canceled = true;
    };
  }, [siteModalOpen, editingSite, settings.maxConcurrency]);

  useEffect(() => {
    if (!siteModalOpen) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") closeSiteModal();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [siteModalOpen, closeSiteModal]);

  if (!siteModalOpen) return null;

  const handleProtocolChange = (next: ProtocolType) => {
    setProtocol(next);
    if (next === "webdav") {
      if (authType !== "password") setAuthType("password");
      return;
    }
    if (next === "sftp") {
      setPort("22");
    } else if (next === "ftps") {
      setPort(ftpsMode === "implicit" ? "990" : "21");
      if (authType !== "password") setAuthType("password");
    } else {
      setPort("21");
      if (authType !== "password") setAuthType("password");
    }
  };

  // WebDAV keeps its own canonical URL; host/port stay derived for the shared model.
  const parseWebdavEndpoint = (raw: string): { host: string; port: number } => {
    try {
      const u = new URL(raw.trim());
      return {
        host: u.hostname,
        port: Number(u.port) || (u.protocol === "http:" ? 80 : 443),
      };
    } catch {
      return { host: "", port: 443 };
    }
  };
  const isWebdav = protocol === "webdav";
  const webdavEndpoint = isWebdav ? parseWebdavEndpoint(webdavUrl) : null;
  const canSubmit = isWebdav ? Boolean(webdavUrl.trim()) : Boolean(host.trim());

  const buildPayload = (): SiteConfig => ({
    id: editingSite?.id || "",
    groupId,
    name: name.trim() || webdavEndpoint?.host || host.trim(),
    color: color || "#257BFF",
    envTag,
    protocol,
    host: webdavEndpoint ? webdavEndpoint.host : host.trim(),
    port: webdavEndpoint ? webdavEndpoint.port : Number(port) || (protocol === "sftp" ? 22 : 21),
    webdavUrl: isWebdav ? webdavUrl.trim() : undefined,
    username: username.trim(),
    authType,
    privateKeyPath: privateKeyPath.trim(),
    ftpsMode: protocol === "ftps" ? ftpsMode : "none",
    allowInsecureTls,
    passiveMode,
    charset,
    defaultLocalDir: defaultLocalDir.trim(),
    defaultRemoteDir: defaultRemoteDir.trim() || "/",
    maxConcurrency: Math.min(8, Math.max(1, Number(maxConcurrency) || 3)),
    forceListHidden: protocol !== "sftp" ? forceListHidden : false,
    hasPassword: secretsLoaded ? Boolean(password) : (editingSite?.hasPassword ?? false),
    hasPassphrase: secretsLoaded ? Boolean(passphrase) : (editingSite?.hasPassphrase ?? false),
  });

  const handleTest = async () => {
    setTesting(true);
    setTestOk(false);
    setErrorMsg("");
    try {
      await SiteService.testConnection(buildPayload(), { password, passphrase });
      setTestOk(true);
    } catch (err) {
      setErrorMsg(formatErrorMessage(err, settings.language));
    } finally {
      setTesting(false);
    }
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!canSubmit) return;
    setSaving(true);
    setErrorMsg("");
    try {
      await SiteService.saveSite(buildPayload(), { password, passphrase });
      await refreshSites();
      closeSiteModal();
      addToast("success", dict.common.save);
    } catch (err) {
      setErrorMsg(formatErrorMessage(err, settings.language));
    } finally {
      setSaving(false);
    }
  };

  const inputCls = "ftpgo-input w-full h-9 px-3 rounded-lg outline-none text-[13.5px]";

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/45 backdrop-blur-[2px] p-6">
      <form
        onSubmit={handleSave}
        className="ftpgo-modal-enter w-full max-w-2xl rounded-2xl border flex flex-col max-h-[90vh]"
        style={{ backgroundColor: "var(--bg-elevated)", borderColor: "var(--border-color)" }}
      >
        {/* Header */}
        <div
          className="flex items-center justify-between px-6 py-4 border-b"
          style={{ borderColor: "var(--border-color)" }}
        >
          <h2 className="font-semibold text-base">
            {editingSite?.id ? dict.siteModal.editTitle : dict.siteModal.createTitle}
          </h2>
          <button
            type="button"
            onClick={closeSiteModal}
            className="p-1.5 rounded-lg hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        {/* Body */}
        <div className="p-6 overflow-y-auto space-y-4 text-sm">
          {/* Top Protocol Segmented Tabs (Motty style) */}
          <SegmentedControl
            fullWidth
            value={protocol}
            onChange={(val) => handleProtocolChange(val as ProtocolType)}
            options={[
              { value: "sftp", label: "SFTP (SSH)" },
              { value: "ftp", label: "FTP" },
              { value: "ftps", label: "FTPS (TLS)" },
              { value: "webdav", label: "WebDAV" },
            ]}
          />

          {/* Row 1: Name + Color Dots */}
          <div className="grid grid-cols-12 gap-4 items-end">
            <label className="col-span-6 space-y-1.5 block">
              <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                {dict.siteModal.name}
              </span>
              <input
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder={host || "My Server"}
                className={inputCls}
              />
            </label>
            <div className="col-span-6 space-y-1.5">
              <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                {dict.siteModal.color}
              </span>
              <div className="flex items-center gap-2.5 h-9">
                <button
                  type="button"
                  onClick={() => setColor("")}
                  title={dict.siteModal.noColor}
                  className="w-6 h-6 rounded-full border flex items-center justify-center text-[10px] cursor-pointer"
                  style={{
                    borderColor: color === "" ? "var(--text-primary)" : "var(--border-strong)",
                    color: "var(--text-muted)",
                  }}
                >
                  /
                </button>
                {COLOR_SWATCHES.map((sw) => (
                  <button
                    key={sw}
                    type="button"
                    onClick={() => setColor(sw)}
                    className="w-6 h-6 rounded-full cursor-pointer transition-transform hover:scale-110"
                    style={{
                      backgroundColor: sw,
                      outline: color === sw ? "2px solid var(--text-primary)" : "none",
                      outlineOffset: "2px",
                    }}
                  />
                ))}
              </div>
            </div>
          </div>

          {/* Row 2: Host + Port, or the canonical WebDAV URL */}
          {isWebdav ? (
            <label className="space-y-1.5 block">
              <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                {dict.siteModal.webdavUrl}
              </span>
              <input
                required
                value={webdavUrl}
                onChange={(e) => setWebdavUrl(e.target.value)}
                placeholder="https://cloud.example.com/remote.php/dav/files/alice/"
                className={inputCls}
              />
              <span className="text-[11px] block" style={{ color: "var(--text-muted)" }}>
                {dict.siteModal.webdavUrlHint}
              </span>
            </label>
          ) : (
            <div className="grid grid-cols-12 gap-4">
              <label className="col-span-9 space-y-1.5 block">
                <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                  {dict.siteModal.host}
                </span>
                <input
                  required
                  value={host}
                  onChange={(e) => setHost(e.target.value)}
                  placeholder="192.168.1.10 / example.com"
                  className={inputCls}
                />
              </label>
              <label className="col-span-3 space-y-1.5 block">
                <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                  {dict.siteModal.port}
                </span>
                <input
                  value={port}
                  onChange={(e) => setPort(e.target.value)}
                  className={`${inputCls} tabular-nums`}
                />
              </label>
            </div>
          )}

          {/* Row 3: User + Auth/Charset + Password */}
          <div className="grid grid-cols-12 gap-4">
            <label className="col-span-4 space-y-1.5 block">
              <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                {dict.siteModal.username}
              </span>
              <input
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                className={inputCls}
              />
            </label>
            <div className="col-span-4 space-y-1.5">
              {isWebdav ? (
                <>
                  <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                    {dict.siteModal.authType}
                  </span>
                  <div
                    className="ftpgo-input w-full h-9 px-3 rounded-lg flex items-center text-[13px]"
                    style={{ color: "var(--text-muted)" }}
                  >
                    {dict.siteModal.authBasicDigest}
                  </div>
                </>
              ) : (
                <>
                  <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                    {protocol === "sftp" ? dict.siteModal.authType : dict.siteModal.charset}
                  </span>
                  {protocol === "sftp" ? (
                    <Select
                      size="lg"
                      value={authType}
                      onChange={(val) => setAuthType(val as AuthType)}
                      options={[
                        { value: "password", label: dict.siteModal.authPassword },
                        { value: "private_key", label: dict.siteModal.authPrivateKey },
                        { value: "ssh_agent", label: dict.siteModal.authAgent },
                      ]}
                    />
                  ) : (
                    <Select
                      size="lg"
                      value={charset}
                      onChange={(val) => setCharset(val as Charset)}
                      options={[
                        { value: "utf-8", label: "UTF-8" },
                        { value: "gbk", label: "GBK / GB18030" },
                      ]}
                    />
                  )}
                </>
              )}
            </div>
            <div className="col-span-4 space-y-1.5">
              <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                {authType === "private_key" && protocol === "sftp"
                  ? dict.siteModal.passphrase
                  : dict.siteModal.password}
              </span>
              <div className="relative">
                <input
                  type={showPassword ? "text" : "password"}
                  disabled={protocol === "sftp" && authType === "ssh_agent"}
                  value={authType === "private_key" && protocol === "sftp" ? passphrase : password}
                  onChange={(e) => {
                    if (authType === "private_key" && protocol === "sftp") {
                      passphraseTouchedRef.current = true;
                      setPassphrase(e.target.value);
                    } else {
                      passwordTouchedRef.current = true;
                      setPassword(e.target.value);
                    }
                  }}
                  placeholder={dict.siteModal.passwordPlaceholder}
                  className={`${inputCls} pr-9 disabled:opacity-50`}
                />
                <button
                  type="button"
                  onClick={() => setShowPassword((v) => !v)}
                  className="absolute right-2.5 top-1/2 -translate-y-1/2 opacity-55 hover:opacity-100 cursor-pointer"
                >
                  {showPassword ? <EyeOff className="w-4 h-4" /> : <Eye className="w-4 h-4" />}
                </button>
              </div>
            </div>
          </div>

          {protocol === "sftp" && authType === "private_key" && (
            <div className="space-y-1.5">
              <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                {dict.siteModal.privateKeyPath}
              </span>
              <div className="flex gap-2">
                <input
                  value={privateKeyPath}
                  onChange={(e) => setPrivateKeyPath(e.target.value)}
                  placeholder="~/.ssh/id_ed25519"
                  className={inputCls}
                />
                <button
                  type="button"
                  onClick={async () => {
                    const files = await AppService.pickFiles({
                      title: dict.siteModal.privateKeyPath,
                      multiple: false,
                      directories: false,
                      extensions: [],
                      filterName: "SSH Key",
                    });
                    if (files?.[0]) setPrivateKeyPath(files[0]);
                  }}
                  className="ftpgo-btn-secondary h-9 px-3.5 rounded-lg text-[13.5px] shrink-0 cursor-pointer"
                >
                  {dict.common.browse}
                </button>
              </div>
            </div>
          )}

          {/* Row 4: Group + Env Tag */}
          <div className="grid grid-cols-2 gap-4">
            <label className="space-y-1.5 block">
              <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                {dict.siteModal.group}
              </span>
              <Select
                size="lg"
                value={groupId}
                onChange={setGroupId}
                options={[
                  { value: "", label: dict.sidebar.ungrouped },
                  ...groups.map((g) => ({ value: g.id, label: g.name })),
                ]}
              />
            </label>
            <label className="space-y-1.5 block">
              <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                {dict.siteModal.envTag}
              </span>
              <Select
                size="lg"
                value={envTag}
                onChange={(val) => {
                  setEnvTag(val);
                  if (val === "prod") setColor("#DC2626");
                  else if (val === "staging") setColor("#D97706");
                  else if (val === "test") setColor("#16A34A");
                }}
                options={[
                  { value: "", label: dict.siteModal.envNone },
                  { value: "prod", label: dict.siteModal.envProd },
                  { value: "staging", label: dict.siteModal.envStaging },
                  { value: "test", label: dict.siteModal.envTest },
                ]}
              />
            </label>
          </div>

          {/* FTP / FTPS quick protocol settings */}
          {(protocol === "ftp" || protocol === "ftps") && (
            <div
              className="p-3.5 rounded-xl border flex flex-wrap items-center justify-between gap-3"
              style={{ backgroundColor: "var(--bg-app)", borderColor: "var(--border-color)" }}
            >
              <div className="flex items-center gap-3">
                <span className="text-sm">{dict.siteModal.passiveMode}</span>
                <Switch checked={passiveMode} onChange={setPassiveMode} />
              </div>
              {protocol === "ftps" && (
                <SegmentedControl
                  size="sm"
                  value={ftpsMode}
                  onChange={(val) => {
                    const m = val as FTPSMode;
                    setFtpsMode(m);
                    setPort(m === "implicit" ? "990" : "21");
                  }}
                  options={[
                    { value: "explicit", label: dict.siteModal.ftpsExplicit },
                    { value: "implicit", label: dict.siteModal.ftpsImplicit },
                  ]}
                />
              )}
            </div>
          )}

          {/* Collapsible Advanced Options (Motty style) */}
          <div className="pt-1">
            <button
              type="button"
              onClick={() => setAdvancedOpen((v) => !v)}
              className="flex items-center gap-1.5 text-xs font-medium cursor-pointer hover:opacity-80"
              style={{ color: "var(--text-secondary)" }}
            >
              {advancedOpen ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
              <span>{dict.siteModal.advancedOptions}</span>
            </button>

            {advancedOpen && (
              <div
                className="mt-3 p-4 rounded-xl border space-y-4"
                style={{ backgroundColor: "var(--bg-app)", borderColor: "var(--border-color)" }}
              >
                <div className="grid grid-cols-12 gap-4 items-end">
                  <div className="col-span-5 space-y-1.5">
                    <span className="font-medium text-xs block whitespace-nowrap" style={{ color: "var(--text-secondary)" }}>
                      {dict.siteModal.defaultLocalDir}
                    </span>
                    <div className="flex gap-1.5">
                      <input
                        value={defaultLocalDir}
                        onChange={(e) => setDefaultLocalDir(e.target.value)}
                        className={inputCls}
                      />
                      <button
                        type="button"
                        onClick={async () => {
                          const p = await AppService.pickDirectory(dict.siteModal.defaultLocalDir);
                          if (p) setDefaultLocalDir(p);
                        }}
                        className="ftpgo-btn-secondary h-9 px-2.5 rounded-lg cursor-pointer shrink-0 flex items-center justify-center"
                      >
                        <FolderOpen className="w-4 h-4" />
                      </button>
                    </div>
                  </div>
                  <label className="col-span-4 space-y-1.5 block">
                    <span className="font-medium text-xs block whitespace-nowrap" style={{ color: "var(--text-secondary)" }}>
                      {dict.siteModal.defaultRemoteDir}
                    </span>
                    <input
                      value={defaultRemoteDir}
                      onChange={(e) => setDefaultRemoteDir(e.target.value)}
                      className={inputCls}
                    />
                  </label>
                  <label className="col-span-3 space-y-1.5 block">
                    <span className="font-medium text-xs block whitespace-nowrap" style={{ color: "var(--text-secondary)" }}>
                      {dict.siteModal.maxConcurrency}
                    </span>
                    <input
                      type="number"
                      min={1}
                      max={8}
                      value={maxConcurrency}
                      onChange={(e) => setMaxConcurrency(Number(e.target.value))}
                      className={inputCls}
                    />
                  </label>
                </div>

                {(protocol === "ftps" || protocol === "webdav") && (
                  <div className="flex items-center justify-between">
                    <span className="text-xs">{dict.siteModal.allowInsecureTls}</span>
                    <Switch checked={allowInsecureTls} onChange={setAllowInsecureTls} />
                  </div>
                )}

                {(protocol === "ftp" || protocol === "ftps") && (
                  <div className="flex items-center justify-between">
                    <span className="text-xs">{dict.siteModal.forceListHidden}</span>
                    <Switch checked={forceListHidden} onChange={setForceListHidden} />
                  </div>
                )}
              </div>
            )}
          </div>

          {errorMsg && (
            <div className="p-3 rounded-lg bg-red-500/10 text-red-600 dark:text-red-400 text-sm selectable-text">
              {errorMsg}
            </div>
          )}
          {testOk && (
            <div className="flex items-center gap-2 p-3 rounded-lg bg-green-500/10 text-green-600 dark:text-green-400 text-sm">
              <CheckCircle2 className="w-4 h-4 shrink-0" />
              <span>{dict.siteModal.testSuccess}</span>
            </div>
          )}
        </div>

        {/* Footer */}
        <div
          className="flex items-center justify-between px-6 py-4 border-t text-sm"
          style={{ borderColor: "var(--border-color)" }}
        >
          <button
            type="button"
            disabled={testing || !canSubmit}
            onClick={() => void handleTest()}
            className="ftpgo-btn-secondary px-4 py-2 rounded-lg font-medium cursor-pointer disabled:opacity-50"
          >
            {testing ? dict.siteModal.testing : dict.siteModal.testConn}
          </button>
          <div className="flex items-center gap-2.5">
            <button
              type="button"
              onClick={closeSiteModal}
              className="ftpgo-btn-secondary px-4 py-2 rounded-lg font-medium cursor-pointer"
            >
              {dict.common.cancel}
            </button>
            <button
              type="submit"
              disabled={saving || !canSubmit}
              className="ftpgo-btn-ink px-5 py-2 rounded-lg font-medium cursor-pointer disabled:opacity-50"
            >
              {dict.common.save}
            </button>
          </div>
        </div>
      </form>
    </div>
  );
};
