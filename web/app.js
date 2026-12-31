"use strict";
const $ = (s, from = document) => from.querySelector(s);
const el = (tag, props = {}, ...inside) => {
  const e = Object.assign(document.createElement(tag), props);
  e.append(...inside);
  return e;
};
const count = (n, one, many = one + "s") => `${n.toLocaleString("en")} ${n === 1 ? one : many}`;
const size = n => n < 1e6 ? `${Math.ceil(n / 1e3)} KB` : n < 1e9 ? `${(n / 1e6).toFixed(n < 1e7 ? 1 : 0)} MB` : `${(n / 1e9).toFixed(1)} GB`;

const send = (path, body) => fetch(path, {
  method: body ? "POST" : "GET",
  headers: { "X-Importer": "1" },
  body: body && JSON.stringify(body),
}).catch(() => { throw Error("The program has stopped. Start it again."); });
async function ask(path, body) {
  const r = await send(path, body);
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
  $("#photos").value = s.Photos;
  $("#copy").checked = s.CopyPhotos;
  $("#me").value = s.Me;
  $("#replace").checked = $("#restore").checked = false;
  $("#example-line").hidden = !state.Examples;
  $("#suggest").textContent = "Use " + state.Suggest;
  $("#about").textContent = `Version ${state.Version}. Settings and output are in ${state.Base}`;
  $("#guide").hidden = !state.Guide;
  lastImport();
  for (const e of document.querySelectorAll(".error")) e.textContent = "";
  modeText();
  show("#start");
}
function lastImport() {
  $("#last").hidden = !state.Last;
  if (state.Last) {
    $("#last p").textContent = state.Last.Finished
      ? `Last import: ${count(state.Last.Notes, "note")}, ${state.Last.Name.slice(0, 10)}.`
      : "The last import stopped half way. Undo it before you start a new one.";
  }
}
const question = () => ({
  Exports: $("#exports").value, Mode: mode(), Vault: $("#vault").value, Folder: $("#folder").value,
  Short: Math.max(0, Math.round(+$("#short").value) || 0), HideSecrets: $("#secrets").checked,
  Photos: $("#photos").value, CopyPhotos: $("#copy").checked, Me: $("#me").value,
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
  if (!v) { // an import that stopped half way may be in the way, and its undo is on this page
    state = await ask("/api/state");
    return lastImport();
  }
  if (!v.Rows.length) {
    $("#form .error").textContent = ["No chats, messages or photos were found.", ...notices(v)].join(" ");
    return;
  }
  hits = chosen = null;
  $("#find").value = "";
  take(v);
  filters();
  list(true);
  $("#chat").replaceChildren(el("p", { className: "empty", textContent: "Pick a line to read it here." }));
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
  $("#show-result").hidden = $("#undo-done").hidden = $("#share").hidden = true;
  show("#done");
}
$("#undo-start").onclick = () => undo($("#last"));
$("#undo-done").onclick = () => undo($("#done"));
$("#again").onclick = () => start();

// The preview
const states = {
  "new": "New", "changed": "Has new messages or a new layout", "same": "Already in the archive", "edited": "Edited by you, stays as it is",
  "deleted": "Deleted by you, stays away", "moved": "Moved out of the archive by you, stays as it is", "copy": "Same words as another chat", "left out": "Left out by you",
  "request": "Message request, left out unless you tick it",
};
function notices(v) {
  const out = [];
  if (v.NoName) out.push("The exports do not say which name on Facebook is yours, so your own messages show your name in place of “You”. Go back and write it under More choices.");
  for (const f of v.Files) if (f.Problem) out.push(`${f.Name}: ${f.Problem}`);
  if (v.InsideOf) out.push("Your exports lie inside the vault. Obsidian and your backups will carry them along. Another place is better.");
  if (v.Repeats) out.push(`${count(v.Repeats, "older or equal copy", "older or equal copies")} of the same chats left aside. The newest copy of each chat is used.`);
  if (v.Twins) out.push(`${count(v.Twins, "exact copy", "exact copies")} of photos left aside. The photo notes say where the copies are.`);
  if (v.Fuller) out.push(`${count(v.Fuller, "month")} of messages left as they are, because the archive has more of them than these exports.`);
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
  const of = (...services) => v.Rows.filter(r => services.includes(r.service)).length;
  const kinds = [[of("Claude", "ChatGPT"), "chat"], [of("Messenger"), "conversation"], [of("Facebook"), "page of posts", "pages of posts"], [of("Photos"), "month of photos", "months of photos"]];
  const parts = [kinds.filter(([n]) => n).map(k => count(...k)).join(", ") + " found"];
  if (v.Me) parts.push(`“You” is ${v.Me}`);
  if (v.New) parts.push(`${count(v.New, "new note")}`);
  if (v.Changed) parts.push(`${count(v.Changed, "note")} updated`);
  if (v.Removed) parts.push(`${count(v.Removed, "note")} removed`);
  if (v.Copies) parts.push(`${count(v.Copies, "photo")} to copy (${size(v.CopySize)})`);
  const total = v.New + v.Changed + v.Removed;
  if (!total && !v.Copies) parts.push("nothing new to write");
  $("#summary").textContent = parts.join(", ") + ".";
  const notes = notices(v), first = $("#notices ul").childElementCount !== notes.length;
  $("#notices").hidden = !notes.length;
  $("#notices summary").textContent = `What was left out or needs a look (${notes.length})`;
  $("#notices ul").replaceChildren(...notes.map(t => el("li", { textContent: t })));
  if (first) $("#notices").open = v.InsideOf || !!v.Aside || v.Rows.some(r => r.commands) || v.Files.some(f => f.Problem);
  $("#target").textContent = (v.Example ? "Made-up examples. " : "") + `To ${v.Target}` +
    (v.VaultNotes ? `. ${count(v.VaultNotes, "note")} in your vault checked for equal names.` : "");
  $("#write").textContent = !total && !v.Copies ? "Nothing to write" : `Write ${count(total, "note")}` + (v.Copies ? ` and copy ${count(v.Copies, "photo")}` : "");
  $("#write").disabled = !total && !v.Copies && !v.Rows.some(r => r.key in pick);
}
const between = r => r.service === "Messenger" || r.service === "Facebook";
// A conversation belongs to every month from its first to its last message.
function months(r) {
  const out = [r.day.slice(0, 7)];
  if (!between(r) || !r.day) return out;
  for (let [y, m] = out[0].split("-").map(Number); out.at(-1) < r.last.slice(0, 7);) {
    if (++m > 12) { m = 1; y++; }
    out.push(`${String(y).padStart(4, "0")}-${String(m).padStart(2, "0")}`);
  }
  return out;
}
const latest = r => between(r) ? r.last : r.day;
function filters() {
  const fill = (id, all, values, name = v => v) =>
    $(id).replaceChildren(el("option", { value: "", textContent: all }), ...[...new Set(values)].map(v => el("option", { value: v, textContent: name(v) })));
  fill("#service", "Every service", view.Rows.map(r => r.service).sort());
  fill("#month", "Every month", view.Rows.flatMap(months).sort().reverse(), m => m || "No date");
  fill("#state", "Every state", Object.keys(states).filter(s => view.Rows.some(r => r.state === s)), s => states[s]);
}
function shown() {
  const [service, month, st] = ["#service", "#month", "#state"].map(id => $(id));
  return view.Rows.filter(r => (!hits || hits.has(r.key)) && (!service.value || r.service === service.value) &&
    (!month.selectedIndex || (between(r) ? r.day.slice(0, 7) <= month.value && month.value <= r.last.slice(0, 7) : r.day.slice(0, 7) === month.value)) &&
    (!st.value || r.state === st.value)).reverse().sort((a, b) => latest(b).localeCompare(latest(a)));
}
function item(r) {
  const box = el("input", { type: "checkbox", checked: r.take, ariaLabel: "Take " + r.title });
  const day = between(r) && r.last !== r.day ? `${r.day || "no date"} to ${r.last}` : r.day || "no date";
  const about = [r.service === "Photos" ? r.day.slice(0, 7) || "no date" : day, r.service, count(r.messages, { Photos: "photo or video", Facebook: "post" }[r.service] || "message", { Photos: "photos and videos" }[r.service]), states[r.state] || r.state];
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
  if (!rows.length) box.append(el("p", { className: "empty", textContent: "Nothing fits." }));
  if (rows.length > limit) {
    box.append(el("button", { type: "button", className: "plain", textContent: `Show more (${rows.length - limit} left)`, onclick: () => { limit += 200; list(); } }));
  }
  box.scrollTop = at;
  $("#shown").textContent = `${rows.length.toLocaleString("en")} shown, ${rows.filter(r => r.take).length.toLocaleString("en")} ticked`;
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

// A picture is fetched when it comes into view, and let go when another chat opens.
const pictures = new Set();
const near = new IntersectionObserver(all => {
  for (const { isIntersecting, target } of all) {
    if (!isIntersecting) continue;
    near.unobserve(target);
    send(target.dataset.from).then(async r => {
      if (!r.ok) throw Error();
      const at = URL.createObjectURL(await r.blob());
      if (!target.isConnected) return URL.revokeObjectURL(at);
      pictures.add(at);
      target.onerror = () => target.remove();
      target.src = at;
    }).catch(() => target.remove());
  }
}, { rootMargin: "300px" });
function photo(from, name) {
  const e = el("img", { alt: name, className: "photo" });
  e.dataset.from = from;
  near.observe(e);
  return e;
}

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
  near.disconnect();
  for (const at of pictures) URL.revokeObjectURL(at);
  pictures.clear();
  const talk = el("div");
  const add = (messages, from) => {
    messages.forEach((m, i) => {
      const text = el("div", { innerHTML: m.HTML }); // made safe by the program
      for (const a of text.querySelectorAll("a")) { a.target = "_blank"; a.rel = "noreferrer"; }
      const said = el("article", { className: "said" + (m.Who === "You" ? " you" : "") }, el("h3", { textContent: [m.Who, m.At].filter(Boolean).join(" · ") }), text);
      if (m.Links?.length) said.append(el("p", { className: "hint", textContent: "Link: " + m.Links.join(" ") }));
      if (m.Files?.length) said.append(el("p", { className: "hint", textContent: (r.service === "Photos" ? "" : "Files: ") + m.Files.join(", ") }));
      m.Pics?.forEach((shows, n) => { if (shows) said.append(photo(`/api/photo?key=${encodeURIComponent(r.key)}&message=${from + i}&file=${n}`, m.Files[n])); });
      if (m.Small?.length) said.append(el("p", { className: "hint", textContent: m.Small.join("; ") }));
      talk.append(said);
    });
    const next = from + messages.length;
    if (next < c.Total) {
      const more = el("button", { type: "button", className: "plain", textContent: `Show more (${(c.Total - next).toLocaleString("en")} left)` });
      more.onclick = async () => {
        more.disabled = true;
        try {
          const part = await ask(`/api/chat?key=${encodeURIComponent(r.key)}&from=${next}`);
          more.remove();
          add(part.Messages, next);
        } catch (e) { more.replaceWith(el("p", { className: "error", textContent: e.message })); }
      };
      talk.append(more);
    }
  };
  add(c.Messages, 0);
  if (c.Docs?.length) talk.append(el("p", { className: "hint", textContent: "Documents in the note: " + c.Docs.join(", ") }));
  const where = !c.Note ? "Nothing is written for this now." : c.Path + (c.More ? `, and ${count(c.More, "note")} for other months` : "") + (r.short ? ". This chat is short, so it stands inside the month note." : "");
  const note = el("div", { hidden: true }, el("p", { className: "path", textContent: where }));
  if (c.Note) note.append(el("pre", { id: "raw", textContent: c.Note }));
  const tabs = [[r.service === "Photos" ? "Photos" : between(r) ? "Messages" : "Chat", talk], ["Note as it will be written", note]].map(([name, part], i) => {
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
  $("#done-title").textContent = d.Notes || d.Copies ? `${count(d.Notes, "note")} written` + (d.Copies ? `, ${count(d.Copies, "photo")} copied` : "") : "Your choices were saved";
  const text = [];
  if (d.Zip) {
    text.push(`The ZIP is ${d.Zip}`, `The same notes lie unzipped in ${d.Folder}`,
      "To use them, unzip the ZIP into your vault folder. It adds one folder. Then open the note “Life archive home” in Obsidian.",
      "Keep the Output folder. The next import looks there to see what you already have.");
    if (d.Again) text.push("Did you add an earlier ZIP to your vault and write in its notes? This ZIP would replace those notes. Choose “Straight into my vault” instead, which keeps what you wrote.");
  } else {
    text.push(`They are in ${d.Folder}`, `The backup is ${d.Backup}`);
    if (d.LeftOut) text.push(`The backup does not hold ${d.LeftOut.slice(0, 10).join(", ")}${d.LeftOut.length > 10 ? ` and ${d.LeftOut.length - 10} more` : ""}, because ${d.LeftOut.length > 1 ? "they are links" : "it is a link"} to another place. The import did not touch ${d.LeftOut.length > 1 ? "them" : "it"}.`);
    text.push("In Obsidian, open the note “Life archive home”.");
  }
  if (d.Private) text.push("Messages, people and photos are in the folder “Private”. Do not hand that folder on. “Make a copy to share” gives you a ZIP without it.");
  $("#share").hidden = !d.Private;
  $("#done-text").replaceChildren(...text.map(t => el("p", { textContent: t })));
  const b = $("#show-result");
  b.hidden = $("#undo-done").hidden = false;
  b.dataset.what = d.Zip ? "zip" : "output";
  b.textContent = d.Zip ? "Show the ZIP" : "Open the folder";
  b.onclick = () => ask("/api/show", { What: b.dataset.what }).catch(e => { $("#done .error").textContent = e.message; });
  show("#done");
};

$("#share").onclick = async () => {
  const at = await busy(() => ask("/api/share", {}), $("#done"));
  if (!at) return;
  $("#done-text").append(el("p", { textContent: `The copy to share is ${at}` }));
  ask("/api/show", { What: "share" }).catch(e => { $("#done .error").textContent = e.message; });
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
