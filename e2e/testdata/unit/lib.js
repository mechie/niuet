"use strict";
// What the tests in this folder are written with. unit_test.go runs each
// by name.
const tests = {};
const test = (name, f) => { tests[name] = f; };
const equal = (got, want, what) => {
  const g = JSON.stringify(got), w = JSON.stringify(want);
  if (g !== w) throw new Error(`${what}: got ${g}, want ${w}`);
};
const run = (name) => tests[name]().then(() => "", (e) => String(e && e.stack || e));
// A moment for whatever is ready to go on.
const settle = () => new Promise((done) => setTimeout(done, 20));
// later is a promise to settle by hand.
const later = () => {
  let done;
  const p = new Promise((d) => { done = d; });
  return Object.assign(p, { done });
};
