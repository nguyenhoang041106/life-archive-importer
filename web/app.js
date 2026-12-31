"use strict";
const $ = (s, from = document) => from.querySelector(s);
const el = (tag, props = {}, ...inside) => {
  const e = Object.assign(document.createElement(tag), props);
  e.append(...inside);
  return e;
};
const count = (n, one, many = one + "s") => `${n.toLocaleString("en")} ${n === 1 ? one : many}`;

async function ask(path, body) {
  const r = await fetch(path, {
    method: body ? "POST" : "GET",
    headers: { "X-Importer": "1" },
    body: body && JSON.stringify(body),
  }).catch(() => { throw Error("The program has stopped. Start it again."); });
  const v = await r.json();
  if (!r.ok) throw Error(v.Error);
  return v;
}

// While a long step runs, the page shows what it is doing.
async function busy(what, where) {
  const box = $("#wait"), error = $(".error", where);
  error.textContent = "";
  $("#step").textContent = "One moment";
  box.showModal();
  const timer = setInterval(async () => {
    try { $("#step").textContent = await ask("/api/step") || "One moment"; } catch { /* the main request tells */ }
  }, 300);
  try {
    return await what();
  } catch (e) {
    error.textContent = e.message[0].toUpperCase() + e.message.slice(1);
    error.scrollIntoView({ block: "nearest" });
  } finally {
    clearInterval(timer);
    box.close();
  }
}
$("#wait").addEventListener("cancel", e => e.preventDefault());

function sure(text, yes) {
  const box = $("#sure");
  $("#sure-text").textContent = text;
  $("#sure-yes").textContent = yes;
  box.returnValue = "";
  box.showModal();
  return new Promise(done => box.addEventListener("close", () => done(box.returnValue === "yes"), { once: true }));
}
$("#sure-yes").onclick = () => $("#sure").close("yes");
$("#sure-no").onclick = () => $("#sure").close("");

let state, view, pick, hits, chosen, limit;
const screens = ["#start", "#preview", "#done"];
function show(id) {
  for (const s of screens) $(s).hidden = s !== id;
  scrollTo(0, 0);
}

// The first screen
const mode = () => $("input[name=mode]:checked").value;
function modeText() {
  const vault = mode() === "vault";
  $("#vault-label").textContent = vault ? "Vault folder" : "Vault folder (optional)";
  $("#vault-hint").textContent = vault ? "" : "Only read, so that no new note gets the name of one you already have.";
  $("#suggest").hidden = !state.Suggest || $("#vault").value === state.Suggest;
}
async function start() {
  state = await ask("/api/state");
  const s = state.Settings;
  $("#exports").value = s.Exports;
  $(`input[value=${s.Mode}]`).checked = true;
  $("#vault").value = s.Vault;
  $("#folder").value = s.Folder;
  $("#short").value = s.Short;
  $("#secrets").checked = s.HideSecrets;
  $("#replace").checked = $("#restore").checked = false;
  $("#example-line").hidden = !state.Examples;
  $("#suggest").textContent = "Use " + state.Suggest;
  $("#about").textContent = `Version ${state.Version}. Settings and output are in ${state.Base}`;
  $("#last").hidden = !state.Last;
  if (state.Last) {
    $("#last p").textContent = state.Last.Finished
      ? `Last import: ${count(state.Last.Notes, "note")}, ${state.Last.Name.slice(0, 10)}.`
      : "The last import stopped half way. Undo it before you start a new one.";
  }
  for (const e of document.querySelectorAll(".error")) e.textContent = "";
  modeText();
  show("#start");
}
const question = () => ({
  Exports: $("#exports").value, Mode: mode(), Vault: $("#vault").value, Folder: $("#folder").value,
  Short: Math.max(0, Math.round(+$("#short").value) || 0), HideSecrets: $("#secrets").checked,
  Replace: $("#replace").checked, Restore: $("#restore").checked, Pick: pick,
});
for (const r of document.querySelectorAll("input[name=mode]")) r.onchange = modeText;
$("#vault").oninput = modeText;
$("#suggest").onclick = () => { $("#vault").value = state.Suggest; modeText(); };
$("#example").onclick = () => { $("#exports").value = state.Examples; $("#form").requestSubmit(); };
$("#form").onsubmit = async e => {
  e.preventDefault();
  pick = {};
  const v = await busy(() => ask("/api/look", question()), $("#form"));
  if (!v) return;
  if (!v.Rows.length) {
    $("#form .error").textContent = ["No chats were found in this folder.", ...notices(v)].join(" ");
    return;
  }
  hits = chosen = null;
  $("#find").value = "";
  take(v);
  filters();
  list(true);
  $("#chat").replaceChildren(el("p", { className: "empty", textContent: "Pick a chat to read it here." }));
  show("#preview");
};
for (const b of document.querySelectorAll("[data-show]")) {
  b.onclick = () => ask("/api/show", { What: b.dataset.show }).catch(e => { $("#form .error").textContent = e.message; });
}

async function undo(where) {
  if (!await sure("Take back the last import? Notes that you changed since then are kept.", "Undo it")) return;
  const u = await busy(() => ask("/api/undo", { Latest: where.id === "done" }), where);
  if (!u) return;
  const text = [`${count(u.Removed, "file")} removed and ${u.Restored.toLocaleString("en")} put back as they were.`];
  if (u.Kept) text.push(`Kept, because you changed them: ${u.Kept.join(", ")}`);
  if (where.id === "done" && $("#show-result").dataset.what === "zip") text.push("The ZIP of that import is still there. Delete it yourself if you do not want it.");
  $("#done-title").textContent = "The import was undone";
  $("#done-text").replaceChildren(...text.map(t => el("p", { textContent: t })));
  $("#show-result").hidden = $("#undo-done").hidden = true;
  show("#done");
}
$("#undo-start").onclick = () => undo($("#last"));
$("#undo-done").onclick = () => undo($("#done"));
$("#again").onclick = () => start();

// The preview
const states = {
  "new": "New", "changed": "Has new messages or a new layout", "same": "Already in the archive", "edited": "Edited by you, stays as it is",
  "deleted": "Deleted by you, stays away", "moved": "Moved by you, updated where it is", "copy": "Same words as another chat", "left out": "Left out by you",
};
function notices(v) {
  const out = [];
  for (const f of v.Files) if (f.Problem) out.push(`${f.Name}: ${f.Problem}`);
  if (v.InsideOf) out.push("Your exports lie inside the vault. Obsidian and your backups will carry them along. Another place is better.");
  if (v.Repeats) out.push(`${count(v.Repeats, "older or equal copy", "older or equal copies")} of the same chats left aside. The newest copy of each chat is used.`);
  if (v.Empty) out.push(`${count(v.Empty, "chat")} without any message left out.`);
  if (v.NotUnderstood) out.push(`${count(v.NotUnderstood, "entry", "entries")} in the export files could not be understood as a chat.`);
  const rest = Object.entries(v.NotUsed || {}).map(([why, n]) => `${why} (${n})`);
  if (rest.length) out.push(`Files not used: ${rest.join(", ")}.`);
  if (v.Aside) out.push(`Edited by you, so not updated: ${v.Aside.join(", ")}`);
  const strange = v.Rows.filter(r => r.unknown).length;
  if (strange) out.push(`${count(strange, "chat")} with parts of a kind this program does not know. Their notes say which.`);
  const commands = v.Rows.filter(r => r.commands).length;
  if (commands) out.push(`${count(commands, "chat")} with code that the Obsidian plugin Templater would run. If you use Templater, turn off “Trigger Templater on new file creation” before you add the notes.`);
  const secrets = v.Rows.reduce((n, r) => n + r.secrets, 0);
  if (secrets) out.push(`${count(secrets, "password, key or card number", "passwords, keys or card numbers")} taken out.`);
  return out;
}
function take(v) {
  view = v;
  const parts = [`${count(v.Rows.length, "chat")} found`];
  if (v.New) parts.push(`${count(v.New, "new note")}`);
  if (v.Changed) parts.push(`${count(v.Changed, "note")} updated`);
  if (v.Removed) parts.push(`${count(v.Removed, "note")} removed`);
  const total = v.New + v.Changed + v.Removed;
  if (!total) parts.push("nothing new to write");
  $("#summary").textContent = parts.join(", ") + ".";
  const notes = notices(v), first = $("#notices ul").childElementCount !== notes.length;
  $("#notices").hidden = !notes.length;
  $("#notices summary").textContent = `What was left out or needs a look (${notes.length})`;
  $("#notices ul").replaceChildren(...notes.map(t => el("li", { textContent: t })));
  if (first) $("#notices").open = v.InsideOf || !!v.Aside || v.Rows.some(r => r.commands) || v.Files.some(f => f.Problem);
  $("#target").textContent = (v.Example ? "Made-up examples. " : "") + `To ${v.Target}` +
    (v.VaultNotes ? `. ${count(v.VaultNotes, "note")} in your vault checked for equal names.` : "");
  $("#write").textContent = total ? `Write ${count(total, "note")}` : "Nothing to write";
  $("#write").disabled = !total && !v.Rows.some(r => r.key in pick);
}
function filters() {
  const fill = (id, all, values, name = v => v) =>
    $(id).replaceChildren(el("option", { value: "", textContent: all }), ...[...new Set(values)].map(v => el("option", { value: v, textContent: name(v) })));
  fill("#service", "Every service", view.Rows.map(r => r.service).sort());
  fill("#month", "Every month", view.Rows.map(r => r.day.slice(0, 7)).sort().reverse(), m => m || "No date");
  fill("#state", "Every state", Object.keys(states).filter(s => view.Rows.some(r => r.state === s)), s => states[s]);
}
function shown() {
  const [service, month, st] = ["#service", "#month", "#state"].map(id => $(id));
  return view.Rows.filter(r => (!hits || hits.has(r.key)) && (!service.value || r.service === service.value) &&
    (!month.selectedIndex || r.day.slice(0, 7) === month.value) && (!st.value || r.state === st.value)).reverse();
}
function item(r) {
  const box = el("input", { type: "checkbox", checked: r.take, ariaLabel: "Take " + r.title });
  const about = [r.day || "no date", r.service, count(r.messages, "message"), states[r.state] || r.state];
  if (r.copy) about[3] = (r.state === "copy" ? "" : about[3] + " · ") + `${states.copy}: ${r.copy}`;
  if (r.short && r.take) about.push("short, stays in the month note");
  const open = el("button", { type: "button" }, el("b", { textContent: r.title }), el("span", { textContent: about.join(" · ") }));
  if (r.topics?.length) open.append(el("span", { textContent: "Topics: " + r.topics.join(", ") }));
  const found = hits?.get(r.key);
  if (found) open.append(el("span", { className: "found" }, ...found.map((t, i) => i % 2 ? el("mark", { textContent: t }) : t)));
  const e = el("div", { className: "item" + (r.take ? "" : " off") + (r.key === chosen ? " on" : "") }, box, open);
  box.onchange = () => tick([r], box.checked);
  open.onclick = () => read(r);
  return e;
}
function list(top) {
  if (top) limit = 200;
  const rows = shown(), box = $("#list"), at = top ? 0 : box.scrollTop;
  box.replaceChildren(...rows.slice(0, limit).map(item));
  if (!rows.length) box.append(el("p", { className: "empty", textContent: "No chat fits." }));
  if (rows.length > limit) {
    box.append(el("button", { type: "button", className: "plain", textContent: `Show more (${rows.length - limit} left)`, onclick: () => { limit += 200; list(); } }));
  }
  box.scrollTop = at;
  $("#shown").textContent = `${count(rows.length, "chat")} shown, ${rows.filter(r => r.take).length.toLocaleString("en")} ticked`;
  $("#all").disabled = $("#none").disabled = !rows.length;
}
let planning = 0, timer;
function tick(rows, on) {
  for (const r of rows) { r.take = on; pick[r.key] = on; }
  $("#write").disabled = true;
  const mine = ++planning, at = document.activeElement?.closest(".item") && [...$("#list").children].indexOf(document.activeElement.closest(".item"));
  list();
  if (at >= 0) $("#list").children[at]?.querySelector("input")?.focus();
  clearTimeout(timer);
  timer = setTimeout(async () => {
    try {
      const v = await ask("/api/plan", question());
      if (mine !== planning) return;
      const focused = [...$("#list").children].indexOf(document.activeElement?.closest(".item"));
      take(v);
      list();
      if (focused >= 0) $("#list").children[focused]?.querySelector("input")?.focus();
    } catch (e) { $("#preview .error").textContent = e.message; }
  }, 350);
}
$("#all").onclick = () => tick(shown(), true);
$("#none").onclick = () => tick(shown(), false);
for (const id of ["#service", "#month", "#state"]) $(id).onchange = () => list(true);
let searching = 0, wait;
$("#find").oninput = () => {
  clearTimeout(wait);
  const mine = ++searching, q = $("#find").value.trim();
  wait = setTimeout(async () => {
    try {
      const found = q ? new Map((await ask("/api/search?q=" + encodeURIComponent(q))).map(h => [h.Key, h.Found])) : null;
      if (mine !== searching) return;
      hits = found;
      list(true);
    } catch (e) { $("#preview .error").textContent = e.message; }
  }, 200);
};
$("#back").onclick = () => start();

let reading = 0;
async function read(r) {
  chosen = r.key;
  const mine = ++reading, at = [...$("#list").children].indexOf(document.activeElement?.closest(".item"));
  list();
  if (at >= 0) $("#list").children[at]?.querySelector("button")?.focus();
  const box = $("#chat");
  let c;
  try { c = await ask("/api/chat?key=" + encodeURIComponent(r.key)); } catch (e) {
    if (mine === reading) box.replaceChildren(el("p", { className: "error", textContent: e.message }));
    return;
  }
  if (mine !== reading) return;
  const talk = el("div"), limitAt = 200;
  const add = from => {
    for (const m of c.Messages.slice(from, from + limitAt)) {
      const text = el("div", { innerHTML: m.HTML }); // made safe by the program
      for (const a of text.querySelectorAll("a")) { a.target = "_blank"; a.rel = "noreferrer"; }
      const said = el("article", { className: "said" + (m.Who === "You" ? " you" : "") }, el("h3", { textContent: [m.Who, m.At].filter(Boolean).join(" · ") }), text);
      if (m.Files?.length) said.append(el("p", { className: "hint", textContent: "Files: " + m.Files.join(", ") }));
      talk.append(said);
    }
    if (from + limitAt < c.Messages.length) {
      talk.append(el("button", { type: "button", className: "plain", textContent: "Show more messages", onclick() { this.remove(); add(from + limitAt); } }));
    }
  };
  add(0);
  if (c.Docs?.length) talk.append(el("p", { className: "hint", textContent: "Documents in the note: " + c.Docs.join(", ") }));
  const where = !c.Note ? "Nothing is written for this chat now." : c.Path + (r.short ? ". This chat is short, so it stands inside the month note." : "");
  const note = el("div", { hidden: true }, el("p", { className: "path", textContent: where }));
  if (c.Note) note.append(el("pre", { id: "raw", textContent: c.Note }));
  const tabs = [["Chat", talk], ["Note as it will be written", note]].map(([name, part], i) => {
    const b = el("button", { type: "button", textContent: name, ariaPressed: String(!i) });
    b.onclick = () => {
      talk.hidden = part !== talk; note.hidden = part !== note;
      for (const t of tabs) t.ariaPressed = String(t === b);
    };
    return b;
  });
  box.replaceChildren(el("h2", { textContent: c.Title }), el("div", { className: "tabs" }, ...tabs), talk, note);
  box.scrollTop = 0;
}

$("#write").onclick = async () => {
  const vault = mode() === "vault" && !view.Example;
  if (vault && !await sure(`Write into your vault, in ${view.Target}? A backup ZIP of the whole vault is made first.`, "Back up and write")) return;
  const d = await busy(() => ask("/api/import", { Number: view.Number }), $("#preview"));
  if (!d) return;
  $("#done-title").textContent = d.Notes ? `${count(d.Notes, "note")} written` : "Your choices were saved";
  const text = [];
  if (d.Zip) {
    text.push(`The ZIP is ${d.Zip}`, `The same notes lie unzipped in ${d.Folder}`,
      "To use them, unzip the ZIP into your vault folder. It adds one folder. Then open the note “Life archive home” in Obsidian.",
      "Keep the Output folder. The next import looks there to see what you already have.");
    if (d.Again) text.push("Did you add an earlier ZIP to your vault and write in its notes? This ZIP would replace those notes. Choose “Straight into my vault” instead, which keeps what you wrote.");
  } else {
    text.push(`They are in ${d.Folder}`, `The backup is ${d.Backup}`, "In Obsidian, open the note “Life archive home”.");
  }
  $("#done-text").replaceChildren(...text.map(t => el("p", { textContent: t })));
  const b = $("#show-result");
  b.hidden = $("#undo-done").hidden = false;
  b.dataset.what = d.Zip ? "zip" : "output";
  b.textContent = d.Zip ? "Show the ZIP" : "Open the folder";
  b.onclick = () => ask("/api/show", { What: b.dataset.what }).catch(e => { $("#done .error").textContent = e.message; });
  show("#done");
};

// The program stops when no page holds this line open.
(async function stay() {
  for (;;) {
    try {
      const r = await fetch("/api/stay", { headers: { "X-Importer": "1" } });
      const body = r.body.getReader();
      while (!(await body.read()).done);
    } catch { /* try again */ }
    await new Promise(r => setTimeout(r, 1000));
  }
})();
start().catch(e => { $("#form .error").textContent = e.message; });
