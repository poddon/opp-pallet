"use strict";

const studentPath = "/api/student/";
const studentGroup = $("studentGroup");
const studentTest = $("studentTest");
const storeKey = "opp.currentAttempt";
let consentVersion = "";
let current = null;
let position = 0;
let secondsUntil = 0;
let lastStatus = "";
let pending = false;
let flaggedDuringRequest = false;
let nextPoll = 0;
let testCounts = new Map();


const whoKey = "opp.currentStudent";
let alarmPending = false;
let ac;
let sirenOutput;
let speechTimers = [];
function audio() {
  if (!ac) ac = new (window.AudioContext || window.webkitAudioContext)();
  if (ac.state === "suspended") ac.resume();
  return ac;
}

// Клаксон, сирена и голос из прежней версии теста.
function siren() {
  const c = audio();
  const t0 = c.currentTime, dur = 9, end = t0 + dur;
  const master = c.createGain();
  master.gain.setValueAtTime(0.0001, t0);
  master.gain.exponentialRampToValueAtTime(0.95, t0 + 0.04);
  master.gain.setValueAtTime(0.95, end - 0.5);
  master.gain.exponentialRampToValueAtTime(0.0001, end);
  master.connect(c.destination);
  sirenOutput = master;

  const horn = c.createOscillator(); horn.type = "square";
  const horn2 = c.createOscillator(); horn2.type = "square";
  horn.frequency.setValueAtTime(98, t0); horn2.frequency.setValueAtTime(196, t0);
  const hg = c.createGain(); hg.gain.setValueAtTime(0.0001, t0);
  hg.gain.exponentialRampToValueAtTime(0.38, t0 + 0.02);
  hg.gain.exponentialRampToValueAtTime(0.0001, t0 + 0.55);
  horn.connect(hg); horn2.connect(hg); hg.connect(master);
  horn.start(t0); horn2.start(t0); horn.stop(t0 + 0.6); horn2.stop(t0 + 0.6);

  const lo = c.createOscillator(); lo.type = "square";
  const hi = c.createOscillator(); hi.type = "square";
  const lg = c.createGain(); const hg2 = c.createGain();
  lg.gain.value = 0.0001; hg2.gain.value = 0.0001;
  lo.connect(lg); hi.connect(hg2); lg.connect(master); hg2.connect(master);
  lo.frequency.value = 392; hi.frequency.value = 523.25;
  let onHi = true;
  for (let t = t0 + 0.45; t < end - 0.2; t += 0.32) {
    if (onHi) {
      hg2.gain.setValueAtTime(0.0001, t); hg2.gain.linearRampToValueAtTime(0.28, t + 0.02);
      hg2.gain.setValueAtTime(0.28, t + 0.26); hg2.gain.exponentialRampToValueAtTime(0.0001, t + 0.31);
      lg.gain.setValueAtTime(0.0001, t);
    } else {
      lg.gain.setValueAtTime(0.0001, t); lg.gain.linearRampToValueAtTime(0.3, t + 0.02);
      lg.gain.setValueAtTime(0.3, t + 0.26); lg.gain.exponentialRampToValueAtTime(0.0001, t + 0.31);
      hg2.gain.setValueAtTime(0.0001, t);
    }
    onHi = !onHi;
  }
  lo.start(t0); hi.start(t0); lo.stop(end); hi.stop(end);

  const bell = c.createOscillator(); bell.type = "triangle";
  const bg = c.createGain(); bg.gain.value = 0.0001;
  bell.connect(bg); bg.connect(master);
  bell.frequency.value = 1760;
  for (let t = t0 + 0.2; t < end - 0.3; t += 0.95) {
    bg.gain.setValueAtTime(0.0001, t);
    bg.gain.linearRampToValueAtTime(0.16, t + 0.01);
    bg.gain.exponentialRampToValueAtTime(0.0001, t + 0.28);
  }
  bell.start(t0); bell.stop(end);

  const nbuf = c.createBuffer(1, Math.ceil(c.sampleRate * dur), c.sampleRate);
  const data = nbuf.getChannelData(0);
  for (let i = 0; i < data.length; i++) data[i] = Math.random() * 2 - 1;
  const noise = c.createBufferSource(); noise.buffer = nbuf;
  const bp = c.createBiquadFilter(); bp.type = "bandpass"; bp.frequency.value = 1400; bp.Q.value = 4;
  const ng = c.createGain(); ng.gain.value = 0.07;
  noise.connect(bp); bp.connect(ng); ng.connect(master);
  noise.start(t0); noise.stop(end);
}
function speak() {
  if (!window.speechSynthesis) return;
  speechSynthesis.cancel();
  const say = (delay) => setTimeout(() => {
    const u = new SpeechSynthesisUtterance("Попытка завершена. Можно начать заново.");
    u.lang = "ru-RU"; u.volume = 1; u.rate = 0.92;
    speechSynthesis.speak(u);
  }, delay);
  speechTimers = [say(400), say(3200)];
}


function alarm() {
  if (document.visibilityState !== "visible") {
    alarmPending = true;
    return;
  }
  alarmPending = false;
  try { siren(); } catch {}
  speak();
}

function showCheat() {
  if (!$("cheat").hidden) return;
  $("cheatwho").textContent = (sessionStorage.getItem(whoKey) || "").toUpperCase();
  $("cheat").hidden = false;
  alarm();
}

function showQuestionCount() {
  $("questionCount").textContent = testCounts.get(studentTest.value) ?? "—";
}

async function loadGroups() {
  try {
    const data = await api(studentPath + "groups");
    consentVersion = data.version;
    $("consentText").textContent = data.consent;
    options(studentGroup, data.groups, "Выберите группу");
    const available = Boolean(data.version && data.groups.length);
    $("entry").hidden = !available;
    $("refreshGroups").hidden = available;
    $("availability").textContent = available ? "" : data.groups.length
      ? "Тест открыт. Дождитесь, пока преподаватель настроит согласие, и обновите список."
      : "Сейчас нет открытых тестов. Обновите список после открытия теста преподавателем.";
    $("message").textContent = "";
    await loadTests();
  } catch (error) {
    $("message").textContent = error.message;
    $("refreshGroups").hidden = false;
  }
}

async function loadTests() {
  const group = studentGroup.value;
  options(studentTest, [], "Выберите тест");
  testCounts = new Map();
  showQuestionCount();
  const testField = $("studentTestField");
  testField.hidden = true;
  studentTest.required = false;
  if (!group) return;
  try {
    const tests = await api(studentPath + "tests?" + new URLSearchParams({group}));
    if (studentGroup.value !== group) return;
    options(studentTest, tests.map(t => ({
      label: t.title + " · " + t.questions + " вопр. · до " + dateFormat.format(new Date(t.closes)) + " МСК",
      value: String(t.id)
    })), tests.length ? "Выберите тест" : "Нет открытых тестов");
    testCounts = new Map(tests.map(t => [String(t.id), t.questions]));
    if (tests.length === 1) {
      studentTest.value = String(tests[0].id);
      showQuestionCount();
    } else {
      testField.hidden = false;
      studentTest.required = true;
    }
  } catch (error) {
    $("message").textContent = error.message;
  }
}

function showAttempt(data) {
  $("registration").hidden = true;
  const live = data.status === "Проходит";
  $("taking").hidden = !live;
  $("finished").hidden = live;
  lastStatus = data.status;
  document.body.classList.toggle("testing", live);
  if (live && !viewBase) rememberView();
  if (!live) viewBase = null;
  if (!live) {
    const flagged = data.status === "СПИСЫВАНИЕ";
    flaggedDuringRequest = false;
    if (flagged) {
      showCheat();
      $("cheatRetry").hidden = false;
    } else {
      hideCheat();
    }
    $("resultTitle").textContent = flagged ? "СПИСАНО" : data.status;
    $("score").textContent = "Верных ответов — " + data.score + " из " + data.total +
      " (" + Math.round(100 * data.score / data.total) + "%)";
    sessionStorage.removeItem(storeKey);
    return;
  }
  secondsUntil = Date.now() + 1000 * data.seconds;
  paintClock();
  if (position === data.position) return;
  position = data.position;
  $("position").textContent = "Вопрос " + position + " из " + data.total;
  $("progress").max = data.total;
  $("progress").value = position;
  $("question").textContent = data.text;
  $("submitAnswer").disabled = true;
  $("choices").replaceChildren(...data.choices.map((text, i) => {
    const label = document.createElement("label");
    label.className = "choice";
    const field = document.createElement("input");
    field.type = "radio";
    field.name = "choice";
    field.value = i;
    label.append(field, document.createTextNode(text));
    return label;
  }));
}

async function send(operation, fields = {}) {
  if (!current || pending) return;
  pending = true;
  $("start").disabled = true;
  $("skip").disabled = true;
  $("submitAnswer").disabled = true;
  try {
    showAttempt(await api(studentPath + "attempt", {...current, operation, ...fields}));
    $("message").textContent = "";
  } catch (error) {
    if (operation === "start" && error.status === 412) {
      $("entry").elements.consent.checked = false;
      await loadGroups();
      $("consentText").closest("details").open = true;
    }
    $("message").textContent = error.message;
    if (error.status === 404 || (operation === "start" && error.status >= 400 && error.status < 500)) {
      current = null;
      sessionStorage.removeItem(storeKey);
    }
  } finally {
    pending = false;
    nextPoll = Date.now() + 4000;
    $("start").disabled = false;
    $("skip").disabled = false;
    $("submitAnswer").disabled = !$("answer").elements.choice?.value;
    if (flaggedDuringRequest && current && lastStatus === "Проходит") {
      flaggedDuringRequest = false;
      void send("flag", {reason: flagReason});
    }
  }
}

function paintClock() {
  const left = Math.max(0, Math.ceil((secondsUntil - Date.now()) / 1000));
  $("timer").textContent = Math.floor(left / 60) + ":" + String(left % 60).padStart(2, "0");
  return left;
}

function formatName(input) {
  input.value = input.value.trim().replace(/\s+/gu, " ").toLowerCase()
    .split(/([ \p{Pd}'’])/u)
    .map(part => part.replace(/\p{L}/u, letter => letter.toUpperCase()))
    .join("");
}

const nameField = $("entry").elements.name;
nameField.addEventListener("blur", () => formatName(nameField));
$("refreshGroups").addEventListener("click", loadGroups);
studentGroup.addEventListener("change", loadTests);
studentTest.addEventListener("change", showQuestionCount);
$("entry").addEventListener("submit", event => {
  event.preventDefault();
  formatName(nameField);
  const form = new FormData(event.currentTarget);
  const assignment = Number(form.get("assignment"));
  if (!assignment) {
    $("message").textContent = "Выберите группу с открытым тестом.";
    return;
  }
  const name = form.get("name");
  try { audio(); } catch {}
  sessionStorage.setItem(whoKey, name + " · " + form.get("group"));
  if (current?.assignment !== assignment) {
    const bytes = crypto.getRandomValues(new Uint8Array(32));
    const token = Array.from(bytes, byte => byte.toString(16).padStart(2, "0")).join("");
    current = {token, assignment};
    sessionStorage.setItem(storeKey, JSON.stringify(current));
  }
  void send("start", {name, group: form.get("group"), consent: form.get("consent") === "on" ? consentVersion : "", rules: form.get("rules") === "on"});
});
$("choices").addEventListener("change", () => { $("submitAnswer").disabled = pending; });
$("answer").addEventListener("submit", event => {
  event.preventDefault();
  const choice = new FormData(event.currentTarget).get("choice");
  if (choice !== null) void send("answer", {position, choice: Number(choice)});
});
$("skip").addEventListener("click", () => { void send("answer", {position, choice: null}); });
function hideCheat() {
  $("cheat").hidden = true;
  $("cheatRetry").hidden = true;
  $("cheatReason").textContent = "";
  alarmPending = false;
  sirenOutput?.disconnect();
  sirenOutput = null;
  for (const timer of speechTimers) clearTimeout(timer);
  speechTimers = [];
  window.speechSynthesis?.cancel();
}

function returnToRegistration() {
  current = null;
  position = 0;
  lastStatus = "";
  flagReason = "";
  flaggedDuringRequest = false;
  sessionStorage.removeItem(storeKey);
  hideCheat();
  $("finished").hidden = true;
  $("registration").hidden = false;
  void loadGroups();
}

$("back").addEventListener("click", returnToRegistration);
$("cheatRetry").addEventListener("click", returnToRegistration);

// Anti-cheating. Any of these during an attempt ends it as "СПИСЫВАНИЕ"; the reason is stored.
const reasonText = {
  tab: "Уход со страницы",
  window: "Переключение на другое окно",
  split: "Разделение экрана",
  gesture: "Жест тремя пальцами (снимок экрана)",
  screenshot: "Снимок экрана",
  copy: "Копирование текста",
  paste: "Вставка текста",
  menu: "Правый клик",
  print: "Печать страницы",
  devtools: "Инструменты разработчика",
};
let flagReason = "";

function violation(reason) {
  if (!current || lastStatus !== "Проходит" || !$("cheat").hidden) return;
  $("cheatReason").textContent = "Причина: " + (reasonText[reason] || "нарушение правил") + ".";
  showCheat();
  flagReason = reason;
  flaggedDuringRequest = pending;
  const payload = new Blob([JSON.stringify({...current, operation: "flag", reason})], {type: "application/json"});
  if (!navigator.sendBeacon(studentPath + "attempt", payload) && !pending) void send("flag", {reason});
}

document.addEventListener("contextmenu", event => {
  event.preventDefault();
  violation("menu");
});
for (const [type, reason] of [["copy", "copy"], ["cut", "copy"], ["paste", "paste"]]) {
  document.addEventListener(type, event => {
    event.preventDefault();
    violation(reason);
  });
}
window.addEventListener("beforeprint", () => violation("print"));
function screenshotKey(event) {
  const key = event.key || "";
  return key === "PrintScreen" || event.code === "PrintScreen" ||
    (event.metaKey && event.shiftKey && /^[sS345ыЫ]$/.test(key));
}
document.addEventListener("keydown", event => {
  const key = (event.key || "").toLowerCase();
  const ctrl = event.ctrlKey || event.metaKey;
  if (screenshotKey(event)) {
    violation("screenshot");
  } else if (ctrl && (key === "p" || key === "з")) {
    event.preventDefault();
    violation("print");
  } else if (event.key === "F12" || (ctrl && event.shiftKey && ["i", "j", "c", "ш", "о", "с"].includes(key)) ||
      (ctrl && (key === "u" || key === "г"))) {
    event.preventDefault();
    violation("devtools");
  }
}, true);
// Windows reports PrintScreen only on key release.
document.addEventListener("keyup", event => { if (screenshotKey(event)) violation("screenshot"); }, true);
document.addEventListener("visibilitychange", () => {
  if (document.visibilityState === "visible") {
    if (alarmPending) alarm();
    return;
  }
  violation("tab");
});
// Three-finger gestures: phones (Xiaomi, Samsung, Huawei, Realme…) take a screenshot with a
// three-finger swipe. The system handles it before the browser, so it cannot be blocked from a web page,
// but the touch reaches the page first and ends the attempt.
function multiTouch(event) {
  if (event.touches && event.touches.length >= 3) {
    if (event.cancelable) event.preventDefault();
    violation("gesture");
  }
}
document.addEventListener("touchstart", multiTouch, {passive: false, capture: true});
document.addEventListener("touchmove", multiTouch, {passive: false, capture: true});

// Split screen, a floating window or a browser window made smaller (phone or computer).
// Rotating the phone and browser zoom are not violations: they reset the reference size.
let viewBase = null;
function viewSize() {
  const v = window.visualViewport;
  // The screen orientation does not change in split screen, only when the phone is rotated.
  const orientation = screen.orientation?.type || (screen.width > screen.height ? "landscape" : "portrait");
  return {w: window.innerWidth, h: window.innerHeight, scale: v ? v.scale : 1, dpr: window.devicePixelRatio, orientation};
}
function rememberView() { viewBase = viewSize(); }
let resizeTimer = 0;
function checkView() {
  if (!viewBase || lastStatus !== "Проходит") return;
  const now = viewSize();
  if (now.orientation !== viewBase.orientation || now.dpr !== viewBase.dpr || now.scale !== viewBase.scale) {
    rememberView();
    return;
  }
  // The mobile address bar changes the height by about 10%; split screen halves the window.
  if (now.w < viewBase.w * 0.8 || now.h < viewBase.h * 0.7) violation("split");
}
window.addEventListener("resize", () => {
  clearTimeout(resizeTimer);
  resizeTimer = setTimeout(checkView, 400);
});
screen.orientation?.addEventListener("change", () => setTimeout(rememberView, 600));
// Android split screen, picture-in-picture and multi-window report it through the page lifecycle too.
document.addEventListener("freeze", () => violation("tab"));

// Focus moving to another program, a pop-up window, the notification shade, a chat bubble
// or a screenshot tool (Win+Shift+S).
window.addEventListener("blur", () => {
  setTimeout(() => {
    if (document.hasFocus()) return;
    violation(document.visibilityState === "hidden" ? "tab" : "window");
  }, 150);
});
setInterval(() => {
  if (lastStatus !== "Проходит") return;
  const left = paintClock();
  if (Date.now() >= nextPoll || (left === 0 && Date.now() + 3500 >= nextPoll)) {
    if (flagReason) void send("flag", {reason: flagReason});
    else void send("status");
  }
}, 500);

try { current = JSON.parse(sessionStorage.getItem(storeKey)); } catch { current = null; }
void loadGroups();
if (current) void send("status");
