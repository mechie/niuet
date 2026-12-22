// The English page, the site's default and its 404 page, turns to the
// browser's language unless one was picked here. A deep link goes along
// as ?to=. It runs before the page draws.
"use strict";
(() => {
  const here = document.documentElement.lang;
  const other = document.querySelector("link[hreflang]");
  let picked = null;
  try { picked = sessionStorage.getItem("niuet-lang"); } catch {}
  const want = picked ?? navigator.languages.map((l) => l.slice(0, 2).toLowerCase()).find((l) => l === here || l === other.hreflang);
  if (want !== other.hreflang) return;
  const to = location.pathname + location.search;
  const deep = !["/", "/index.html", "/404.html"].includes(location.pathname);
  location.replace(other.href + (deep ? "?to=" + encodeURIComponent(to) : ""));
})();
