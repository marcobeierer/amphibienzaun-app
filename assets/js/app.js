import htmx from "htmx.org";

window.htmx = htmx;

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
