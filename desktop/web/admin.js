"use strict";

const adminPath = "/api/admin/";
const tabs = document.querySelectorAll("[data-tab]");
let tab = "open";
let filters = new URLSearchParams();
let page = 1;
let resultsRequest = 0;
let refreshing = false;
let resultCount = 0;
const selectedGroups = new Map();
let savedGroups = [];
const maxQuestions = 100;
const maxChoices = 8;
let questionSequence = 0;
let directionCodes = new Map();


function showDashboard(visible) {
  $("dashboard").hidden = !visible;
  $("adminHeader").hidden = !visible;
  $("login").hidden = visible;
  if (!visible) {
    for (const id of ["answerDetails", "editGroupDialog"]) {
      if ($(id).open) $(id).close();
    }
  }
}

function reportError(error) {
  $("message").textContent = error.message;
  if (error.status === 401) showDashboard(false);
}


// Splits "Электромонтаж-26-2" into the direction and the group number.
function splitGroup(code) {
  const match = /^(.*\S)[\s-]+(\d{2}-\d+)$/.exec(code);
  return match ? {direction: match[1], number: match[2]} : {direction: "Другие группы", number: code};
}

function renderGroupTree(groups) {
  const keep = new Set(Array.from($("groupTree").querySelectorAll("input[name=group]:checked"), box => box.value));
  const tree = new Map();
  for (const code of groups) {
    const {direction, number} = splitGroup(code);
    if (!tree.has(direction)) tree.set(direction, []);
    tree.get(direction).push({code, number});
  }
  const directions = Array.from(tree.keys()).sort((a, b) =>
    (a === "Другие группы") - (b === "Другие группы") || a.localeCompare(b, "ru"));
  $("groupTree").replaceChildren(...directions.map(direction => {
    const items = tree.get(direction).sort((a, b) => a.number.localeCompare(b.number, "ru", {numeric: true}));
    const block = document.createElement("details");
    block.className = "group-branch";
    const summary = document.createElement("summary");
    const title = document.createElement("span");
    title.textContent = direction;
    const count = document.createElement("span");
    count.className = "muted branch-count";
    summary.append(title, " ", count);
    const all = document.createElement("label");
    all.className = "check branch-all";
    const allBox = document.createElement("input");
    allBox.type = "checkbox";
    all.append(allBox, " Все группы направления");
    const numbers = document.createElement("div");
    numbers.className = "branch-numbers";
    for (const item of items) {
      const label = document.createElement("label");
      label.className = "check";
      const box = document.createElement("input");
      box.type = "checkbox";
      box.name = "group";
      box.value = item.code;
      box.checked = keep.has(item.code);
      label.append(box, " " + item.number);
      label.title = item.code;
      numbers.append(label);
    }
    allBox.addEventListener("change", () => {
      for (const box of numbers.querySelectorAll("input")) box.checked = allBox.checked;
      updateGroupCounts();
    });
    block.append(summary, all, numbers);
    if (items.some(item => keep.has(item.code))) block.open = true;
    return block;
  }));
  updateGroupCounts();
}

function updateGroupCounts() {
  let total = 0;
  for (const block of $("groupTree").children) {
    const boxes = Array.from(block.querySelectorAll("input[name=group]"));
    const checked = boxes.filter(box => box.checked).length;
    total += checked;
    block.querySelector(".branch-count").textContent = checked ? "(" + checked + " из " + boxes.length + ")" : "(" + boxes.length + ")";
    const all = block.querySelector(".branch-all input");
    all.checked = checked === boxes.length;
    all.indeterminate = checked > 0 && checked < boxes.length;
  }
  const allGroups = $("allResultGroups");
  allGroups.disabled = savedGroups.length === 0;
  allGroups.checked = total > 0 && total === savedGroups.length;
  allGroups.indeterminate = total > 0 && total < savedGroups.length;
  $("groupCount").textContent = total ? "(выбрано " + total + ")" : "(все)";
}

async function loadSetup() {
  const setup = await api(adminPath + "setup");
  const customTests = setup.tests.filter(item => item.custom);
  options($("assignmentTest"), setup.tests.filter(item => item.custom || item.id === "general")
    .map(item => ({label: item.custom ? item.title + " · свой тест" : item.title, value: item.id})), "Выберите тест");
  $("assignmentTestField").hidden = customTests.length === 0;
  $("assignmentTest").required = customTests.length > 0;
  $("assignmentTest").value ||= "general";
  table("customTestRows", customTests.map(item => [item.title, item.questions, action("Назначить", () => {
    $("assignmentTest").value = item.id;
    void selectTab("open");
  })]), 3, "Своих тестов пока нет.");
  options($("filterTest"), setup.tests.map(item => ({label: item.title, value: item.id})), "Все тесты");
  $("customFilterField").hidden = customTests.length === 0;
  directionCodes = new Map(setup.directions.map(item => [item.name, item.code]));
  options($("direction"), setup.directions.map(item => ({
    label: item.code === item.name ? item.name : item.name + " (" + item.code + ")", value: item.name
  })), "Выберите направление");
  savedGroups = setup.groups;
  $("addAllGroups").disabled = savedGroups.length === 0;
  renderGroupTree(savedGroups);
  $("adminName").textContent = setup.admin;
  showDashboard(true);
}

function table(id, rows, columns, empty) {
  const nodes = rows.map(values => {
    const row = document.createElement("tr");
    for (const value of values) {
      const cell = document.createElement("td");
      if (value instanceof Node) cell.append(value);
      else cell.textContent = value;
      row.append(cell);
    }
    return row;
  });
  if (!nodes.length) {
    const row = document.createElement("tr");
    const cell = document.createElement("td");
    cell.colSpan = columns;
    cell.textContent = empty;
    row.append(cell);
    nodes.push(row);
  }
  $(id).replaceChildren(...nodes);
}

function action(label, handler, kind = "secondary") {
  const button = document.createElement("button");
  button.type = "button";
  button.textContent = label;
  button.className = kind;
  button.addEventListener("click", handler);
  return button;
}

function updateQuestionNumbers() {
  const questions = Array.from($("testQuestions").children);
  questions.forEach((question, index) => {
    question.querySelector("legend").textContent = "Вопрос " + (index + 1);
    question.querySelector(".remove-test-question").disabled = questions.length === 1;
  });
  $("addTestQuestion").disabled = questions.length >= maxQuestions;
}

function updateChoiceNumbers(question) {
  const choices = Array.from(question.querySelector(".test-choices").children);
  choices.forEach((choice, index) => {
    const label = "Вариант " + (index + 1);
    choice.querySelector("span").textContent = label;
    choice.querySelector("[type=radio]").setAttribute("aria-label", "Отметить верным " + label.toLowerCase());
    choice.querySelector("button").disabled = choices.length <= 2;
  });
  question.querySelector(".add-test-choice").disabled = choices.length >= maxChoices;
}

function addTestChoice(question, focus = false) {
  const choice = $("testChoiceTemplate").content.firstElementChild.cloneNode(true);
  choice.querySelector("[type=radio]").name = question.dataset.answerName;
  choice.querySelector("button").addEventListener("click", () => {
    choice.remove();
    updateChoiceNumbers(question);
  });
  question.querySelector(".test-choices").append(choice);
  updateChoiceNumbers(question);
  if (focus) choice.querySelector("[type=text]").focus();
}

function addTestQuestion(focus = false) {
  const question = $("testQuestionTemplate").content.firstElementChild.cloneNode(true);
  question.dataset.answerName = "correct-" + (++questionSequence);
  question.querySelector(".add-test-choice").addEventListener("click", () => addTestChoice(question, true));
  question.querySelector(".remove-test-question").addEventListener("click", () => {
    question.remove();
    updateQuestionNumbers();
  });
  addTestChoice(question);
  addTestChoice(question);
  $("testQuestions").append(question);
  updateQuestionNumbers();
  if (focus) question.querySelector("textarea").focus();
}

$("addTestQuestion").addEventListener("click", () => addTestQuestion(true));
addTestQuestion();

function renderSelectedGroups() {
  $("emptyGroups").hidden = selectedGroups.size > 0;
  const items = Array.from(selectedGroups, ([code, entry]) => {
    const row = document.createElement("li");
    const label = document.createElement("span");
    label.textContent = code;
    const remove = action("Убрать", () => {
      selectedGroups.delete(code);
      renderSelectedGroups();
    });
    remove.setAttribute("aria-label", "Убрать " + label.textContent);
    row.append(label, remove);
    return row;
  });
  $("selectedGroups").replaceChildren(...items);
}

$("addAllGroups").addEventListener("click", () => {
  for (const code of savedGroups) {
    if (!selectedGroups.has(code)) selectedGroups.set(code, null);
  }
  renderSelectedGroups();
  $("openTestError").textContent = "";
});

function addProgramGroups() {
  const direction = $("direction").value;
  const year = $("groupYear").value.trim();
  const number = $("groupNumber").value.trim();
  if (!direction) throw new Error("Выберите направление.");
  if (!/^\d{2}$/.test(year)) throw new Error("Год группы — две цифры, например 26.");
  if (!/^[1-9]\d?$/.test(number)) throw new Error("Впишите номер группы, например 8.");
  const code = (directionCodes.get(direction) || direction) + "-" + year + "-" + number;
  selectedGroups.set(code, {direction, number: year + "-" + number});
  $("groupNumber").value = "";
  renderSelectedGroups();
}
$("groupNumber").addEventListener("keydown", event => {
  if (event.key !== "Enter") return;
  event.preventDefault();
  $("addProgramGroups").click();
});

$("addProgramGroups").addEventListener("click", () => {
  try {
    addProgramGroups();
    $("message").textContent = "";
  } catch (error) {
    reportError(error);
  }
});

async function loadActive() {
  const rows = await api(adminPath + "assignments");
  table("activeRows", rows.map(row => {
    const close = action("Закрыть тест", async () => {
      if (!confirm("Закрыть «" + row.title + "» для группы " + row.group + "?")) return;
      try {
        close.disabled = true;
        await api(adminPath + "assignments/" + row.id + "/close", {});
        await loadActive();
      } catch (error) {
        close.disabled = false;
        reportError(error);
      }
    }, "danger");
    const left = Math.max(0, Math.ceil((new Date(row.closes) - Date.now()) / 60000));
    return [row.group, row.title + " · " + row.questions + " вопр.", dateFormat.format(new Date(row.opened)),
      dateFormat.format(new Date(row.closes)), left + " мин", close];
  }), 6, "Активных тестов нет.");
}

async function loadResults() {
  const request = ++resultsRequest;
  const params = new URLSearchParams(filters);
  params.set("page", page);
  const data = await api(adminPath + "results?" + params);
  if (request !== resultsRequest) return;
  resultCount = data.rows.length;
  table("resultRows", data.rows.map(row => [row.date, row.time, row.name, row.group,
    row.test, statusCell(row), row.percent + "%", row.archived ? "—" :
      action("Ответы", () => void loadAnswers(row.id))]), 8, "Результатов по этим параметрам нет.");
  $("prev").disabled = data.page <= 1;
  $("next").disabled = !data.more;
  $("page").textContent = "Страница " + data.page;
  void loadStats(request);
  const exportParams = new URLSearchParams(filters);
  exportParams.set("format", "xlsx");
  $("export").href = adminPath + "results?" + exportParams;
  exportParams.set("format", "statement");
  $("statement").href = adminPath + "results?" + exportParams;
}

const percent = value => String(value).replace(".", ",") + "%";

async function loadStats(request) {
  const params = new URLSearchParams(filters);
  params.set("format", "stats");
  let stats;
  try {
    stats = await api(adminPath + "results?" + params);
  } catch (error) {
    reportError(error);
    return;
  }
  if (request !== resultsRequest) return;
  const t = stats.total;
  $("statTiles").replaceChildren(...[
    ["Прохождений", t.attempts],
    ["Студентов", t.students],
    ["Средний результат", percent(t.average)],
    ["Сдали на 70%+", t.passed + " (" + percent(t.passRate) + ")"],
    ["Списываний", t.cheating],
  ].map(([label, value]) => {
    const tile = document.createElement("div");
    tile.className = "stat-tile";
    const number = document.createElement("strong");
    number.textContent = value;
    const caption = document.createElement("span");
    caption.textContent = label;
    tile.append(number, caption);
    return tile;
  }));
  const line = l => [l.group, l.attempts, l.students, percent(l.average), l.passed, percent(l.passRate), l.cheating];
  table("statRows", stats.groups.map(line), 7, "Нет данных по этим фильтрам.");
  if (stats.groups.length > 1) {
    const total = line(t);
    const row = document.createElement("tr");
    row.className = "stat-total";
    for (const value of total) {
      const cell = document.createElement("td");
      cell.textContent = value;
      row.append(cell);
    }
    $("statRows").append(row);
  }
  table("questionStats", stats.questions.slice(0, 10).map((q, i) => [i + 1, q.module, q.text,
    q.wrong + " из " + q.total, percent(q.wrongRate),
    q.commonWrong ? q.commonWrong + " (" + q.commonCount + ")" : "—"]), 6, "Неправильных ответов нет.");
  $("moduleStats").replaceChildren(...stats.modules.map(m => {
    const item = document.createElement("div");
    item.className = "module-stat";
    const name = document.createElement("span");
    name.textContent = m.module;
    const bar = document.createElement("div");
    bar.className = "module-bar";
    const fill = document.createElement("div");
    fill.style.width = Math.min(100, m.average) + "%";
    bar.append(fill);
    const value = document.createElement("strong");
    value.textContent = m.total ? percent(m.average) + " правильных" : "нет ответов";
    item.append(name, bar, value);
    return item;
  }));
}

function answerItem(item) {
  const li = document.createElement("li");
  li.value = item.number;
  const question = document.createElement("strong");
  question.textContent = item.text;
  const status = document.createElement("span");
  status.className = "answer-status";
  if (!item.selected) {
    status.textContent = "Без ответа";
  } else if (item.correct) {
    status.textContent = "Правильно";
    status.classList.add("answer-correct");
  } else {
    status.textContent = "Неправильно";
    status.classList.add("answer-incorrect");
  }
  li.append(status, question);
  if (item.selected) {
    const selected = document.createElement("p");
    selected.textContent = "Ответ студента — " + item.selected;
    li.append(selected);
  }
  const expected = document.createElement("p");
  expected.className = "muted";
  expected.textContent = "Правильный ответ — " + item.expected;
  li.append(expected);
  return li;
}

async function loadAnswers(id) {
  try {
    const data = await api(adminPath + "answers/" + id);
    $("answerHeading").textContent = data.name + " · " + data.group + " · " + data.title;
    $("answerStatus").hidden = !data.reason;
    $("answerStatus").textContent = data.reason ? "Списывание: " + data.reason + "." : "";
    $("answerModules").replaceChildren(...data.modules.map(module => {
      const section = document.createElement("section");
      section.className = "answer-module";
      const heading = document.createElement("h3");
      heading.textContent = module.module;
      const summary = document.createElement("p");
      summary.className = "module-score";
      summary.textContent = "Правильно " + module.correct + " · неправильно " + module.wrong +
        " · без ответа " + module.empty + " · всего " + module.total;
      const list = document.createElement("ol");
      list.append(...data.answers.filter(item => item.module === module.module).map(answerItem));
      section.append(heading, summary, list);
      return section;
    }));
    if (!$("answerDetails").open) $("answerDetails").showModal();
  } catch (error) {
    reportError(error);
  }
}

function statusCell(row) {
  if (!row.reason) return row.status;
  const cell = document.createElement("span");
  const reason = document.createElement("small");
  reason.className = "cheat-reason";
  reason.textContent = row.reason;
  cell.append(row.status, document.createElement("br"), reason);
  return cell;
}

async function loadAdmins() {
  const rows = await api(adminPath + "admins");
  const me = $("adminName").textContent;
  table("adminRows", rows.map(row => [row.name,
    row.created ? dateFormat.format(new Date(row.created)) : "в прежней версии",
    row.createdBy || "—",
    row.name === me ? "это вы" : action("Снять права", () => removeAdmin(row.name))]), 4, "Администраторов нет.");
}

async function removeAdmin(name) {
  if (!confirm("Снять права администратора с " + name + "? Он сразу потеряет доступ к админке.")) return;
  try {
    await api(adminPath + "admins/remove", {name});
    await loadAdmins();
    alertMessage("Права администратора сняты: " + name + ".");
  } catch (error) {
    reportError(error);
  }
}

$("adminForm").addEventListener("submit", async event => {
  event.preventDefault();
  const form = event.currentTarget;
  const data = new FormData(form);
  $("adminFormMessage").textContent = "";
  if (data.get("password") !== data.get("repeat")) {
    $("adminFormMessage").textContent = "Пароли не совпадают.";
    return;
  }
  try {
    const created = await api(adminPath + "admins", {name: data.get("name"), password: data.get("password")});
    form.reset();
    await loadAdmins();
    alertMessage("Администратор " + created.name + " добавлен.");
  } catch (error) {
    if (error.status === 401) reportError(error);
    else $("adminFormMessage").textContent = error.message;
  }
});

function loadEditableGroups() {
  table("editableGroups", savedGroups.map(code => {
    const group = splitGroup(code);
    const edit = action("✎", () => {
      const form = $("editGroupForm");
      form.elements.code.value = code;
      form.elements.direction.value = group.direction === "Другие группы" ? code : group.direction;
      form.elements.number.value = group.direction === "Другие группы" ? "" : group.number;
      $("editGroupError").textContent = "";
      $("editGroupDialog").showModal();
    });
    edit.title = "Редактировать группу " + code;
    edit.setAttribute("aria-label", edit.title);
    return [group.direction, group.number, edit];
  }), 3, "В базе пока нет групп.");
}

let statementUploadId = 0;
async function loadStatements() {
  const records = await api(adminPath + "statements");
  const date = value => value ? dateFormat.format(new Date(value)) : "—";
  table("statementRows", records.map(item => {
    const path = adminPath + "statements/" + item.id;
    let control;
    if (item.uploaded) {
      control = document.createElement("a");
      control.className = "button secondary";
      control.href = path + "/file";
      control.textContent = "Скачать файл";
    } else if (item.signed) {
      control = action("Загрузить файл", () => {
        statementUploadId = item.id;
        $("signedStatementFile").value = "";
        $("signedStatementFile").click();
      });
    } else {
      control = action("Отметить: подписана", async () => {
        try {
          control.disabled = true;
          await api(path + "/sign", {});
          await loadStatements();
        } catch (error) {
          control.disabled = false;
          reportError(error);
        }
      });
    }
    return [item.id, item.groups.join(", "), date(item.exported), date(item.signed), date(item.uploaded), control];
  }), 6, "Выгрузите ведомость в разделе «Результаты», чтобы она появилась здесь.");
}

async function checkedResponse(response) {
  if (response.ok) return response;
  const body = await response.json().catch(() => ({}));
  const error = new Error(body.error || "Не удалось выполнить запрос");
  error.status = response.status;
  throw error;
}

$("signedStatementFile").addEventListener("change", async event => {
  const file = event.currentTarget.files[0];
  const id = statementUploadId;
  if (!file || !id) return;
  $("message").textContent = "";
  try {
    await checkedResponse(await fetch(adminPath + "statements/" + id + "/file", {
      method: "POST",
      credentials: "same-origin",
      headers: {"Content-Type": "application/octet-stream"},
      body: file
    }));
    if (tab === "statements") await loadStatements();
  } catch (error) {
    reportError(error);
  }
});

$("printAnswers").addEventListener("click", () => {
  const printArea = $("answersPrint");
  const heading = document.createElement("h1");
  heading.textContent = $("answerHeading").textContent;
  const status = document.createElement("p");
  status.textContent = $("answerStatus").textContent;
  status.hidden = $("answerStatus").hidden;
  printArea.replaceChildren(heading, status,
    ...Array.from($("answerModules").children, section => section.cloneNode(true)));
  printArea.hidden = false;
  $("answerDetails").close();
  const restore = () => {
    printArea.hidden = true;
    printArea.replaceChildren();
    $("answerDetails").showModal();
  };
  window.addEventListener("afterprint", restore, {once: true});
  try {
    window.print();
  } catch (error) {
    window.removeEventListener("afterprint", restore);
    restore();
    reportError(error);
  }
});

const refresh = {active: loadActive, results: loadResults, groups: loadEditableGroups, statements: loadStatements, admins: loadAdmins};
async function selectTab(next) {
  tab = next;
  for (const button of tabs) {
    const selected = button.dataset.tab === tab;
    $(button.dataset.tab).hidden = !selected;
    if (selected) button.setAttribute("aria-current", "page");
    else button.removeAttribute("aria-current");
  }
  $("message").textContent = "";
  try {
    await refresh[tab]?.();
  } catch (error) {
    reportError(error);
  }
}

function submit(id, submitForm) {
  $(id).addEventListener("submit", async event => {
    event.preventDefault();
    const form = event.currentTarget;
    const button = event.submitter || form.querySelector("button[type=submit], button:not([type])");
    button.disabled = true;
    const errorMessage = $({openForm: "openTestError", customTestForm: "customTestError", directionForm: "directionError", editGroupForm: "editGroupError"}[id] || "message");
    errorMessage.textContent = "";
    try {
      await submitForm(new FormData(form), form);
    } catch (error) {
      if (error.status === 401) reportError(error);
      else errorMessage.textContent = error.message;
    } finally {
      button.disabled = false;
    }
  });
}

enableLiveNameFormatting($("loginForm").elements.login);
enableLiveNameFormatting($("adminForm").elements.name);

$("cancelGroupEdit").addEventListener("click", () => $("editGroupDialog").close());
submit("editGroupForm", async data => {
  const code = data.get("code");
  const edited = await api(adminPath + "groups/rename", {
    code, direction: data.get("direction"), number: data.get("number")
  });
  if (selectedGroups.delete(code)) selectedGroups.set(edited.code, null);
  renderSelectedGroups();
  for (const input of $("groupTree").querySelectorAll("input[name=group]")) {
    if (input.value === code) input.value = edited.code;
  }
  $("editGroupDialog").close();
  await loadSetup();
  await selectTab("groups");
});

submit("loginForm", async (data, form) => {
  await api(adminPath + "login", {login: data.get("login"), password: data.get("password")});
  form.reset();
  await loadSetup();
  await selectTab("open");
});

$("directionForm").addEventListener("input", () => { $("directionSaved").textContent = ""; });
submit("directionForm", async (data, form) => {
  $("directionSaved").textContent = "";
  const saved = await api(adminPath + "directions", {name: data.get("name")});
  await loadSetup();
  $("direction").value = saved.name;
  form.reset();
  $("directionSaved").textContent = "Выбрано направление «" + saved.name + "».";
});

submit("customTestForm", async (data, form) => {
  $("testSaved").textContent = "";
  const questions = Array.from($("testQuestions").children, question => {
    const choices = Array.from(question.querySelector(".test-choices").children);
    return {
      text: question.querySelector("textarea").value,
      choices: choices.map(choice => choice.querySelector("[type=text]").value),
      correct: choices.findIndex(choice => choice.querySelector("[type=radio]").checked)
    };
  });
  const saved = await api(adminPath + "tests", {title: data.get("title"), questions});
  form.reset();
  $("testQuestions").replaceChildren();
  addTestQuestion();
  $("testSaved").textContent = "Тест «" + saved.title + "» сохранён.";
  await loadSetup();
});

submit("openForm", async data => {
  if ($("groupNumber").value.trim()) addProgramGroups();
  if (!selectedGroups.size) throw new Error("Выберите хотя бы одну группу.");
  const groups = [];
  const programs = [];
  for (const [code, entry] of selectedGroups) {
    if (entry) programs.push(entry);
    else groups.push(code);
  }
  const result = await api(adminPath + "assignments", {
    groups, programs, minutes: Number(data.get("minutes")), test: data.get("test") || "general"
  });
  selectedGroups.clear();
  renderSelectedGroups();
  await loadSetup();
  await selectTab("active");
  const opened = Object.keys(result.opened);
  const summary = [];
  if (opened.length) summary.push("Тест открыт для групп: " + opened.join(", ") + ".");
  if (result.alreadyOpen.length) summary.push("Тест уже был открыт для групп: " + result.alreadyOpen.join(", ") + ".");
  $("openingSummary").textContent = summary.join(" ");
  $("openingSummary").hidden = false;
});

$("logout").addEventListener("click", async () => {
  try {
    await api(adminPath + "logout", {});
    showDashboard(false);
    $("loginForm").elements.login.focus();
  } catch (error) {
    reportError(error);
  }
});
for (const button of tabs) {
  button.addEventListener("click", () => void selectTab(button.dataset.tab));
}
function setFilters() {
  filters = formFilters();
  page = 1;
  void selectTab("results");
}
$("filters").addEventListener("submit", event => {
  event.preventDefault();
  setFilters();
});
$("filters").addEventListener("reset", () => setTimeout(() => { updateGroupCounts(); setFilters(); }, 0));
$("allResultGroups").addEventListener("change", event => {
  for (const box of $("groupTree").querySelectorAll("input[name=group]")) {
    box.checked = event.target.checked;
  }
  updateGroupCounts();
});
$("groupTree").addEventListener("change", event => { if (event.target.name === "group") updateGroupCounts(); });
$("prev").addEventListener("click", () => { page--; void selectTab("results"); });
$("next").addEventListener("click", () => { page++; void selectTab("results"); });

setInterval(async () => {
  if ($("dashboard").hidden || refreshing || tab !== "active") return;
  refreshing = true;
  try {
    await refresh[tab]();
  } catch (error) {
    reportError(error);
  } finally {
    refreshing = false;
  }
}, 4000);

loadSetup().then(() => selectTab("open")).catch(error => {
  if (error.status !== 401) reportError(error);
});

// Excel and the statement use the filters as they are ticked right now, not the last applied ones.
function formFilters() {
  const params = new URLSearchParams();
  for (const [key, value] of new FormData($("filters"))) {
    if (value && (key !== "group" || !$("allResultGroups").checked)) params.append(key, value);
  }
  return params;
}

async function download(event, format) {
  event.preventDefault();
  const params = formFilters();
  if (format === "statement" && !$("allResultGroups").checked && !params.getAll("group").length) {
    $("groupFilter").open = true;
    $("message").textContent = "Отметьте группы, для которых нужна ведомость.";
    return;
  }
  filters = new URLSearchParams(params);
  page = 1;
  void selectTab("results");
  const statement = format === "statement";
  if (!statement) params.set("format", format);
  try {
    const response = await checkedResponse(await fetch(
      adminPath + (statement ? "statements?" : "results?") + params,
      statement ? {method: "POST", credentials: "same-origin",
        headers: {"Content-Type": "application/json"}, body: "{}"} : {credentials: "same-origin"}
    ));
    const blob = await response.blob();
    const link = document.createElement("a");
    link.href = URL.createObjectURL(blob);
    const generatedName = response.headers.get("Content-Disposition")?.match(/filename="([^"]+)"/)?.[1];
    link.download = generatedName || ({statement: "Ведомость ОПП.xlsx", statsxlsx: "Статистика ОПП.xlsx"}[format] || "Результаты ОПП.xlsx");
    document.body.append(link);
    link.click();
    link.remove();
    setTimeout(() => URL.revokeObjectURL(link.href), 10000);
  } catch (error) {
    reportError(error);
  }
}
$("statement").addEventListener("click", event => void download(event, "statement"));
$("export").addEventListener("click", event => void download(event, "xlsx"));
$("statsExport").addEventListener("click", event => void download(event, "statsxlsx"));

$("openPassword").addEventListener("click", () => {
  $("passwordForm").reset();
  $("passwordMessage").textContent = "";
  $("passwordDialog").showModal();
});
$("closePassword").addEventListener("click", () => $("passwordDialog").close());
$("passwordForm").addEventListener("submit", async event => {
  event.preventDefault();
  const data = new FormData(event.currentTarget);
  if (data.get("next") !== data.get("repeat")) {
    $("passwordMessage").textContent = "Новые пароли не совпадают.";
    return;
  }
  try {
    await api(adminPath + "password", {current: data.get("current"), next: data.get("next")});
    $("passwordDialog").close();
    $("message").textContent = "";
    alertMessage("Пароль сохранён. Дальше входите только с ним.");
  } catch (error) {
    if (error.status === 401) {
      $("passwordDialog").close();
      reportError(error);
    } else {
      $("passwordMessage").textContent = error.message;
    }
  }
});
function alertMessage(text) {
  const note = $("message");
  note.textContent = text;
  note.classList.remove("error");
  setTimeout(() => { if (note.textContent === text) note.textContent = ""; note.classList.add("error"); }, 5000);
}
