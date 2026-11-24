package routeexec

// Virtual timers run inside the VM and share its wall-clock deadline. No Go
// goroutine calls JavaScript, no sleeps occur, intervals are never unbounded.
// Exceeding the callback cap is an explicit error, not a silently dropped route.
const timerPrelude = `
var __timerClock = 0, __timerID = 0, __timerQueue = [], __timerCallbacks=0, __timerStopReason="not_started",__runningTimer=null,__runningTimerCanceled=false,__lastTimerFunction=null,__lastTimerAt=-1,__lastTimerArgs=[];
// Recurrence alone is not evidence of a background poll: closure state may
// produce another page. Yield repeated work only while real response input is
// missing; the caller can resume it after that input arrives.
function __timerWithinWindow(t){return t.at<=__timerWindowMS||(t.extendable&&t.at<=__timerMaxMS);}
function __timerRunnable(t){
  if(!__timerWithinWindow(t)||(t.recurring&&typeof __pendingFetchReads==="number"&&__pendingFetchReads>0))return false;
  // Repeated work with no new request/input must not exhaust the callback
  // allowance before an independent finite task gets an execution turn.
  return !t.recurring||t.extendable||!__timerQueue.some(other=>!other.recurring&&__timerWithinWindow(other));
}
function __runnableTimers(){return __timerQueue.filter(__timerRunnable);}
function __timerLimit(message){__timerStopReason="task_limit";if(typeof __reportTaskLimit==="function")__reportTaskLimit();throw new Error(message);}
globalThis.setTimeout = function (fn, delay) {
  if (typeof fn !== "function") throw new TypeError("timer callback must be a function");
  if (__timerQueue.length >= 128) __timerLimit("timer queue limit reached");
  var args = Array.prototype.slice.call(arguments, 2);
  var id = ++__timerID;
  var wait=Math.max(0, Number(delay) || 0);
  var previous=__runningTimer?__runningTimer.args:__lastTimerArgs;
  var sameArgs=previous.length===args.length&&previous.every((arg,i)=>Object.is(arg,args[i]));
  var recurring=wait>0&&sameArgs&&((__runningTimer&&__runningTimer.fn===fn)||(__lastTimerFunction===fn&&__lastTimerAt===__timerClock));
  __timerQueue.push({id:id, at:__timerClock + wait, fn:fn, args:args, repeat:0,recurring:recurring,extendable:__timerProgressClock===__timerClock,origin:typeof __captureTimerOrigins!=="undefined"&&__captureTimerOrigins?String(new Error().stack).slice(0,2048):""});
  return id;
};
globalThis.clearTimeout = function (id) {
  if(__runningTimer&&__runningTimer.id===id)__runningTimerCanceled=true;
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
globalThis.clearInterval=globalThis.clearTimeout;
window.clearTimeout = window.clearInterval = self.clearTimeout = self.clearInterval = globalThis.clearTimeout;
// Frame callbacks use the same bounded task queue, without claiming rendering.
globalThis.requestAnimationFrame=function(callback){if(typeof callback!=="function")throw new TypeError("frame callback must be a function");return setTimeout(()=>callback(performance.now()),16);};
globalThis.cancelAnimationFrame=function(id){clearTimeout(id);};
window.requestAnimationFrame=self.requestAnimationFrame=globalThis.requestAnimationFrame;
window.cancelAnimationFrame=self.cancelAnimationFrame=globalThis.cancelAnimationFrame;
function __runNextTimer() {
  if (__timerQueue.length) {
    __timerQueue.sort(function(a,b) { return a.at-b.at || a.id-b.id; });
    if (__timerCallbacks >= 128) __timerLimit("timer callback limit reached");
    var index=__timerQueue.findIndex(__timerRunnable);
    if(index<0)return;
    var t = __timerQueue.splice(index,1)[0];
    __timerCallbacks++;__timerStopReason="running";__runningTimer=t;__runningTimerCanceled=false;
    __timerClock = Math.max(__timerClock,t.at);
    try{t.fn.apply(window, t.args);}finally{
      if (t.repeat && !__runningTimerCanceled) { t.at += t.repeat; t.recurring=true; t.extendable=__timerProgressClock===__timerClock; __timerQueue.push(t); }
      __lastTimerFunction=t.fn;__lastTimerAt=__timerClock;__lastTimerArgs=t.args;
      __runningTimer=null;
    }
  }
}
`
