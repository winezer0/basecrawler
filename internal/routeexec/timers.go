package routeexec

// Virtual timers run inside the VM and share its wall-clock deadline. No Go
// goroutine calls JavaScript, no sleeps occur, intervals are never unbounded.
// Exceeding the callback cap is an explicit error, not a silently dropped route.
const timerPrelude = `
var __timerClock = 0, __timerID = 0, __timerQueue = [];
globalThis.setTimeout = function (fn, delay) {
  if (typeof fn !== "function") throw new TypeError("timer callback must be a function");
  if (__timerQueue.length >= 128) throw new Error("timer queue limit reached");
  var args = Array.prototype.slice.call(arguments, 2);
  var id = ++__timerID;
  __timerQueue.push({id:id, at:__timerClock + Math.max(0, Number(delay) || 0), fn:fn, args:args, repeat:0,origin:typeof __captureTimerOrigins!=="undefined"&&__captureTimerOrigins?String(new Error().stack).slice(0,2048):""});
  return id;
};
globalThis.clearTimeout = function (id) {
  __timerQueue = __timerQueue.filter(function (t) { return t.id !== id; });
};
globalThis.setInterval = function (fn, delay) {
  var id = setTimeout.apply(null, arguments);
  __timerQueue[__timerQueue.length-1].repeat = Math.max(1, Number(delay) || 1);
  return id;
};
globalThis.clearInterval = globalThis.clearTimeout;
window.setTimeout = self.setTimeout = globalThis.setTimeout;
window.clearTimeout = self.clearTimeout = globalThis.clearTimeout;
window.setInterval = self.setInterval = globalThis.setInterval;
window.clearInterval = self.clearInterval = globalThis.clearInterval;
var __canceledTimers = {};
var __clearTimer = globalThis.clearTimeout;
globalThis.clearTimeout = globalThis.clearInterval = function (id) { __canceledTimers[id] = true; __clearTimer(id); };
window.clearTimeout = window.clearInterval = self.clearTimeout = self.clearInterval = globalThis.clearTimeout;
function __flushTimers() {
  var count = 0;
  while (__timerQueue.length) {
    __timerQueue.sort(function(a,b) { return a.at-b.at || a.id-b.id; });
    if (++count > 128) throw new Error("timer callback limit reached");
    var t = __timerQueue.shift();
    if (__canceledTimers[t.id]) continue;
    __timerClock = t.at;
    t.fn.apply(window, t.args);
    if (t.repeat && !__canceledTimers[t.id]) { t.at += t.repeat; __timerQueue.push(t); }
  }
}
`
