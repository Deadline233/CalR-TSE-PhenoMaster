'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const {makeDOM} = require('./qa/strict_dom');

// The normal UI tests use strict DOM IDs. This small fixture adds text nodes,
// observing mutations and attributes to exercise the editor's display boundary.
function fixture(config) {
 const html = fs.readFileSync('ui.html', 'utf8');
 const strict = makeDOM(html);
 const ids = new Map();
 const handlers = new Map();
 const posts = [];
 let notify;
 const elTypes = ['section', 'button', 'textarea', 'select', 'input', 'p', 'label', 'span', 'div', 'h2'];
 class Element {
  constructor(tag, id = '') {
   this.tagName = tag.toUpperCase();
   this.namespaceURI = 'http://www.w3.org/1999/xhtml';
   this.id = id;
   this.nodeType = 1;
   this.childNodes = [];
   this.attrs = new Map();
   this.dataset = {};
   this.value = '';
   this.style = {};
   this.className = '';
   this.classList = {add() {}, remove() {}};
   this.isConnected = true;
   if (id) ids.set(id, this);
  }
  matches(selector) {
   return selector.split(',').some(raw => {
    const s = raw.trim();
    if (s[0] === '#') return this.id === s.slice(1);
    if (s[0] === '[') return this.attrs.has(s.slice(1, -1));
    return this.tagName.toLowerCase() === s;
   });
  }
  closest(selector) {
   for (let el = this; el; el = el.parentElement) if (el.matches(selector)) return el;
   return null;
  }
  append(node) { node.parentElement = this; this.childNodes.push(node); }
  replaceChildren() { this.childNodes = []; }
  focus() {}
  select() {}
  scrollIntoView() {}
  getBoundingClientRect() { return {left: 171, top: 100, bottom: 128, width: 170, height: 28}; }
  contains(node) {
   for (let at = node; at; at = at.parentElement) if (at === this) return true;
   return false;
  }
  remove() { this.parentElement.childNodes = this.parentElement.childNodes.filter(node => node !== this); }
  set textContent(text) { this.replaceChildren(); this.append({nodeType: 3, data: text, isConnected: true}); }
  get textContent() { return this.childNodes.map(node => node.nodeType === 3 ? node.data : node.textContent).join(''); }
  setAttribute(name, value) { this.attrs.set(name, value); }
  getAttribute(name) { return this.attrs.get(name) ?? null; }
  removeAttribute(name) { this.attrs.delete(name); }
  hasAttribute(name) { return this.attrs.has(name); }
 }
 const root = new Element('html');
 root.clientWidth = 1100;
 root.clientHeight = 740;
 const body = new Element('body');
 body.dataset.feature = 'time';
 root.append(body);
 for (const name of ['interfaceTextPanel', 'timePanel', 'boxPanel', 'timeSidebar']) {
  assert(strict.getElementById(name));
  body.append(new Element('section', name));
 }
 const panel = ids.get('interfaceTextPanel');
 for (const match of html.matchAll(/<(\w+)\b[^>]*\bid="((?:copy|toggleInterfaceText)\w*)"[^>]*>/g)) {
  const [, tag, id] = match;
  assert(elTypes.includes(tag) && strict.getElementById(id));
  (id === 'toggleInterfaceText' ? body : panel).append(new Element(tag, id));
 }
 for (const id of ['copyCount', 'copyMessage']) ids.get(id).setAttribute('data-copy-no-catalog', '');
 ids.get('copyList').setAttribute('data-copy-ignore', '');
 for (const id of ['copyOpenSearch', 'toggleInterfaceText', 'copyInlineEditor', 'copyInlineTools']) {
  ids.get(id).setAttribute('data-copy-tools', '');
 }
 const demo = new Element('button', 'loadTimeExampleTemplate');
 demo.textContent = html.match(/id="loadTimeExampleTemplate">([^<]+)<\/button>/)[1];
 ids.get('timeSidebar').append(demo);
 const duplicate = new Element('button', 'secondExample');
 duplicate.textContent = demo.textContent;
 ids.get('timeSidebar').append(duplicate);
 const box = new Element('button');
 box.textContent = demo.textContent;
 ids.get('boxPanel').append(box);
 const field = new Element('input');
 field.value = 'working input';
 field.setAttribute('placeholder', '自动');
 ids.get('timeSidebar').append(field);
 const status = new Element('div', 'status');
 body.append(status);
 function mutate(el, value) {
  el.textContent = value;
  notify([{type: 'childList', target: el, addedNodes: el.childNodes}]);
 }
 function click(id) { return ids.get(id).onclick(); }
 function addRule(scope, source, replacement, template = false) {
  ids.get('copyScope').value = scope;
  ids.get('copySource').value = source;
  ids.get('copyReplacement').value = replacement;
  ids.get('copyTemplate').checked = template;
  click('copyStage');
 }
 const document = {body, documentElement: root,
  getElementById: id => ids.get(id) || null,
  createElement: tag => new Element(tag),
  createTreeWalker: node => {
   const texts = [];
   function walk(el) {
    for (const child of el.childNodes) {
     if (child.nodeType === 3) texts.push(child);
     else walk(child);
    }
   }
   walk(node);
   let i = 0;
   return {nextNode: () => texts[i++]};
  },
  addEventListener: (event, handler) => handlers.set(event, handler)
 };
 const catalog = JSON.parse(fs.readFileSync('interface_text_catalog.json'));
 let restoredScroll;
 const context = {document, NodeFilter: {SHOW_TEXT: 4}, window: {
  scrollX: 0, scrollY: 123, scrollTo: (x, y) => { restoredScroll = [x, y]; }, addEventListener() {}
 }, MutationObserver: class {
  constructor(handler) { notify = handler; }
  observe() {}
 }, setTimeout: () => 1, fetch: async (url, options) => {
  if (options?.method === 'POST') posts.push(JSON.parse(options.body));
  const data = url.endsWith('catalog') ? catalog : posts.at(-1) || config;
  return {ok: true, json: async () => data};
 }};
 vm.runInNewContext(fs.readFileSync('interface_text.js', 'utf8'), context);
 function dispatch(type, target, extra = {}) {
  const e = {target, preventDefault() { this.prevented = true; }, stopImmediatePropagation() { this.stopped = true; }, ...extra};
  handlers.get(type)(e);
  return e;
 }
 return {ids, demo, duplicate, box, field, status, body, mutate, posts, click, addRule, dispatch,
  scroll: () => restoredScroll, ready: () => new Promise(resolve => setImmediate(resolve))};
}

(async () => {
 const app = fixture({schema: 1, rules: []});
 await app.ready();
 const original = app.demo.textContent;
 app.click('copyOpenSearch');
 const search = app.ids.get('copyFind');
 search.value = original;
 search.oninput();
 assert(app.ids.get('copyList').textContent.includes(original));
 search.value = '测试共同参考：{1}';
 search.oninput();
 assert(app.ids.get('copyList').textContent.includes('动态模板'));
 console.log('PASS: find page text and dynamic messages before running an analysis');

 app.addRule('time', original, '<img src=x> 试验入口');
 app.addRule('time', '自动', '根据数据确定');
 app.addRule('all', '已读取 {1}，共 {2} 行', '{2} 行来自 {1}', true);
 app.click('copyPreview');
 assert.equal(app.posts.length, 0);
 assert.equal(app.demo.textContent, '<img src=x> 试验入口');
 assert.equal(app.demo.childNodes.length, 1);
 assert.equal(app.demo.childNodes[0].nodeType, 3);
 assert.equal(app.box.textContent, original);
 assert.equal(app.field.getAttribute('placeholder'), '根据数据确定');
 assert.equal(app.field.value, 'working input');
 app.mutate(app.status, '已读取 trial.csv，共 642 行');
 assert.equal(app.status.textContent, '642 行来自 trial.csv');
 app.click('copyCancelPreview');
 assert.equal(app.demo.textContent, original);
 assert.equal(app.status.textContent, '已读取 trial.csv，共 642 行');
 console.log('PASS: scoped previews preserve input values and literal text while rewriting new status nodes');

 await app.click('copySave');
 assert.equal(app.posts.at(-1).rules.length, 3);
 const restarted = fixture(app.posts.at(-1));
 await restarted.ready();
 assert.equal(restarted.demo.textContent, '<img src=x> 试验入口');
 restarted.click('copyOpenSearch');
 restarted.click('copyResetAll');
 await restarted.click('copySave');
 assert.equal(restarted.posts.at(-1).rules.length, 0);
 assert.equal(restarted.demo.textContent, original);
 console.log('PASS: apply, initialize with stored rules and restore defaults');

 app.click('copyBack');
 app.click('toggleInterfaceText');
 assert.equal(app.body.dataset.copyEditor, 'false');
 assert.equal(app.body.dataset.copyInline, 'true');
 const demoParent = app.demo.parentElement;
 assert(app.dispatch('click', app.demo).stopped, 'normal button action was not intercepted');
 assert(!app.ids.get('copyInlineEditor').hidden);
 assert.equal(app.ids.get('copyInlineEditor').style.left, '171px');
 const editor = app.ids.get('copyInlineReplacement');
 assert.equal(editor.value, '<img src=x> 试验入口');
 editor.value = '原位置的新文字';
 app.click('copyInlineApply');
 assert.equal(app.demo.parentElement, demoParent);
 assert.equal(app.demo.textContent, '原位置的新文字');
 assert.equal(app.duplicate.textContent, '<img src=x> 试验入口');
 assert.equal(app.body.dataset.copyEditor, 'false');
 console.log('PASS: in-place editing stays on the original page and changes only the selected occurrence');

 app.dispatch('click', app.field);
 assert.equal(editor.value, '根据数据确定');
 editor.value = '新的占位文字';
 await app.click('copyInlineSave');
 assert.equal(app.field.value, 'working input');
 assert.equal(app.field.getAttribute('placeholder'), '新的占位文字');
 const rules = app.posts.at(-1).rules;
 assert(rules.some(rule => rule.position?.endsWith(':placeholder')));
 assert(rules.some(rule => rule.position === '#loadTimeExampleTemplate/0:text'));
 const restored = fixture(app.posts.at(-1));
 await restored.ready();
 assert.equal(restored.demo.textContent, '原位置的新文字');
 assert.equal(restored.duplicate.textContent, '<img src=x> 试验入口');
 assert.equal(restored.field.getAttribute('placeholder'), '新的占位文字');
 console.log('PASS: saved positions and attributes survive restart without changing input values or existing scoped rules');

 app.dispatch('click', app.demo);
 editor.value = '未应用的改写';
 app.click('copyInlineSearch');
 assert.equal(app.body.dataset.copyEditor, 'false');
 app.dispatch('keydown', editor, {key: 'Escape'});
 assert.equal(app.demo.textContent, '原位置的新文字');
 app.click('copyInlineSearch');
 search.value = '原位置的新文字';
 search.oninput();
 const match = app.ids.get('copyList').childNodes.find(node => node.textContent.includes('原位编辑'));
 assert(match);
 match.onclick();
 assert(!app.ids.get('copyLocation').hidden);
 app.ids.get('copyReplacement').value = '通过搜索修改原位';
 app.click('copyStage');
 app.click('copyBack');
 assert.equal(app.body.dataset.copyInline, 'true');
 assert.deepEqual(app.scroll(), [0, 123]);
 assert.equal(app.demo.textContent, '通过搜索修改原位');
 assert.equal(app.duplicate.textContent, '<img src=x> 试验入口');
 app.dispatch('click', app.demo);
 app.click('copyInlineReset');
 assert.equal(app.demo.textContent, '<img src=x> 试验入口');
 console.log('PASS: search edits positional drafts, returns to the original scroll position, and reset restores the general rule');
 console.log('DONE: interface text editor');
})().catch(error => { console.error(error); process.exitCode = 1; });
