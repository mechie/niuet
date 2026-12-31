// The landing page: its button downloads the app and opens it at the page
// that was asked for.
"use strict";
(() => {
  // A deep link comes as the page's own path, or as ?to= from the other
  // language's page. It only ever opens on this site: a leading "//host",
  // before or after the URL's dots are resolved, would leave it.
  const landing = ["/", "/index.html", "/404.html", "/ca.html"];
  const asked = new URLSearchParams(location.search).get("to") ?? location.pathname + location.search;
  let go = "/";
  try {
    const target = new URL("/" + asked.replace(/^[/\\]+/, ""), location.origin);
    const path = "/" + target.pathname.replace(/^\/+/, "");
    if (target.origin === location.origin && !landing.includes(path)) go = path + target.search;
  } catch {}

  const other = document.querySelector("[data-lang]");
  if (go !== "/") other.href += "?to=" + encodeURIComponent(go);
  other.addEventListener("click", () => {
    try { sessionStorage.setItem("niuet-lang", other.dataset.lang); } catch {}
  });

  const button = document.querySelector("[data-open]"), label = button.querySelector("span"), open = label.textContent;
  const status = document.querySelector("[data-status]"), failed = document.querySelector("[data-failed]");
  // say puts text on the button, and has a screen reader say it, once.
  const say = (text) => {
    if (label.textContent !== text) label.textContent = status.textContent = text;
  };
  const progress = (part) => {
    if (!button.disabled) return;
    say(part < 1 ? button.dataset.downloading : button.dataset.starting);
    button.style.setProperty("--downloaded", part);
  };
  navigator.serviceWorker?.addEventListener("message", (e) => {
    if (typeof e.data?.downloaded === "number") progress(e.data.downloaded);
  });
  navigator.serviceWorker?.startMessages();

  // Installing the worker downloads the app, and it's there once the app
  // answers. A worker whose install failed turns redundant; one whose app
  // didn't start still activates.
  const install = async () => {
    const reg = await navigator.serviceWorker.register("/sw.js", { updateViaCache: "none" });
    const w = reg.installing ?? reg.waiting ?? reg.active;
    await new Promise((resolve, reject) => {
      const look = () => {
        if (w.state === "activated") resolve();
        else if (w.state === "redundant") reject(new Error("the demo didn't start"));
      };
      w.addEventListener("statechange", look);
      look();
    });
    if (!navigator.serviceWorker.controller) {
      await new Promise((resolve) => {
        navigator.serviceWorker.addEventListener("controllerchange", resolve, { once: true });
        w.postMessage("claim");
      });
    }
    const res = await fetch("/healthz", { cache: "no-store" });
    if (!res.ok) throw new Error("the demo didn't start");
  };
  button.addEventListener("click", () => {
    button.disabled = true;
    failed.hidden = true;
    document.cookie = "demo-lang=" + document.documentElement.lang + "; Path=/; Max-Age=31536000; SameSite=Strict"; // for sw.js
    progress(0);
    install().then(() => location.assign(go), () => {
      button.disabled = false;
      label.textContent = open;
      status.textContent = "";
      failed.hidden = false;
    });
  });
})();
