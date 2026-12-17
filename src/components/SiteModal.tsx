import React, { useEffect, useState } from "react";
import { CheckCircle2, FolderOpen, X } from "lucide-react";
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

const COLOR_SWATCHES = ["#257BFF", "#DC2626", "#D97706", "#16A34A", "#0EA5E9", "#64748B"];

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
  const [host, setHost] = useState("");
  const [port, setPort] = useState("22");
  const [username, setUsername] = useState("");
  const [authType, setAuthType] = useState<AuthType>("password");
  const [password, setPassword] = useState("");
  const [privateKeyPath, setPrivateKeyPath] = useState("");
  const [passphrase, setPassphrase] = useState("");
  const [ftpsMode, setFtpsMode] = useState<FTPSMode>("explicit");
  const [passiveMode, setPassiveMode] = useState(true);
  const [allowInsecureTls, setAllowInsecureTls] = useState(false);
  const [charset, setCharset] = useState<Charset>("utf-8");
  const [defaultLocalDir, setDefaultLocalDir] = useState("");
  const [defaultRemoteDir, setDefaultRemoteDir] = useState("/");
  const [maxConcurrency, setMaxConcurrency] = useState(3);

  const [testing, setTesting] = useState(false);
  const [testOk, setTestOk] = useState(false);
  const [saving, setSaving] = useState(false);
  const [errorMsg, setErrorMsg] = useState("");

  useEffect(() => {
    if (!siteModalOpen) return;
    setErrorMsg("");
    setTestOk(false);
    setPassword("");
    setPassphrase("");

    if (editingSite) {
      setName(editingSite.name);
      setGroupId(editingSite.groupId || "");
      setEnvTag(editingSite.envTag || "");
      setColor(editingSite.color || "#257BFF");
      setProtocol(editingSite.protocol || "sftp");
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
    } else {
      setName("");
      setGroupId("");
      setEnvTag("");
      setColor("#257BFF");
      setProtocol("sftp");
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
    }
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

  const buildPayload = (): SiteConfig => ({
    id: editingSite?.id || "",
    groupId,
    name: name.trim() || host.trim(),
    color,
    envTag,
    protocol,
    host: host.trim(),
    port: Number(port) || (protocol === "sftp" ? 22 : 21),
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
    hasPassword: editingSite?.hasPassword ?? false,
    hasPassphrase: editingSite?.hasPassphrase ?? false,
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
    if (!host.trim()) return;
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

  const inputCls = "ftpgo-input w-full h-[38px] px-3 rounded-lg outline-none text-sm";

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/45 backdrop-blur-[2px] p-6">
      <form
        onSubmit={handleSave}
        className="ftpgo-modal-enter w-full max-w-3xl rounded-2xl border flex flex-col max-h-[90vh]"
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
        <div className="p-6 overflow-y-auto space-y-5 text-sm">
          {/* Basic Info */}
          <div className="space-y-4">
            <div className="grid grid-cols-2 gap-4">
              <label className="space-y-1.5 block">
                <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                  {dict.siteModal.name}
                </span>
                <input
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder="My Server"
                  className={inputCls}
                />
              </label>
              <label className="space-y-1.5 block">
                <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                  {dict.siteModal.group}
                </span>
                <Select
                  value={groupId}
                  onChange={setGroupId}
                  options={[
                    { value: "", label: dict.sidebar.ungrouped },
                    ...groups.map((g) => ({ value: g.id, label: g.name })),
                  ]}
                />
              </label>
            </div>

            <div className="grid grid-cols-2 gap-4 items-end">
              <label className="space-y-1.5 block">
                <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                  {dict.siteModal.envTag}
                </span>
                <Select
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
              <div className="space-y-1.5">
                <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                  {dict.siteModal.color}
                </span>
                <div className="flex items-center gap-3 py-2">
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
          </div>

          <div className="border-t" style={{ borderColor: "var(--border-color)" }} />

          {/* Connection & Auth */}
          <div className="space-y-4">
            <div className="grid grid-cols-12 gap-4">
              <label className="col-span-3 space-y-1.5 block">
                <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                  {dict.siteModal.protocol}
                </span>
                <Select
                  value={protocol}
                  onChange={(val) => handleProtocolChange(val as ProtocolType)}
                  options={[
                    { value: "sftp", label: "SFTP (SSH)" },
                    { value: "ftp", label: "FTP" },
                    { value: "ftps", label: "FTPS (TLS)" },
                  ]}
                />
              </label>
              <label className="col-span-7 space-y-1.5 block">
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
              <label className="col-span-2 space-y-1.5 block">
                <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                  {dict.siteModal.port}
                </span>
                <input
                  value={port}
                  onChange={(e) => setPort(e.target.value)}
                  className={inputCls}
                />
              </label>
            </div>

            <div className="grid grid-cols-2 gap-4">
              <label className="space-y-1.5 block">
                <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                  {dict.siteModal.username}
                </span>
                <input
                  value={username}
                  onChange={(e) => setUsername(e.target.value)}
                  className={inputCls}
                />
              </label>
              {protocol === "sftp" ? (
                <label className="space-y-1.5 block">
                  <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                    {dict.siteModal.authType}
                  </span>
                  <Select
                    value={authType}
                    onChange={(val) => setAuthType(val as AuthType)}
                    options={[
                      { value: "password", label: dict.siteModal.authPassword },
                      { value: "private_key", label: dict.siteModal.authPrivateKey },
                      { value: "ssh_agent", label: dict.siteModal.authAgent },
                    ]}
                  />
                </label>
              ) : (
                <label className="space-y-1.5 block">
                  <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                    {dict.siteModal.charset}
                  </span>
                  <Select
                    value={charset}
                    onChange={(val) => setCharset(val as Charset)}
                    options={[
                      { value: "utf-8", label: "UTF-8" },
                      { value: "gbk", label: "GBK / GB18030" },
                    ]}
                  />
                </label>
              )}
            </div>

            {authType === "password" && (
              <label className="block space-y-1.5">
                <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                  {dict.siteModal.password}
                </span>
                <input
                  type="password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  placeholder={editingSite?.hasPassword ? dict.siteModal.passwordPlaceholderSaved : ""}
                  className={inputCls}
                />
              </label>
            )}

            {protocol === "sftp" && authType === "private_key" && (
              <div className="space-y-4">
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
                      className="ftpgo-btn-secondary h-[38px] px-3.5 rounded-lg text-sm shrink-0 cursor-pointer"
                    >
                      {dict.common.browse}
                    </button>
                  </div>
                </div>
                <label className="block space-y-1.5">
                  <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                    {dict.siteModal.passphrase}
                  </span>
                  <input
                    type="password"
                    value={passphrase}
                    onChange={(e) => setPassphrase(e.target.value)}
                    placeholder={editingSite?.hasPassphrase ? dict.siteModal.passwordPlaceholderSaved : ""}
                    className={inputCls}
                  />
                </label>
              </div>
            )}

            {(protocol === "ftp" || protocol === "ftps") && (
              <div
                className="p-4 rounded-xl border space-y-3"
                style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
              >
                {protocol === "ftps" && (
                  <div className="flex items-center justify-between gap-4">
                    <span className="font-medium text-xs shrink-0">{dict.siteModal.ftpsMode}</span>
                    <div className="w-56">
                      <Select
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
                    </div>
                  </div>
                )}
                <label className="flex items-center gap-2.5 cursor-pointer text-sm">
                  <input
                    type="checkbox"
                    checked={passiveMode}
                    onChange={(e) => setPassiveMode(e.target.checked)}
                    className="w-4 h-4"
                  />
                  <span>{dict.siteModal.passiveMode}</span>
                </label>
                {protocol === "ftps" && (
                  <label className="flex items-center gap-2.5 cursor-pointer text-sm">
                    <input
                      type="checkbox"
                      checked={allowInsecureTls}
                      onChange={(e) => setAllowInsecureTls(e.target.checked)}
                      className="w-4 h-4"
                    />
                    <span>{dict.siteModal.allowInsecureTls}</span>
                  </label>
                )}
              </div>
            )}
          </div>

          <div className="border-t" style={{ borderColor: "var(--border-color)" }} />

          {/* Default Dirs & Concurrency */}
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
                  className="ftpgo-btn-secondary h-[38px] px-2.5 rounded-lg cursor-pointer shrink-0 flex items-center justify-center"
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
            disabled={testing || !host.trim()}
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
              disabled={saving || !host.trim()}
              className="ftpgo-btn-primary px-5 py-2 rounded-lg font-medium cursor-pointer disabled:opacity-50"
            >
              {dict.common.save}
            </button>
          </div>
        </div>
      </form>
    </div>
  );
};
