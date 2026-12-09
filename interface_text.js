'use strict';

(() => {
 const get = id => document.getElementById(id);
 const openButton = get('toggleInterfaceText');
 const searchButton = get('copyOpenSearch');
 const panel = get('interfaceTextPanel');
 const inlineTools = get('copyInlineTools');
 const editor = get('copyInlineEditor');
 const replacementInput = get('copyInlineReplacement');
 const partSelect = get('copyInlinePart');
 const attributes = ['title', 'placeholder', 'aria-label', 'alt'];
 const pageNames = new Map([
  ['all', '跨页面通用'], ['shared', '公共区域'], ['time', 'Time plots'], ['box', 'Box plots'],
  ['qc', 'Quality Control'], ['runs', 'Combine runs'], ['crop', 'Crop runs'],
  ['continuous', 'Continuous runs'], ['editor', '界面文字管理']
 ]);
 const scopes = new Map([
  ['interfaceTextPanel', 'editor'], ['copyInlineTools', 'editor'], ['copyInlineEditor', 'editor'],
  ['timePanel', 'time'], ['timeSidebar', 'time'],
  ['boxPanel', 'box'], ['qcPanel', 'qc'], ['runPanel', 'runs'], ['cropPanel', 'crop'],
  ['continuousPanel', 'continuous'], ['tab_time', 'time'], ['tab_box', 'box'], ['tab_qc', 'qc'],
  ['tab_runs', 'runs'], ['tab_crop', 'crop'], ['tab_continuous', 'continuous']
 ]);
 const perPage = 35;
 const rulesKey = ({scope, source, template, position}) => JSON.stringify([scope, source, !!template, position || '']);
 const slots = text => [...text.matchAll(/\{([1-9][0-9]?)\}/g)];
 const maxFileBytes = 4 * 1024 * 1024;
 const catalog = new Map();
 const observed = new Map();
 const originals = new WeakMap();
 const originalAttributes = new WeakMap();
 let saved = new Map();
 let draft = new Map();
 let exact = new Map();
 let positions = new Map();
 let templates = new Map();
 let selected = '';
 let selectedPosition = '';
 let listPage = 0;
 let preview = false;
 let pending = false;
 let loaded = false;
 let inline = false;
 let edit = null;
 let searchReturn = null;
 let listUpdate = 0;

 function validRule(rule) {
  if (!rule || !pageNames.has(rule.scope) || typeof rule.source !== 'string' || !rule.source ||
      rule.source.trim() !== rule.source || [...rule.source].length > 12000 ||
      typeof rule.replacement !== 'string' || [...rule.replacement].length > 12000 ||
      rule.template !== undefined && typeof rule.template !== 'boolean') return false;
  if (rule.position !== undefined && (typeof rule.position !== 'string' ||
      rule.position && (rule.scope === 'all' || rule.template || !/^[\x20-\x7e]{1,512}$/.test(rule.position)))) return false;
  if (!rule.template) return true;
  const found = slots(rule.source);
  const unique = new Set(found.map(s => s[1]));
  return found.length > 0 && found.length <= 24 && unique.size === found.length &&
   [...rule.source.replace(/\{[1-9][0-9]?\}/g, '').trim()].length >= 2 &&
   found.every((s, n) => n === 0 || found[n - 1].index + found[n - 1][0].length !== s.index) &&
   slots(rule.replacement).every(s => unique.has(s[1]));
 }

 function decodeConfig(config) {
  if (!config || config.schema !== 1 || Object.keys(config).some(k => k !== 'schema' && k !== 'rules') ||
      !Array.isArray(config.rules) || config.rules.length > 4096) throw Error('文字配置文件的格式或条目数无效。');
  const next = new Map();
  for (const rule of config.rules) {
   if (!validRule(rule) || Object.keys(rule).some(k => !['scope', 'source', 'replacement', 'template', 'position'].includes(k))) {
    throw Error('有文字条目超出长度限制，或页面范围、动态占位符无效。');
   }
   const key = rulesKey(rule);
   if (next.has(key)) throw Error('文字配置包含重复条目。');
   next.set(key, {...rule, template: !!rule.template});
  }
  return next;
 }

 function parseTemplate(rule) {
  const chunks = rule.source.split(/\{[1-9][0-9]?\}/g);
  return {chunks, indexes: slots(rule.source).map(s => s[1]), replacement: rule.replacement,
   literalLength: chunks.join('').length};
 }

 function matchTemplate(text, rule) {
  const {chunks, indexes, replacement} = rule;
  const tail = chunks[chunks.length - 1];
  if (!text.startsWith(chunks[0]) || !text.endsWith(tail)) return undefined;
  const finish = text.length - tail.length;
  let start = chunks[0].length;
  const parts = new Map();
  for (let n = 0; n < indexes.length; n++) {
   const next = chunks[n + 1];
   const end = n === indexes.length - 1 ? finish : text.indexOf(next, start);
   if (end < start || end > finish) return undefined;
   parts.set(indexes[n], text.slice(start, end));
   start = end + next.length;
  }
  return replacement.replace(/\{([1-9][0-9]?)\}/g, (_, n) => parts.get(n));
 }

 function lookup(text, scope, position = '') {
  if (position) {
   const local = positions.get(scope + '\0' + position)?.get(text);
   if (local !== undefined) return local;
  }
  for (const segment of [scope, 'all']) {
   const direct = exact.get(segment)?.get(text);
   if (direct !== undefined) return direct;
   if (text.length > 12000) continue;
   for (const rule of templates.get(segment) || []) {
    const value = matchTemplate(text, rule);
    if (value !== undefined) return value;
   }
  }
  return text;
 }

 function setRules(rules) {
  exact = new Map();
  positions = new Map();
  templates = new Map();
  for (const rule of rules.values()) {
   if (rule.position) {
    const key = rule.scope + '\0' + rule.position;
    if (!positions.has(key)) positions.set(key, new Map());
    positions.get(key).set(rule.source, rule.replacement);
   } else if (rule.template) {
    if (!templates.has(rule.scope)) templates.set(rule.scope, []);
    templates.get(rule.scope).push(parseTemplate(rule));
   } else {
    if (!exact.has(rule.scope)) exact.set(rule.scope, new Map());
    exact.get(rule.scope).set(rule.source, rule.replacement);
   }
  }
  for (const list of templates.values()) list.sort((a, b) => b.literalLength - a.literalLength);
  scan(document.documentElement);
 }

 function scopeFor(el) {
  const status = el.closest('#status, #warningsCard');
  if (status) return document.body.dataset.feature || 'time';
  for (let node = el; node; node = node.parentElement) {
   const scope = scopes.get(node.id);
   if (scope) return scope;
  }
  return 'shared';
 }

 function collect(scope, text) {
  if (observed.size >= 4500 || text.length > 12000 || !/\p{L}/u.test(text)) return;
  const entry = {scope, source: text, template: false};
  const key = rulesKey(entry);
  if (!observed.has(key)) {
   observed.set(key, entry);
   if (panelOpen() && !listUpdate) listUpdate = setTimeout(() => { listUpdate = 0; drawList(); }, 150);
  }
 }

 function readable(el) {
  return el && !el.closest('[data-copy-ignore], script, style, textarea') &&
   (el.namespaceURI !== 'http://www.w3.org/2000/svg' || el.closest('text, title, desc'));
 }

 function positionFor(node, attribute = '') {
  const path = [];
  for (let current = node; current; current = current.parentElement) {
   if (current.id || current === document.body) {
    const anchor = current.id ? '#' + encodeURIComponent(current.id) : 'body';
    return anchor + '/' + path.reverse().join('/') + ':' + (attribute || 'text');
   }
   if (current.parentElement) path.push(Array.prototype.indexOf.call(current.parentElement.childNodes, current));
  }
  return '';
 }

 function rewrite(value, state, scope, catalogable, node, attribute) {
  if (!state || state.rendered !== value) state = {original: value, scope};
  const source = state.original.trim();
  state.rendered = state.original;
  if (source) {
   if (catalogable) collect(state.scope, source);
   const replacement = lookup(source, state.scope, positions.size ? positionFor(node, attribute) : '');
   if (source !== replacement) {
    const offset = state.original.indexOf(source);
    state.rendered = state.original.slice(0, offset) + replacement + state.original.slice(offset + source.length);
   }
  }
  return state;
 }

 function textNode(node) {
  const el = node.parentElement;
  if (!readable(el)) return;
  const state = rewrite(node.data, originals.get(node), scopeFor(el), !el.closest('[data-copy-no-catalog]'), node);
  originals.set(node, state);
  if (node.data === state.rendered) return;
  // An option without an explicit value normally derives it from its label.
  if (el.tagName === 'OPTION' && !el.hasAttribute('value')) el.value = el.value;
  node.data = state.rendered;
 }

 function elementAttributes(node) {
  if (node.closest('[data-copy-ignore], script, style')) return;
  let states = originalAttributes.get(node);
  for (const attr of attributes) {
   const value = node.getAttribute(attr);
   if (value === null) {
    states?.delete(attr);
    continue;
   }
   if (!states) originalAttributes.set(node, states = new Map());
   const state = rewrite(value, states.get(attr), scopeFor(node), !node.closest('[data-copy-no-catalog]'), node, attr);
   states.set(attr, state);
   if (value !== state.rendered) node.setAttribute(attr, state.rendered);
  }
 }

 function scan(node) {
  if (node.nodeType === 3) return textNode(node);
  if (node.nodeType !== 1 || node.matches('[data-copy-ignore], script, style')) return;
  elementAttributes(node);
  for (const child of node.childNodes) scan(child);
 }

 const observer = new MutationObserver(records => {
  const nodes = new Set();
  for (const record of records) {
   if (record.type !== 'childList') nodes.add(record.target);
   else for (const node of record.addedNodes) nodes.add(node);
  }
  for (const node of nodes) if (node.isConnected) scan(node);
 });

 function panelOpen() { return document.body.dataset.copyEditor === 'true'; }
 function showPanel(open) {
  document.body.dataset.copyEditor = String(open);
  searchButton.setAttribute('aria-expanded', String(open));
  if (open) {
   drawList();
   get('copyFind').focus();
   panel.scrollIntoView({block: 'nearest'});
  }
 }

 function message(text, error = false) {
  const el = get('copyMessage');
  el.textContent = text;
  el.className = 'status ' + (error ? 'error' : '');
  const inlineMessage = get('copyInlineMessage');
  inlineMessage.textContent = text;
  inlineMessage.className = error ? 'note error' : 'note';
 }

 function draftChanged(text) {
  if (preview) setRules(draft);
  drawList();
  message(text);
 }

 function useEntry(entry) {
  selected = rulesKey(entry);
  selectPosition(entry.position || '');
  get('copyScope').value = entry.scope;
  get('copySource').value = entry.source;
  get('copyTemplate').checked = !!entry.template;
  const existing = draft.get(selected);
  get('copyReplacement').value = existing ? existing.replacement : entry.source;
  drawList();
 }

 function selectPosition(position) {
  selectedPosition = position;
  get('copyLocation').hidden = !position;
  get('copyScope').disabled = !!position;
  get('copySource').readOnly = !!position;
  get('copyTemplate').disabled = !!position;
 }

 function readEntry() {
  return {scope: get('copyScope').value, source: get('copySource').value.trim(),
   replacement: get('copyReplacement').value, template: get('copyTemplate').checked,
   ...(selectedPosition ? {position: selectedPosition} : {})};
 }

 function stageRule(entry) {
  if (!validRule(entry)) return message('请填写有效的原文和范围。动态原文须含不同的占位符，中间用固定文字隔开。', true);
  const key = rulesKey(entry);
  if (!entry.position && entry.source === entry.replacement) draft.delete(key);
  else {
   if (!draft.has(key) && draft.size >= 4096) return message('文字配置最多可存 4096 条。', true);
   draft.set(key, entry);
  }
  return key;
 }

 function stageEntry() {
  const key = stageRule(readEntry());
  if (!key) return;
  selected = key;
  draftChanged('已加入草稿。可以预览，或应用并保存。');
 }

 function addText(parent, tag, text, className) {
  const el = document.createElement(tag);
  if (className) el.className = className;
  el.textContent = text;
  parent.append(el);
  return el;
 }

 function drawList() {
  if (!panelOpen()) return;
  const scope = get('copyPage').value;
  const query = get('copyFind').value.trim().toLocaleLowerCase();
  const changed = get('copyChanged').checked;
  const entries = new Map([...catalog, ...observed, ...draft]);
  const results = [...entries].filter(([key, entry]) => {
   if (scope && entry.scope !== scope || changed && !draft.has(key)) return false;
   const replacement = draft.get(key)?.replacement ?? lookup(entry.source, entry.scope, entry.position);
   const search = [entry.source, replacement, pageNames.get(entry.scope)].join('\n').toLocaleLowerCase();
   return !query || search.includes(query);
  });
  results.sort(([keyA, a], [keyB, b]) => Number(draft.has(keyB)) - Number(draft.has(keyA)) ||
   a.scope.localeCompare(b.scope) || a.source.localeCompare(b.source, 'zh-CN'));
  const maxPage = Math.max(0, Math.ceil(results.length / perPage) - 1);
  listPage = Math.min(maxPage, Math.max(0, listPage));
  const region = get('copyList');
  region.replaceChildren();
  for (const [key, entry] of results.slice(listPage * perPage, (listPage + 1) * perPage)) {
   const button = document.createElement('button');
   button.className = 'copy-entry';
   button.type = 'button';
   button.setAttribute('aria-current', String(key === selected));
   const scopeName = lookup(pageNames.get(entry.scope), 'editor');
   const tag = entry.position ? ' · ' + lookup('原位编辑', 'editor') : entry.template ? ' · ' + lookup('动态模板', 'editor') : '';
   addText(button, 'small', scopeName + tag);
   addText(button, 'span', entry.source);
   const replacement = draft.get(key)?.replacement;
   if (replacement !== undefined) addText(button, 'span', replacement || lookup('（隐藏）', 'editor'), 'copy-current');
   button.onclick = () => { useEntry(entry); get('copyReplacement').focus(); };
   region.append(button);
  }
  if (!results.length) addText(region, 'div', lookup('没有找到文字。可调整搜索条件或新增文字规则。', 'editor'), 'copy-list-empty');
  get('copyPrevious').disabled = listPage === 0;
  get('copyNext').disabled = listPage >= maxPage;
  get('copyCount').textContent = '共 ' + results.length + ' 条 · ' + (listPage + 1) + ' / ' + (maxPage + 1) + ' 页';
 }

 function filterList() { listPage = 0; drawList(); }
 function newEntry() {
  selected = '';
  selectPosition('');
  get('copyScope').value = get('copyPage').value || 'all';
  get('copySource').value = '';
  get('copyReplacement').value = '';
  get('copyTemplate').checked = false;
  get('copySource').focus();
  drawList();
 }

 function configPayload(rules) { return {schema: 1, rules: [...rules.values()]}; }
 async function saveDraft() {
  if (!loaded || pending) return;
  pending = true;
  get('copySave').disabled = true;
  get('copyInlineSave').disabled = true;
  const snapshot = new Map(draft);
  try {
   const response = await fetch('api/interface-text', {method: 'POST', headers: {'Content-Type': 'application/json'},
    body: JSON.stringify(configPayload(snapshot))});
   const data = await response.json();
   if (!response.ok) throw Error(data.Error || '无法保存界面文字。');
   saved = decodeConfig(data);
   if (draft.size === snapshot.size && [...snapshot].every(([key, val]) => draft.get(key) === val)) draft = new Map(saved);
   preview = inline;
   setRules(preview ? draft : saved);
   drawList();
   message('已保存 ' + saved.size + ' 条文字。下次启动会自动应用。');
  } catch (error) {
   message(error.message, true);
  } finally {
   pending = false;
   get('copySave').disabled = false;
   get('copyInlineSave').disabled = false;
  }
 }

 async function exportDraft() {
  const button = get('copyExport');
  button.disabled = true;
  try {
   const saved = await window.downloadPayload('interface-text-export', configPayload(draft), 'TSE_TimePlot_interface_text.json');
   message(saved ? '已另存为 ' + saved.Name + '。' : '已取消另存为。');
  } catch (error) {
   message('导出文字配置失败：' + error.message, true);
  } finally {
   button.disabled = false;
  }
 }

 async function importDraft() {
  const input = get('copyImportFile');
  const file = input.files[0];
  input.value = '';
  if (!file) return;
  try {
   if (file.size > maxFileBytes) throw Error('文字配置文件超过 4 MB。');
   const next = decodeConfig(JSON.parse((await file.text()).replace(/^\uFEFF/, '')));
   draft = next;
   newEntry();
   draftChanged('已导入 ' + draft.size + ' 条至草稿。核对后应用并保存。');
  } catch (error) {
   message('导入文字配置失败：' + error.message, true);
  }
 }

 function closeInlineEditor() {
  edit?.anchor.removeAttribute('data-copy-selected');
  editor.hidden = true;
  edit = null;
 }

 function canLeaveInlineEditor() {
  if (!edit || replacementInput.value === edit.initialValue) return true;
  message('请先应用或取消当前文字修改。', true);
  replacementInput.focus();
  return false;
 }

 function setInline(on) {
  closeInlineEditor();
  inline = on;
  inlineTools.hidden = !on;
  document.body.dataset.copyInline = String(on);
  openButton.setAttribute('aria-pressed', String(on));
  if (on) {
   preview = true;
   setRules(draft);
   message('草稿修改会在当前页面立即预览。');
  }
 }

 function switchToSearch() {
  if (!loaded || !canLeaveInlineEditor()) return;
  searchReturn = {inline, x: window.scrollX, y: window.scrollY};
  setInline(false);
  showPanel(true);
 }

 function leaveSearch(returnToInline = searchReturn?.inline || false) {
  const previous = searchReturn;
  searchReturn = null;
  showPanel(false);
  setInline(returnToInline);
  if (previous) window.scrollTo(previous.x, previous.y);
 }

 function choiceFor(node, attr = '') {
  const element = attr ? node : node.parentElement;
  if (!readable(element)) return null;
  const value = attr ? node.getAttribute(attr) : node.data;
  if (value === null) return null;
  const state = attr ? originalAttributes.get(node)?.get(attr) : originals.get(node);
  const source = (state?.rendered === value ? state.original : value).trim();
  const choice = {scope: scopeFor(element), source, position: positionFor(node, attr), template: false, attr, node};
  return choice.position && validRule({...choice, replacement: source}) ? choice : null;
 }

 function chooseParts(target, event) {
  const select = target.closest('select');
  const root = select || target.closest('input, button, label, a, summary, h1, h2, h3, p, td, th, li, text') || target;
  const choices = new Map();
  const add = choice => { if (choice) choices.set(rulesKey(choice), choice); };
  if (!select && Number.isFinite(event.clientX)) {
   const hit = document.caretPositionFromPoint?.(event.clientX, event.clientY)?.offsetNode ??
    document.caretRangeFromPoint?.(event.clientX, event.clientY)?.startContainer;
   if (hit?.nodeType === 3 && root.contains(hit)) add(choiceFor(hit));
  }
  if (select) {
   for (const option of select.selectedOptions) {
    for (const node of option.childNodes) if (node.nodeType === 3) add(choiceFor(node));
   }
  }
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  for (let node = walker.nextNode(); node && choices.size < 120; node = walker.nextNode()) add(choiceFor(node));
  for (const attr of attributes) {
   add(choiceFor(target, attr));
   if (root !== target) add(choiceFor(root, attr));
  }
  return [...choices.values()];
 }

 function positionEditor() {
  if (!edit?.anchor.isConnected) return;
  const rect = edit.anchor.getBoundingClientRect();
  const {clientWidth: width, clientHeight: height} = document.documentElement;
  const box = editor.getBoundingClientRect();
  const top = rect.bottom + box.height + 8 <= height ? rect.bottom + 8 : rect.top - box.height - 8;
  editor.style.left = Math.max(8, Math.min(rect.left, width - box.width - 8)) + 'px';
  editor.style.top = Math.max(8, Math.min(top, height - box.height - 8)) + 'px';
 }

 function selectInlinePart(index) {
  const choice = edit.choices[index];
  edit.anchor.removeAttribute('data-copy-selected');
  edit.index = index;
  edit.anchor = choice.attr ? choice.node : choice.node.parentElement;
  if (edit.anchor.closest('option')) edit.anchor = edit.anchor.closest('select');
  edit.anchor.setAttribute('data-copy-selected', '');
  edit.initialValue = lookup(choice.source, choice.scope, choice.position);
  replacementInput.value = edit.initialValue;
  get('copyInlineReset').disabled = !draft.has(rulesKey(choice));
  positionEditor();
 }

 function exemptInline(target) {
  return target.closest?.('[data-copy-tools], #interfaceTextPanel');
 }

 function handlePick(event) {
  if (!inline || !event.target.closest || exemptInline(event.target)) return;
  const navigate = event.altKey && event.target.closest('.feature-nav button');
  if (navigate && canLeaveInlineEditor()) {
   closeInlineEditor();
   return;
  }
  event.preventDefault();
  event.stopImmediatePropagation();
  if (!canLeaveInlineEditor()) return;
  const choices = chooseParts(event.target, event);
  if (!choices.length) return;
  closeInlineEditor();
  const labels = {title: '提示', placeholder: '占位文字', 'aria-label': '无障碍标签', alt: '替代文字'};
  partSelect.replaceChildren();
  choices.forEach((choice, n) => {
   const label = choice.attr ? lookup(labels[choice.attr], 'editor') + ' · ' : '';
   const option = addText(partSelect, 'option', label + choice.source);
   option.value = String(n);
  });
  partSelect.hidden = get('copyInlinePartLabel').hidden = choices.length < 2;
  partSelect.value = '0';
  edit = {anchor: event.target, choices, index: 0, initialValue: ''};
  editor.hidden = false;
  selectInlinePart(0);
  replacementInput.focus({preventScroll: true});
  replacementInput.select();
 }

 function applyInlineEdit() {
  if (!edit) return true;
  if (replacementInput.value !== edit.initialValue) {
   const {scope, source, position} = edit.choices[edit.index];
   if (!stageRule({scope, source, position, replacement: replacementInput.value, template: false})) return false;
   draftChanged('此处文字已更新。点击“应用并保存”可在下次启动时继续使用。');
  }
  closeInlineEditor();
  return true;
 }

 openButton.onclick = () => {
  if (!loaded) return;
  if (panelOpen()) leaveSearch(true);
  else if (canLeaveInlineEditor()) setInline(!inline);
 };
 searchButton.onclick = () => panelOpen() ? leaveSearch() : switchToSearch();
 get('copyBack').onclick = () => leaveSearch();
 get('copyFind').oninput = filterList;
 get('copyPage').onchange = filterList;
 get('copyChanged').onchange = filterList;
 get('copyPrevious').onclick = () => { listPage--; drawList(); };
 get('copyNext').onclick = () => { listPage++; drawList(); };
 get('copyNew').onclick = newEntry;
 get('copyStage').onclick = stageEntry;
 get('copyResetRule').onclick = () => {
  const current = readEntry();
  draft.delete(rulesKey(current));
  get('copyReplacement').value = current.source;
  draftChanged('此条已恢复默认草稿。应用并保存后生效。');
 };
 get('copyResetAll').onclick = () => {
  draft.clear();
  newEntry();
  draftChanged('已在草稿中恢复全部默认文字。应用并保存后生效。');
 };
 function undoDraft() {
  closeInlineEditor();
  draft = new Map(saved);
  preview = inline;
  setRules(saved);
  newEntry();
  draftChanged('已撤销未保存改动。');
 }
 get('copyUndo').onclick = undoDraft;
 get('copyPreview').onclick = () => { preview = true; setRules(draft); message('正在预览草稿。可返回工作页面查看，再回到这里保存。'); };
 get('copyCancelPreview').onclick = () => { preview = false; setRules(saved); message('预览已关闭，草稿仍可继续修改。'); };
 get('copySave').onclick = saveDraft;
 get('copyExport').onclick = exportDraft;
 get('copyImport').onclick = () => get('copyImportFile').click();
 get('copyImportFile').onchange = importDraft;
 get('copyPick').onclick = () => leaveSearch(true);
 get('copyInlineSearch').onclick = switchToSearch;
 get('copyInlineExit').onclick = () => { if (canLeaveInlineEditor()) setInline(false); };
 get('copyInlineUndo').onclick = undoDraft;
 get('copyInlineSave').onclick = () => { if (applyInlineEdit()) return saveDraft(); };
 get('copyInlineApply').onclick = applyInlineEdit;
 get('copyInlineCancel').onclick = closeInlineEditor;
 get('copyInlineReset').onclick = () => {
  if (!edit) return;
  draft.delete(rulesKey(edit.choices[edit.index]));
  closeInlineEditor();
  draftChanged('已恢复此处文字。');
 };
 partSelect.onchange = () => {
  if (canLeaveInlineEditor()) selectInlinePart(Number(partSelect.value));
  else partSelect.value = String(edit.index);
 };
 replacementInput.onkeydown = event => {
  if ((event.ctrlKey || event.metaKey) && event.key === 'Enter') {
   event.preventDefault();
   applyInlineEdit();
  }
 };
 document.addEventListener('pointerdown', event => {
  if (!inline || event.button !== 0 || exemptInline(event.target) || event.altKey && event.target.closest('.feature-nav button')) return;
  event.preventDefault();
  if (event.target.closest('button:disabled, input:disabled, select:disabled')) handlePick(event);
 }, true);
 document.addEventListener('click', event => {
  if (inline) handlePick(event);
  else if (panelOpen() && event.target.closest('.feature-nav button')) leaveSearch(false);
 }, true);
 document.addEventListener('keydown', event => {
  if (event.key === 'Escape' && inline) {
   event.preventDefault();
   if (edit) closeInlineEditor();
   else setInline(false);
  }
  if (event.ctrlKey && event.altKey && !event.repeat && event.code === 'KeyT' && loaded) {
   event.preventDefault();
   openButton.onclick();
  } else if (inline && (event.key === 'Enter' || event.key === ' ') && !exemptInline(event.target) &&
             event.target.closest?.('button, input, select, a, summary')) {
   handlePick(event);
  }
 }, true);
 window.addEventListener('resize', positionEditor);
 window.addEventListener('scroll', positionEditor, true);

 scan(document.documentElement);
 observer.observe(document.documentElement, {childList: true, characterData: true, attributes: true,
  attributeFilter: attributes, subtree: true});
 openButton.disabled = true;
 searchButton.disabled = true;
 Promise.allSettled([
  fetch('api/interface-text').then(async response => {
   const data = await response.json();
   if (!response.ok) throw Error(data.Error || '无法读取已保存的界面文字。');
   saved = decodeConfig(data);
   draft = new Map(saved);
   setRules(saved);
  }),
  fetch('api/interface-text-catalog').then(async response => {
   if (!response.ok) throw Error('无法加载预置文字目录。');
   for (const item of await response.json()) {
    if (validRule({...item, replacement: item.source})) catalog.set(rulesKey(item), item);
   }
  })
 ]).then(results => {
  loaded = true;
  openButton.disabled = false;
  searchButton.disabled = false;
  const firstError = results.find(item => item.status === 'rejected');
  if (firstError) message(firstError.reason.message, true);
 });
})();
