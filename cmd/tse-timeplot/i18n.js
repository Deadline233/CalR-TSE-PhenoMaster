'use strict';

(() => {
  const toggle = document.getElementById('languageToggle');
  const translatedAttributes = ['aria-label', 'aria-description', 'title', 'placeholder', 'alt'];
  const originalText = new WeakMap();
  const originalAttrs = new WeakMap();
  const skip = 'script, style, textarea, svg metadata, [data-literal]';
  const escapeRegExp = value => value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  let catalogs;
  let language = 'zh';

  function compile({strings, patterns, fragments}) {
    const templates = Object.entries(patterns).map(([source, target]) => {
      let size = 0;
      let cursor = 0;
      let expression = '^';
      for (const slot of source.matchAll(/\{\d+(#?)\}/g)) {
        const prefix = source.slice(cursor, slot.index);
        expression += escapeRegExp(prefix) + (slot[1] ? '([0-9]+(?:\\.[0-9]+)?)' : '([\\s\\S]*?)');
        size += prefix.length;
        cursor = slot.index + slot[0].length;
      }
      const tail = source.slice(cursor);
      return {match: new RegExp(expression + escapeRegExp(tail) + '$'), target, size: size + tail.length};
    }).sort((a, b) => b.size - a.size);
    const tokens = Object.keys(fragments).sort((a, b) => b.length - a.length);
    const fragmentMatch = tokens.length ? new RegExp(tokens.map(escapeRegExp).join('|'), 'gu') : null;
    return {strings, templates, fragments, fragmentMatch};
  }

  function translate(value, depth = 0) {
    const text = value.trim();
    if (!text || depth >= 4) return value;
    const {strings, templates, fragments, fragmentMatch} = catalogs[language];
    const exact = Object.hasOwn(strings, text) ? strings[text] : undefined;
    if (exact !== undefined) return value.replace(text, () => exact);
    if (!/[\p{L}]/u.test(text)) return value;
    if (language === 'en' && !/\p{Script=Han}/u.test(text)) return value;
    for (const {match, target} of templates) {
      const parts = match.exec(text) || (/  +/.test(text) ? match.exec(text.replace(/  +/g, ' ')) : null);
      if (parts) {
        const translated = target.replace(/\{(\d+)\}/g, (_, i) => translate(parts[Number(i)] ?? '', depth + 1));
        return value.replace(text, () => translated);
      }
    }
    if (!fragmentMatch) return value;
    return value.replace(fragmentMatch, token => fragments[token]);
  }

  function localized(nodeValue, previous) {
    const original = previous && nodeValue === previous.applied ? previous.original : nodeValue;
    return {original, applied: translate(original)};
  }

  function visit(node) {
    if (node.nodeType === Node.TEXT_NODE) {
      if (!node.parentElement || node.parentElement.closest(skip)) return;
      const state = localized(node.data, originalText.get(node));
      if (state.original !== state.applied || originalText.has(node)) originalText.set(node, state);
      if (node.data !== state.applied) {
        // An option that inherits its value from its label must keep the original data key.
        if (node.parentElement instanceof HTMLOptionElement && !node.parentElement.hasAttribute('value')) {
          node.parentElement.value = node.parentElement.value;
        }
        node.data = state.applied;
      }
      return;
    }
    if (node.nodeType !== Node.ELEMENT_NODE || node.matches(skip)) return;
    for (const attr of translatedAttributes) {
      const value = node.getAttribute(attr);
      if (value === null) continue;
      let attrs = originalAttrs.get(node);
      const state = localized(value, attrs?.get(attr));
      if (state.original !== state.applied || attrs?.has(attr)) {
        if (!attrs) originalAttrs.set(node, attrs = new Map());
        attrs.set(attr, state);
      }
      if (value !== state.applied) node.setAttribute(attr, state.applied);
    }
    for (const child of node.childNodes) visit(child);
  }

  function observe() {
    observer.observe(document.documentElement, {
      subtree: true, childList: true, characterData: true,
      attributes: true, attributeFilter: translatedAttributes,
    });
  }

  const observer = new MutationObserver(records => {
    observer.disconnect();
    for (const record of records) {
      if (record.type === 'childList') {
        for (const child of record.addedNodes) visit(child);
      } else {
        visit(record.target);
      }
    }
    observe();
  });

  function setLanguage(next) {
    language = next;
    document.documentElement.lang = next === 'en' ? 'en' : 'zh-CN';
    document.getElementById('modelSelectionDiagram').src = next === 'en'
      ? 'model_selection.svg?lang=en' : 'model_selection.svg';
    try { sessionStorage.setItem('timeplot.language', language); } catch (_) {}
    observer.disconnect();
    visit(document.documentElement);
    observe();
  }

  toggle.disabled = true;
  fetch('locales.json').then(response => {
    if (!response.ok) throw Error('Unable to read the bundled language catalog');
    return response.json();
  }).then(data => {
    catalogs = {en: compile(data.en), zh: compile(data.zh)};
    window.timeplotText = value => translate(String(value));
    let storedLanguage;
    try { storedLanguage = sessionStorage.getItem('timeplot.language'); } catch (_) {}
    setLanguage(storedLanguage === 'en' ? 'en' : 'zh');
    toggle.addEventListener('click', () => setLanguage(language === 'zh' ? 'en' : 'zh'));
    toggle.disabled = false;
  }).catch(error => console.error(error));
})();
