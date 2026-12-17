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

const COLOR_SWATCHES = ["#257BFF", "#DC2626", "#D97706", "#16A34A", "#7C3AED", "#0D9488"];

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

  const inputCls =
    "w-full px-3 py-2 rounded-lg border outline-none text-sm transition-colors focus:border-[var(--primary)]";
  const inputStyle = { backgroundColor: "var(--bg-app)", borderColor: "var(--border-color)" };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/45 backdrop-blur-[2px] p-6">
      <form
        onSubmit={handleSave}
        className="w-full max-w-3xl rounded-2xl border shadow-2xl flex flex-col max-h-[90vh]"
        style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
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
                  style={inputStyle}
                />
              </label>
              <label className="space-y-1.5 block">
                <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                  {dict.siteModal.group}
                </span>
                <select
                  value={groupId}
                  onChange={(e) => setGroupId(e.target.value)}
                  className={inputCls}
                  style={inputStyle}
                >
                  <option value="">{dict.sidebar.ungrouped}</option>
                  {groups.map((g) => (
                    <option key={g.id} value={g.id}>
                      {g.name}
                    </option>
                  ))}
                </select>
              </label>
            </div>

            <div className="grid grid-cols-2 gap-4 items-end">
              <label className="space-y-1.5 block">
                <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                  {dict.siteModal.envTag}
                </span>
                <select
                  value={envTag}
                  onChange={(e) => {
                    const val = e.target.value;
                    setEnvTag(val);
                    if (val === "prod") setColor("#DC2626");
                    else if (val === "staging") setColor("#D97706");
                    else if (val === "test") setColor("#16A34A");
                  }}
                  className={inputCls}
                  style={inputStyle}
                >
                  <option value="">{dict.siteModal.envNone}</option>
                  <option value="prod">{dict.siteModal.envProd}</option>
                  <option value="staging">{dict.siteModal.envStaging}</option>
                  <option value="test">{dict.siteModal.envTest}</option>
                </select>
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
                <select
                  value={protocol}
                  onChange={(e) => handleProtocolChange(e.target.value as ProtocolType)}
                  className={inputCls}
                  style={inputStyle}
                >
                  <option value="sftp">SFTP (SSH)</option>
                  <option value="ftp">FTP</option>
                  <option value="ftps">FTPS (TLS)</option>
                </select>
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
                  style={inputStyle}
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
                  style={inputStyle}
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
                  style={inputStyle}
                />
              </label>
              {protocol === "sftp" ? (
                <label className="space-y-1.5 block">
                  <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                    {dict.siteModal.authType}
                  </span>
                  <select
                    value={authType}
                    onChange={(e) => setAuthType(e.target.value as AuthType)}
                    className={inputCls}
                    style={inputStyle}
                  >
                    <option value="password">{dict.siteModal.authPassword}</option>
                    <option value="private_key">{dict.siteModal.authPrivateKey}</option>
                    <option value="ssh_agent">{dict.siteModal.authAgent}</option>
                  </select>
                </label>
              ) : (
                <label className="space-y-1.5 block">
                  <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                    {dict.siteModal.charset}
                  </span>
                  <select
                    value={charset}
                    onChange={(e) => setCharset(e.target.value as Charset)}
                    className={inputCls}
                    style={inputStyle}
                  >
                    <option value="utf-8">UTF-8</option>
                    <option value="gbk">GBK / GB18030</option>
                  </select>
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
                  style={inputStyle}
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
                      style={inputStyle}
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
                      className="px-3.5 py-2 rounded-lg border text-sm shrink-0 cursor-pointer"
                      style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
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
                    style={inputStyle}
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
                    <span className="font-medium text-xs">{dict.siteModal.ftpsMode}</span>
                    <select
                      value={ftpsMode}
                      onChange={(e) => {
                        const m = e.target.value as FTPSMode;
                        setFtpsMode(m);
                        setPort(m === "implicit" ? "990" : "21");
                      }}
                      className="px-3 py-1.5 rounded-lg border outline-none text-sm"
                      style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
                    >
                      <option value="explicit">{dict.siteModal.ftpsExplicit}</option>
                      <option value="implicit">{dict.siteModal.ftpsImplicit}</option>
                    </select>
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
                  style={inputStyle}
                />
                <button
                  type="button"
                  onClick={async () => {
                    const p = await AppService.pickDirectory(dict.siteModal.defaultLocalDir);
                    if (p) setDefaultLocalDir(p);
                  }}
                  className="px-2.5 py-2 rounded-lg border cursor-pointer shrink-0"
                  style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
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
                style={inputStyle}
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
                style={inputStyle}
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
            className="px-4 py-2 rounded-lg border font-medium cursor-pointer disabled:opacity-50"
            style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
          >
            {testing ? dict.siteModal.testing : dict.siteModal.testConn}
          </button>
          <div className="flex items-center gap-2.5">
            <button
              type="button"
              onClick={closeSiteModal}
              className="px-4 py-2 rounded-lg border font-medium cursor-pointer"
              style={{ borderColor: "var(--border-color)" }}
            >
              {dict.common.cancel}
            </button>
            <button
              type="submit"
              disabled={saving || !host.trim()}
              className="px-5 py-2 rounded-lg text-white font-medium cursor-pointer disabled:opacity-50"
              style={{ backgroundColor: "var(--primary)" }}
            >
              {dict.common.save}
            </button>
          </div>
        </div>
      </form>
    </div>
  );
};
