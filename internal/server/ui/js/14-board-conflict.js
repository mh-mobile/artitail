// ==== Board conflicts: compare each branch to the draft's actual base before replacing a whole board ====
// IDs remain Map keys and text. Unknown properties are compared too; no change is automatically merged.
function bdChangeIndex(items) {
  const out = new Map();
  for (const item of items || []) {
    if (!item || typeof item !== "object" || typeof item.id !== "string" || out.has(item.id)) throw Error(t("ボードの変更を比較できません"));
    out.set(item.id, item);
  }
  return out;
}
const BD_CHANGE_FIELDS = {
  text: "本文", label: "ラベル", url: "リンク先", file: "ファイル", type: "種類",
  x: "横位置", y: "縦位置", width: "幅", height: "高さ", color: "色", background: "背景", backgroundStyle: "背景の表示",
  fromNode: "始点", toNode: "終点", fromSide: "始点の辺", toSide: "終点の辺", fromEnd: "始点の矢印", toEnd: "終点の矢印"
};
function bdChangeFields(before, after, skip = []) {
  const value = (o, k) => o && Object.hasOwn(o, k) ? o[k] : undefined;
  return [...new Set([...Object.keys(before || {}), ...Object.keys(after || {})])].filter(k => !skip.includes(k))
    .sort().filter(k => canon(value(before, k)) !== canon(value(after, k))).map(k => ({ field: k,
      label: Object.hasOwn(BD_CHANGE_FIELDS, k) ? t(BD_CHANGE_FIELDS[k]) : k, before: value(before, k), after: value(after, k) }));
}
const bdChangeWords = n => String((n?.type === "link" ? n.url : n?.type === "file" ? bdPicLike(n.file) ? n.file : bdTitle(n) : bdWords(n)) ?? "");
function bdChanges(base, next, baseName, nextName) {
  const changes = [];
  for (const [kind, list] of [["node", "nodes"], ["edge", "edges"]]) {
    const a = bdChangeIndex(base[list]), b = bdChangeIndex(next[list]);
    for (const id of new Set([...a.keys(), ...b.keys()])) {
      const before = a.get(id), after = b.get(id), fields = bdChangeFields(before, after, ["id"]);
      if (before && after && !fields.length) continue;
      const tags = !before ? ["新規"] : !after ? ["削除された"] : [...new Set(fields.map(({ field: k }) => {
        if (kind === "node" && ["x", "y"].includes(k)) return "移動";
        if (kind === "node" && ["width", "height"].includes(k)) return "サイズ変更";
        if (kind === "edge" && ["fromNode", "toNode", "fromSide", "toSide"].includes(k)) return "接続変更";
        if (["text", "label", "url", "file", "type"].includes(k)) return "内容変更";
        if (["color", "background", "backgroundStyle", "fromEnd", "toEnd"].includes(k)) return "見た目の変更";
        return "その他の変更";
      }))];
      const item = after || before;
      const words = kind === "node" ? bdChangeWords(item) : item.label || `${item.fromNode} → ${item.toNode}`;
      changes.push({ key: kind + "/" + id, kind, id, title: String(words || id).slice(0, 120), tags, fields, before: base, after: next });
    }
    // Only relative order of surviving objects: an insertion/removal already has its own row.
    const oldOrder = [...a.keys()].filter(id => b.has(id)), newOrder = [...b.keys()].filter(id => a.has(id));
    if (canon(oldOrder) !== canon(newOrder)) changes.push({ key: "order/" + list, kind: "board", title: t(list === "nodes" ? "ノードの重なり順" : "線の重なり順"),
      tags: ["順序変更"], fields: [{ label: t("順序"), before: oldOrder, after: newOrder }] });
  }
  const fields = bdChangeFields(base, next, ["nodes", "edges"]);
  if (baseName !== undefined && nextName !== undefined && baseName !== nextName) fields.unshift({ label: t("ボードのファイル"), before: baseName, after: nextName });
  if (fields.length) changes.push({ key: "board", kind: "board", title: t("ボード全体"), tags: ["その他の変更"], fields });
  return changes;
}
function bdChangeValue(field, value, board) {
  if (value === undefined) return t("なし");
  if (["fromNode", "toNode"].includes(field) && board) {
    const n = bdNode(board, value), words = n && bdChangeWords(n);
    if (words) return `${words.slice(0, 120)} (${value})`;
  }
  return typeof value === "string" ? value : canon(value);
}
function bdChangeSection(title, changes, shared) {
  return el("section", {}, el("h3", { textContent: title }), ...(changes.length ? changes.map(c => {
    const both = shared.has(c.key);
    return el("details", { className: "board-change" + (both ? " both" : "") },
      el("summary", {}, el("b", { textContent: c.title }), el("span", { className: "change-tags", textContent: c.tags.map(x => t(x)).join(" · ") }),
        ...(both ? [el("span", { className: "change-both", textContent: t("同じ対象を両方で変更") })] : [])),
      ...(c.id === undefined ? [] : [el("p", { className: "files", textContent: t(c.kind === "node" ? "ノード：{0}" : "線：{0}", c.id) })]),
      ...c.fields.map(f => el("div", { className: "change-field" }, el("b", { textContent: f.label }),
        el("div", { className: "change-values" },
          el("div", {}, el("small", { textContent: t("基準版") }), el("pre", { textContent: bdChangeValue(f.field, f.before, c.before) })),
          el("div", {}, el("small", { textContent: t("変更後") }), el("pre", { textContent: bdChangeValue(f.field, f.after, c.after) }))))));
  }) : [el("p", { className: "files", textContent: t("変更はありません") })]));
}

async function bdConflictRead(art, draft, signal) {
  const get = async url => {
    const r = await reach(url, { signal, cache: "no-store" });
    if (!r.ok) throw Error(t("比較に必要な版を読み込めませんでした（HTTP {0}）", r.status));
    return r;
  };
  const m = (await (await get("/api/artifacts/" + encodeURIComponent(art))).json().catch(cut)).artifact;
  const latest = m?.versions?.find(v => v.version === m.version), was = m?.versions?.find(v => v.version === draft.base);
  if (m?.id !== art || !latest || !Number.isInteger(m.version)) throw Error(t("ボードの変更を比較できません"));
  // Compared with the newest board (a page over it: the board under it), saved over the latest. The pictures the
  // draft shows of its base go with it (keep_files keeps the latest's alone): a board's of the same name win, a page's don't
  const board = m.versions.filter(v => /\.canvas$/i.test(v.entry)).at(-1);
  const carry = Object.keys(bdShown(draft.board, Object.fromEntries((was?.files || []).map(f => [f, 1]))))
    .filter(f => !draft.files?.[f] && f !== draft.name && (board !== latest || !latest.files?.includes(f)));
  // These two won't pass by trying again: the error names the latest, to overwrite without the comparison
  const never = text => Object.assign(Error(text), { version: m.version, carry, page: board !== latest });
  if (!board || board !== latest && board.version <= draft.base) throw never(t("最新版はボードではないため比較できません"));
  const read = async v => {
    if (!v || !/\.canvas$/i.test(v.entry)) throw never(t("基準版が見つからないため比較できません"));
    const b = boardRead(await (await get(fileURL(art, v.version, v.entry))).text().catch(cut));
    if (!b) throw Error(t("ボードの変更を比較できません"));
    return b;
  };
  // Normal drafts keep their true baseline. A restored old board has no `was`: read draft.base, not the restored board.
  const cached = typeof draft.was === "string" ? boardRead(draft.was) : null;
  const [base, current] = await Promise.all([cached || read(was), read(board)]);
  const baseName = cached ? draft.name : was.entry;
  return { version: m.version, board: board.version, current, name: board.entry, carry,
    remote: bdChanges(base, current, baseName, board.entry), local: bdChanges(base, draft.board, baseName, draft.name) };
}

// The latest a page (an agent's, there before the draft was saved too): said so, not "came while saving"
function bdConflictHead(head, dialog, page) {
  head.textContent = t(page ? "最新版はボードではありません" : "保存する間に新しい版が出ました");
  dialog.ariaLabel = head.textContent;
}

function bdConflict() {
  if (!bd?.draft || !bd.box.isConnected) return;
  const owner = bd, art = bd.art, draft = bd.draft, signature = canon(draft), ctl = new AbortController();
  const valid = () => bd === owner && bd.box.isConnected && parseHash().id === art && bd.draft === draft && canon(bd.draft) === signature && !bd.busy;
  const status = el("p", { className: "files", role: "status", textContent: t("変更を読み込み中…") });
  const content = el("div", { className: "board-changes" });
  const cancel = el("button", { type: "button", textContent: t("キャンセル"), onclick: () => dialog.close() });
  const retry = el("button", { type: "button", textContent: t("もう一度"), hidden: true, onclick: () => {
    dialog.close(); if (bd === owner && parseHash().id === art) bdConflict();
  } });
  const stale = () => {
    status.textContent = t("下書きか表示中のボードが変わりました。比較をやり直してください。");
    retry.hidden = false; overwrite.disabled = discard.disabled = true;
  };
  const discard = el("button", { type: "button", className: "go danger", textContent: t("下書きを捨てる"), disabled: true });
  const overwrite = el("button", { type: "button", className: "go", textContent: t("上書きして保存"), disabled: true });
  const head = el("h2");
  const dialog = el("dialog", { className: "dlg board-conflict" }, head,
    el("p", { className: "files", textContent: t("下書きはそのままです。上書きしても、出た版は版の一覧に残ります。") }),
    el("p", { className: "files", textContent: t("上書きすると、ボード全体が下書きの内容に置き換わります。変更の自動統合は行いません。") }),
    el("p", { className: "files", textContent: t("画像など別ファイルの中身は、この比較には含まれません。") }),
    status, content, el("div", { className: "row" }, cancel, retry, discard, overwrite));
  bdConflictHead(head, dialog, bdUnderPage()); // as known here, till the server says
  // version: the latest seen (result: as compared)
  const act = (version, result, carry) => {
    overwrite.disabled = discard.disabled = false;
    overwrite.onclick = () => {
      if (!valid()) return stale();
      dialog.close();
      // Pin the version actually reviewed: a newer publish must produce another 409, never a blind overwrite.
      bdSave(version, carry);
    };
    discard.onclick = () => {
      if (!valid()) return stale();
      if (!confirm(t("下書きを捨てますか？"))) return;
      dialog.close();
      if (result?.board === version && bd.latest <= version) { // the latest board, as compared (a page: shown by bdDiscard)
        bdSeq++; Object.assign(bd, { v: version, latest: version, want: version, name: result.name, read: result.current });
      }
      bdDiscard();
      fetchOne(art);
    };
  };
  const leave = () => dialog.close();
  addEventListener("hashchange", leave);
  dialog.addEventListener("close", () => { ctl.abort(); removeEventListener("hashchange", leave); dialog.remove(); });
  document.body.append(dialog);
  dialog.showModal();
  const ready = bdConflictRead(art, draft, ctl.signal).then(result => {
    if (!dialog.open || ctl.signal.aborted) return;
    if (!valid()) return stale();
    const localKeys = new Set(result.local.map(c => c.key)), shared = new Set(result.remote.filter(r => localKeys.has(r.key)).map(r => r.key));
    const page = result.board !== result.version;
    bdConflictHead(head, dialog, page);
    status.textContent = page ? t("最新版 v{0} はボードではないため、ボードの v{1} と比べます。", result.version, result.board) +
      t("基準 v{0} と比較：ボード v{1} ／ 下書き。同じ対象を両方で変更：{2} 件", draft.base, result.board, shared.size)
      : t("基準 v{0} と比較：最新版 v{1} ／ 下書き。同じ対象を両方で変更：{2} 件", draft.base, result.board, shared.size);
    content.replaceChildren(bdChangeSection(page ? t("ボード v{0} の変更（{1} 件）", result.board, result.remote.length) : t("最新版の変更（{0} 件）", result.remote.length), result.remote, shared),
      bdChangeSection(t("下書きの変更（{0} 件）", result.local.length), result.local, shared));
    act(result.version, result, result.carry);
  }).catch(error => {
    if (!dialog.open || ctl.signal.aborted) return;
    status.textContent = error.message || t("ボードの変更を比較できません");
    retry.hidden = false;
    // the base deleted, or the latest no board: else the draft could only be thrown away
    if (error.page !== undefined) bdConflictHead(head, dialog, error.page);
    if (Number.isInteger(error.version) && valid()) { status.textContent += t("。比較せずに上書きできます"); act(error.version, undefined, error.carry); }
  });
  return ready;
}
