const STORAGE_KEY = "opencode_cloud_config_v1";

const elements = {
  toggleSettingsBtn: document.getElementById("toggle-settings-btn"),
  settingsDrawer: document.getElementById("settings-drawer"),
  settingsForm: document.getElementById("settings-form"),
  workerUrlInput: document.getElementById("worker-url-input"),
  accessPasswordInput: document.getElementById("access-password-input"),
  clearSettingsBtn: document.getElementById("clear-settings-btn"),
  refreshStatusBtn: document.getElementById("refresh-status-btn"),
  spaceStatusBadge: document.getElementById("space-status-badge"),
  opencodeStatusBadge: document.getElementById("opencode-status-badge"),
  statusMeta: document.getElementById("status-meta"),
  openOpencodeBtn: document.getElementById("open-opencode-btn"),
  syncGdriveBtn: document.getElementById("sync-gdrive-btn"),
  copyTermuxBtn: document.getElementById("copy-termux-btn"),
  syncOutputWrap: document.getElementById("sync-output-wrap"),
  syncStatusPill: document.getElementById("sync-status-pill"),
  syncOutput: document.getElementById("sync-output"),
};

function loadConfig() {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return { workerUrl: "", accessPassword: "" };
    const parsed = JSON.parse(raw);
    return {
      workerUrl: normalizeUrl(parsed.workerUrl || ""),
      accessPassword: parsed.accessPassword || "",
    };
  } catch {
    return { workerUrl: "", accessPassword: "" };
  }
}

function saveConfig(workerUrl, accessPassword) {
  const clean = {
    workerUrl: normalizeUrl(workerUrl),
    accessPassword,
  };
  localStorage.setItem(STORAGE_KEY, JSON.stringify(clean));
  return clean;
}

function clearConfig() {
  localStorage.removeItem(STORAGE_KEY);
}

function normalizeUrl(url) {
  return url.trim().replace(/\/+$/, "");
}

function setDrawerOpen(open) {
  elements.settingsDrawer.classList.toggle("hidden", !open);
  elements.toggleSettingsBtn.setAttribute("aria-expanded", String(open));
}

function setBadge(el, text, variant) {
  el.textContent = text;
  el.className = `badge badge-${variant}`;
}

function requireConfig() {
  const cfg = loadConfig();
  if (!cfg.workerUrl || !cfg.accessPassword) {
    setDrawerOpen(true);
    elements.statusMeta.textContent = "Please save your Worker URL and Access Password first.";
    return null;
  }
  return cfg;
}

async function checkHealth() {
  const cfg = requireConfig();
  if (!cfg) return;

  elements.refreshStatusBtn.disabled = true;
  setBadge(elements.spaceStatusBadge, "Checking...", "warn");
  setBadge(elements.opencodeStatusBadge, "Checking...", "warn");

  try {
    const resp = await fetch(`${cfg.workerUrl}/_control/health`, {
      method: "GET",
      headers: {
        Authorization: `Bearer ${cfg.accessPassword}`,
      },
    });

    if (resp.status === 401) {
      setBadge(elements.spaceStatusBadge, "Auth Error", "err");
      setBadge(elements.opencodeStatusBadge, "Unknown", "muted");
      elements.statusMeta.textContent = "Unauthorized (401) — check your Access Password.";
      return;
    }

    const data = await resp.json().catch(() => ({}));
    if (resp.ok && data.status === "ok") {
      setBadge(elements.spaceStatusBadge, "Awake", "ok");
      if (data.opencode_up) {
        setBadge(elements.opencodeStatusBadge, "Ready", "ok");
      } else {
        setBadge(elements.opencodeStatusBadge, "Starting / Down", "warn");
      }
      elements.statusMeta.textContent = `Last checked at ${new Date().toLocaleTimeString()}`;
    } else {
      setBadge(elements.spaceStatusBadge, "Sleeping / Waking", "warn");
      setBadge(elements.opencodeStatusBadge, "Unavailable", "err");
      elements.statusMeta.textContent = `Upstream returned HTTP ${resp.status}. Retry in a few seconds.`;
    }
  } catch (err) {
    setBadge(elements.spaceStatusBadge, "Unreachable", "err");
    setBadge(elements.opencodeStatusBadge, "Unknown", "muted");
    elements.statusMeta.textContent = `Network error: ${err.message || err}`;
  } finally {
    elements.refreshStatusBtn.disabled = false;
  }
}

async function triggerSync() {
  const cfg = requireConfig();
  if (!cfg) return;

  elements.syncGdriveBtn.disabled = true;
  elements.syncOutputWrap.classList.remove("hidden");
  setBadge(elements.syncStatusPill, "Syncing...", "warn");
  elements.syncOutput.textContent = "Running backup on HF Space...";

  try {
    const resp = await fetch(`${cfg.workerUrl}/_control/sync`, {
      method: "POST",
      headers: {
        Authorization: `Bearer ${cfg.accessPassword}`,
      },
    });
    const data = await resp.json().catch(() => ({}));

    if (resp.ok && data.ok) {
      setBadge(elements.syncStatusPill, "Success", "ok");
    } else {
      setBadge(elements.syncStatusPill, `Failed (${resp.status})`, "err");
    }

    const parts = [];
    if (data.stdout) parts.push(data.stdout.trim());
    if (data.stderr) parts.push(`[stderr]\n${data.stderr.trim()}`);
    if (!parts.length) parts.push(JSON.stringify(data, null, 2));
    elements.syncOutput.textContent = parts.join("\n\n");
  } catch (err) {
    setBadge(elements.syncStatusPill, "Error", "err");
    elements.syncOutput.textContent = `Request failed: ${err.message || err}`;
  } finally {
    elements.syncGdriveBtn.disabled = false;
  }
}

async function copyTermuxCommand() {
  const cfg = requireConfig();
  if (!cfg) return;

  const cmd = `OPENCODE_SERVER_PASSWORD=${cfg.accessPassword} opencode attach ${cfg.workerUrl}`;
  try {
    await navigator.clipboard.writeText(cmd);
    const original = elements.copyTermuxBtn.textContent;
    elements.copyTermuxBtn.textContent = "Copied Termux Command!";
    setTimeout(() => {
      elements.copyTermuxBtn.textContent = original;
    }, 1800);
  } catch {
    window.prompt("Copy this Termux command:", cmd);
  }
}

elements.toggleSettingsBtn.addEventListener("click", () => {
  const isHidden = elements.settingsDrawer.classList.contains("hidden");
  setDrawerOpen(isHidden);
});

elements.settingsForm.addEventListener("submit", (event) => {
  event.preventDefault();
  saveConfig(elements.workerUrlInput.value, elements.accessPasswordInput.value);
  setDrawerOpen(false);
  checkHealth();
});

elements.clearSettingsBtn.addEventListener("click", () => {
  clearConfig();
  elements.workerUrlInput.value = "";
  elements.accessPasswordInput.value = "";
  setBadge(elements.spaceStatusBadge, "Not Checked", "muted");
  setBadge(elements.opencodeStatusBadge, "Unknown", "muted");
  elements.statusMeta.textContent = "Settings cleared.";
});

elements.refreshStatusBtn.addEventListener("click", checkHealth);

elements.openOpencodeBtn.addEventListener("click", () => {
  const cfg = requireConfig();
  if (!cfg) return;
  window.open(cfg.workerUrl, "_blank", "noopener,noreferrer");
});

elements.syncGdriveBtn.addEventListener("click", triggerSync);
elements.copyTermuxBtn.addEventListener("click", copyTermuxCommand);

(function init() {
  const cfg = loadConfig();
  elements.workerUrlInput.value = cfg.workerUrl;
  elements.accessPasswordInput.value = cfg.accessPassword;

  if (!cfg.workerUrl || !cfg.accessPassword) {
    setDrawerOpen(true);
  } else {
    checkHealth();
  }
})();
