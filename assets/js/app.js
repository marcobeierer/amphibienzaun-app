import htmx from "htmx.org";

window.htmx = htmx;

const OFFLINE_REPORTS_KEY = "offline-report-queue-v1";
const REPORT_FORM_DRAFT_KEY = "report-form-draft-v1";
const REPORTER_NAME_KEY = "reporter-name-v1";
const DRAFT_TIMEZONE = "Europe/Zurich";
let offlineUploadStatus = null;

if ("serviceWorker" in navigator) {
  window.addEventListener("load", () => {
    navigator.serviceWorker.register("/service-worker.js").catch(() => {});
  });
}

document.body.addEventListener("htmx:beforeRequest", () => {
  document.body.classList.add("cursor-progress");
});

document.body.addEventListener("htmx:afterRequest", () => {
  document.body.classList.remove("cursor-progress");
});

function readOfflineReports() {
  try {
    const raw = window.localStorage.getItem(OFFLINE_REPORTS_KEY);
    if (!raw) return [];

    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? parsed : [];
  } catch {
    return [];
  }
}

function writeOfflineReports(reports) {
  window.localStorage.setItem(OFFLINE_REPORTS_KEY, JSON.stringify(reports));
}

function getZurichDayStamp(date = new Date()) {
  const parts = new Intl.DateTimeFormat("en-CA", {
    timeZone: DRAFT_TIMEZONE,
    year: "numeric",
    month: "2-digit",
    day: "2-digit"
  }).formatToParts(date);

  const year = parts.find((part) => part.type === "year")?.value;
  const month = parts.find((part) => part.type === "month")?.value;
  const day = parts.find((part) => part.type === "day")?.value;

  if (!year || !month || !day) return "";
  return `${year}-${month}-${day}`;
}

function clearReportFormDraft() {
  window.localStorage.removeItem(REPORT_FORM_DRAFT_KEY);
}

function readReporterName() {
  const value = window.localStorage.getItem(REPORTER_NAME_KEY);
  if (!value) return "";
  return value.trim();
}

function writeReporterName(value) {
  const normalized = (value || "").trim();
  if (!normalized) {
    window.localStorage.removeItem(REPORTER_NAME_KEY);
    return;
  }

  window.localStorage.setItem(REPORTER_NAME_KEY, normalized);
}

function applyStoredReporterName(form) {
  const reporterField = form.querySelector("#reporter_name");
  if (!reporterField) return;

  const reporterName = readReporterName();
  if (!reporterName) return;

  reporterField.value = reporterName;
}

function saveReportFormDraft(form) {
  const draft = {
    payload: new URLSearchParams(new FormData(form)).toString(),
    savedAt: new Date().toISOString(),
    dayStamp: getZurichDayStamp()
  };

  window.localStorage.setItem(REPORT_FORM_DRAFT_KEY, JSON.stringify(draft));
}

function readReportFormDraft() {
  try {
    const raw = window.localStorage.getItem(REPORT_FORM_DRAFT_KEY);
    if (!raw) return null;

    const parsed = JSON.parse(raw);
    if (!parsed || typeof parsed !== "object") {
      clearReportFormDraft();
      return null;
    }

    if (parsed.dayStamp !== getZurichDayStamp()) {
      clearReportFormDraft();
      return null;
    }

    if (typeof parsed.payload !== "string") {
      clearReportFormDraft();
      return null;
    }

    return parsed;
  } catch {
    clearReportFormDraft();
    return null;
  }
}

function restoreReportFormDraft(form) {
  const draft = readReportFormDraft();
  if (!draft) return;

  const values = new URLSearchParams(draft.payload);
  values.forEach((value, key) => {
    const field = form.elements.namedItem(key);
    if (!field) return;

    if (typeof RadioNodeList !== "undefined" && field instanceof RadioNodeList) {
      field.value = value;
      return;
    }

    if ("value" in field) {
      field.value = value;
    }
  });
}

function bindReportFormDraftPersistence() {
  const form = document.querySelector("#report-form");
  if (!form || form.dataset.draftBound === "1") return;

  form.dataset.draftBound = "1";
  restoreReportFormDraft(form);
  applyStoredReporterName(form);

  const saveDraft = () => {
    saveReportFormDraft(form);
  };

  form.addEventListener("input", saveDraft);
  form.addEventListener("change", saveDraft);

  const reporterField = form.querySelector("#reporter_name");
  if (reporterField) {
    const persistReporterName = () => {
      writeReporterName(reporterField.value);
    };

    reporterField.addEventListener("input", persistReporterName);
    reporterField.addEventListener("change", persistReporterName);
  }
}

function bindReportFormResetButton() {
  const form = document.querySelector("#report-form");
  if (!form || form.dataset.resetBound === "1") return;

  const button = form.querySelector("[data-report-reset-button]");
  if (!button) return;

  form.dataset.resetBound = "1";
  button.addEventListener("click", () => {
    const confirmed = window.confirm("Möchtest du das Formular wirklich zurücksetzen? Alle ungespeicherten Eingaben gehen verloren.");
    if (!confirmed) return;

    form.reset();
    clearReportFormDraft();
    applyStoredReporterName(form);

    const response = document.querySelector("#report-response");
    if (response) {
      response.innerHTML = "";
    }
  });
}

function saveReportOffline(form) {
  const reports = readOfflineReports();
  const id = window.crypto?.randomUUID?.() || `${Date.now()}-${Math.random()}`;
  const payload = new URLSearchParams(new FormData(form)).toString();

  reports.push({
    id,
    payload,
    reportDate: form.querySelector("#report_date")?.value || "",
    reportTime: form.querySelector("#report_time")?.value || "",
    reporterName: form.querySelector("#reporter_name")?.value || "",
    period: form.querySelector("#period")?.value || "",
    savedAt: new Date().toISOString()
  });

  writeOfflineReports(reports);
}

function replaceReportFormWithOfflineSaved() {
  const container = document.querySelector("#report-form-container");
  if (!container) return;

  container.innerHTML =
    '<section class="rounded-xl border border-amber-300 bg-amber-50 p-4"><h2 class="font-serif text-xl font-semibold text-amber-900">Meldung lokal gespeichert</h2><p class="mt-1 text-sm text-amber-800">Die Meldung wurde wegen fehlender Internetverbindung nicht hochgeladen und ist in der Liste \"Nicht hochgeladene Meldungen\" verfügbar.</p><a class="btn-primary mt-3" href="/">Neue Meldung erfassen</a></section>';
}

function renderOfflineUploadMessage() {
  const target = document.querySelector("#offline-upload-message");
  if (!target) return;

  if (!offlineUploadStatus || !offlineUploadStatus.text) {
    target.innerHTML = "";
    return;
  }

  const style =
    offlineUploadStatus.kind === "error"
      ? "rounded-lg border border-rose-300 bg-rose-50 px-3 py-2 text-sm text-rose-700"
      : "rounded-lg border border-emerald-300 bg-emerald-50 px-3 py-2 text-sm text-emerald-800";

  target.innerHTML = `<div class="${style}">${offlineUploadStatus.text}</div>`;
}

function setOfflineUploadMessage(kind, text) {
  offlineUploadStatus = { kind, text };
  renderOfflineUploadMessage();
}

function formatSavedAt(value) {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "";

  return new Intl.DateTimeFormat("de-CH", {
    dateStyle: "short",
    timeStyle: "short"
  }).format(date);
}

function renderOfflineReports() {
  const section = document.querySelector("#offline-upload-section");
  const list = document.querySelector("#offline-upload-list");
  const template = document.querySelector("#offline-upload-item-template");
  if (!section || !list || !template) return;

  renderOfflineUploadMessage();

  const reports = readOfflineReports();
  list.innerHTML = "";

  if (!reports.length) {
    const hasMessage = Boolean(offlineUploadStatus?.text?.trim());
    if (hasMessage) {
      section.classList.remove("hidden");
      list.innerHTML =
        '<li class="rounded-xl border border-stone-200 bg-white p-3 text-sm text-stone-600">Alle lokal gespeicherten Meldungen wurden hochgeladen.</li>';
      return;
    }

    section.classList.add("hidden");
    return;
  }

  section.classList.remove("hidden");
  reports.forEach((report) => {
    const fragment = template.content.cloneNode(true);
    const item = fragment.querySelector("li");
    const label = fragment.querySelector("[data-offline-label]");
    const created = fragment.querySelector("[data-offline-created]");
    const button = fragment.querySelector("[data-offline-upload-button]");

    const reporter = report.reporterName || "Unbekannte Person";
    const reportDateTime = [report.reportDate, report.reportTime].filter(Boolean).join(" ");
    const period = report.period ? ` (${report.period})` : "";

    if (label) {
      label.textContent = `${reportDateTime} - ${reporter}${period}`;
    }

    if (created) {
      created.textContent = `Lokal gespeichert am ${formatSavedAt(report.savedAt)}`;
    }

    if (button) {
      button.dataset.offlineUploadId = report.id;
    }

    if (item) {
      item.dataset.offlineReportId = report.id;
    }

    list.appendChild(fragment);
  });
}

function removeOfflineReport(id) {
  const reports = readOfflineReports().filter((report) => report.id !== id);
  writeOfflineReports(reports);
}

async function uploadOfflineReport(id, button) {
  if (!navigator.onLine) {
    setOfflineUploadMessage("error", "Du bist noch offline. Bitte versuche es erneut, sobald du Internet hast.");
    return;
  }

  const report = readOfflineReports().find((entry) => entry.id === id);
  if (!report) {
    setOfflineUploadMessage("success", "Meldung wurde bereits hochgeladen.");
    renderOfflineReports();
    return;
  }

  const previousLabel = button.textContent;
  button.disabled = true;
  button.textContent = "Lade hoch...";

  try {
    const response = await fetch("/reports", {
      method: "POST",
      headers: {
        "Content-Type": "application/x-www-form-urlencoded",
        "X-Offline-Sync": "1"
      },
      credentials: "same-origin",
      body: report.payload
    });

    if (!response.ok) {
      setOfflineUploadMessage("error", "Upload fehlgeschlagen. Bitte kontrolliere die Angaben und versuche es erneut.");
      return;
    }

    removeOfflineReport(id);
    setOfflineUploadMessage("success", "Meldung wurde hochgeladen.");
    renderOfflineReports();
  } catch {
    setOfflineUploadMessage("error", "Upload fehlgeschlagen. Bitte versuche es erneut.");
  } finally {
    button.disabled = false;
    button.textContent = previousLabel;
  }
}

function queueReportAndShowOfflineState(form) {
  clearReportFormDraft();
  saveReportOffline(form);
  replaceReportFormWithOfflineSaved();
  renderOfflineReports();
}

function bindReportFormOfflineSubmit() {
  const form = document.querySelector("#report-form");
  if (!form || form.dataset.offlineBound === "1") return;

  form.dataset.offlineBound = "1";
  form.addEventListener("submit", () => {
    delete form.dataset.offlineQueued;
  });

  form.addEventListener(
    "submit",
    (event) => {
      if (navigator.onLine) return;

      event.preventDefault();
      event.stopPropagation();

      form.dataset.offlineQueued = "1";
      queueReportAndShowOfflineState(form);
    },
    true
  );
}

document.body.addEventListener("htmx:sendError", (event) => {
  const form = event.detail?.elt;
  if (!form || form.id !== "report-form") return;
  if (form.dataset.offlineQueued === "1") return;

  form.dataset.offlineQueued = "1";
  queueReportAndShowOfflineState(form);
});

document.body.addEventListener("htmx:afterRequest", (event) => {
  const detail = event.detail || {};
  const sourceElement = detail.elt;
  const requestElement = detail.requestConfig?.elt;
  const requestPathRaw = detail.requestConfig?.path || detail.pathInfo?.requestPath || "";
  let requestPath = requestPathRaw;
  try {
    requestPath = new URL(requestPathRaw, window.location.origin).pathname;
  } catch {
    requestPath = requestPathRaw;
  }
  const statusCode = detail.xhr?.status || 0;
  const isReportSubmit =
    sourceElement?.id === "report-form" ||
    requestElement?.id === "report-form" ||
    sourceElement?.closest?.("#report-form") != null ||
    requestElement?.closest?.("#report-form") != null ||
    requestPath.endsWith("/reports");

  if (!isReportSubmit) return;
  if (statusCode < 200 || statusCode >= 300) return;

  clearReportFormDraft();
});

document.body.addEventListener("htmx:afterSwap", (event) => {
  const target = event.detail?.target;
  if (!target || target.id !== "report-form-container") return;
  if (target.querySelector("#report-form")) return;

  clearReportFormDraft();
});

document.addEventListener("click", (event) => {
  const button = event.target.closest("[data-offline-upload-id]");
  if (!button) return;

  event.preventDefault();
  uploadOfflineReport(button.dataset.offlineUploadId, button);
});

window.addEventListener("online", renderOfflineReports);
window.addEventListener("offline", renderOfflineReports);

function initOfflineSupport() {
  bindReportFormDraftPersistence();
  bindReportFormResetButton();
  bindReportFormOfflineSubmit();
  renderOfflineReports();
}

function initTrendTooltips(root = document) {
  const charts = root.querySelectorAll ? root.querySelectorAll("[data-trend-chart]") : [];
  charts.forEach((chart) => {
    if (chart.dataset.tooltipBound === "1") return;

    const tooltip = chart.querySelector("[data-trend-tooltip]");
    if (!tooltip) return;

    const hideTooltip = () => {
      tooltip.classList.add("hidden");
    };

    const positionTooltip = (x, y) => {
      const rect = chart.getBoundingClientRect();
      const offsetX = x - rect.left + 12;
      const offsetY = y - rect.top - 12;
      const maxLeft = Math.max(4, rect.width - tooltip.offsetWidth - 4);
      const left = Math.min(maxLeft, Math.max(4, offsetX));
      const top = Math.max(4, offsetY - tooltip.offsetHeight);
      tooltip.style.left = `${left}px`;
      tooltip.style.top = `${top}px`;
    };

    const showTooltip = (point, x, y) => {
      const species = point.dataset.species || "";
      const date = point.dataset.date || "";
      const value = point.dataset.value || "0";
      tooltip.textContent = `${species} - ${date}: ${value}`;
      tooltip.classList.remove("hidden");
      positionTooltip(x, y);
    };

    chart.addEventListener("pointermove", (event) => {
      const point = event.target.closest("[data-chart-point]");
      if (!point || !chart.contains(point)) {
        hideTooltip();
        return;
      }
      showTooltip(point, event.clientX, event.clientY);
    });

    chart.addEventListener("pointerleave", hideTooltip);

    chart.addEventListener("focusin", (event) => {
      const point = event.target.closest("[data-chart-point]");
      if (!point || !chart.contains(point)) return;

      const rect = point.getBoundingClientRect();
      showTooltip(point, rect.left + rect.width / 2, rect.top);
    });

    chart.addEventListener("focusout", hideTooltip);
    chart.dataset.tooltipBound = "1";
  });
}

htmx.onLoad(initOfflineSupport);
htmx.onLoad(initTrendTooltips);
initOfflineSupport();
initTrendTooltips();

const snackbar = document.querySelector(".snackbar");
if (snackbar) {
  window.setTimeout(() => {
    snackbar.classList.add("snackbar-hide");
    window.setTimeout(() => {
      snackbar.remove();
    }, 240);
  }, 5000);
}
