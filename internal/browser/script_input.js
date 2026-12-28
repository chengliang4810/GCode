function active() {
  let el = document.activeElement;
  while (el?.shadowRoot?.activeElement) el = el.shadowRoot.activeElement;
  return el;
}

function available(el) {
  if (!el?.isConnected || el.matches('iframe,object,embed') || el.checkVisibility?.() === false) return false;
  for (let node = el; node; node = parent(node)) {
    if (protectedTarget(node) || hidden(node) || node.matches(':disabled,[aria-disabled=true]')) return false;
    if (node.parentElement?.matches('details:not([open])') && node.localName !== 'summary') return false;
  }
  return true;
}

function check(el) {
  if (!available(el)) throw new Error('Target is missing, hidden, disabled or protected');
}

function bySelector(selector) {
  let matches;
  try { matches = document.querySelectorAll(selector); }
  catch { throw new Error('Invalid CSS selector'); }
  if (matches.length > 1000) throw new Error('Selector is too broad');
  let target;
  for (const el of matches) {
    if (!available(el)) continue;
    if (target) throw new Error('Selector matches multiple visible elements');
    target = el;
  }
  check(target);
  target.scrollIntoView?.({block: 'nearest', inline: 'nearest', behavior: 'instant'});
  return target;
}

function at(x, y) {
  let el = document.elementFromPoint(x, y);
  for (let i = 0; i < 32 && el?.shadowRoot?.elementFromPoint; i++) {
    const child = el.shadowRoot.elementFromPoint(x, y);
    if (!child || child === el) break;
    el = child;
  }
  return el;
}

const x = Math.min(innerWidth - 1, Math.floor((input.x ?? 0) * innerWidth));
const y = Math.min(innerHeight - 1, Math.floor((input.y ?? 0) * innerHeight));
const eventOptions = {bubbles: true, composed: true, cancelable: true};

function click(el) {
  check(el);
  let clientX = x, clientY = y;
  if (input.selector) {
    const rect = el.getBoundingClientRect();
    clientX = (Math.max(0, rect.left) + Math.min(innerWidth, rect.right)) / 2;
    clientY = (Math.max(0, rect.top) + Math.min(innerHeight, rect.bottom)) / 2;
    if (document.elementFromPoint) {
      if (rect.width <= 0 || rect.height <= 0) throw new Error('Target has no visible area');
      const hit = document.elementFromPoint(clientX, clientY);
      if (!hit || !el.contains(hit)) throw new Error('Target is covered or outside the viewport');
      if (protectedTarget(hit)) throw new Error('Protected field');
    }
  }
  const opts = {...eventOptions, view: window, clientX, clientY, detail: 1, pointerType: 'mouse', isPrimary: true, pointerId: 1};
  function mouse(type, buttons) {
    check(el);
    const ctor = type.startsWith('pointer') ? window.PointerEvent : MouseEvent;
    return !ctor || el.dispatchEvent(new ctor(type, {...opts, buttons}));
  }
  const pointer = mouse('pointerdown', 1);
  if (pointer && mouse('mousedown', 1)) {
    const focus = el.closest(interactive);
    if (focus && available(focus)) focus.focus({preventScroll: true});
  }
  mouse('pointerup', 0);
  if (pointer) mouse('mouseup', 0);
  mouse('click', 0);
}

function scroll(el, dx, dy) {
  for (let node = el; node; node = parent(node)) {
    const root = node === document.scrollingElement;
    const style = getComputedStyle(node);
    const scrollable = value => root || /^(auto|scroll|overlay)$/.test(value);
    const left = node.scrollLeft, top = node.scrollTop;
    const moveX = dx && scrollable(style.overflowX) && node.scrollWidth > node.clientWidth;
    const moveY = dy && scrollable(style.overflowY) && node.scrollHeight > node.clientHeight;
    if (moveX || moveY) {
      node.scrollTo({left: moveX ? left + dx : left, top: moveY ? top + dy : top, behavior: 'instant'});
    }
    if (left !== node.scrollLeft || top !== node.scrollTop) return 'Scrolled';
    if (root) break;
  }
  return 'Scroll boundary reached';
}

if (input.kind === 'scroll') {
  const el = at(x, y);
  if (!el) throw new Error('No scroll target');
  if (protectedTarget(el)) throw new Error('Protected field');
  return scroll(el, (input.dx ?? 0) * innerWidth, (input.dy ?? 0) * innerHeight);
}
if (input.kind === 'click') {
  let target = input.selector ? bySelector(input.selector) : at(x, y);
  // Decorative icon paths often opt out of accessibility on an enabled button.
  if (!input.selector && target?.closest('[aria-hidden=true]') && !protectedTarget(target)) {
    target = target.closest(interactive);
  }
  click(target);
  return 'Clicked';
}

function isText(el) {
  return el.localName === 'textarea' || (el.localName === 'input' &&
    ['text', 'search', 'tel', 'url', 'email', 'number'].includes(el.type));
}

function richText(el) {
  return el.isContentEditable || el.matches('[contenteditable=""],[contenteditable=true i],[contenteditable=plaintext-only i]');
}

function setValue(el, value) {
  const ctor = el.localName === 'textarea' ? HTMLTextAreaElement :
    el.localName === 'select' ? HTMLSelectElement : HTMLInputElement;
  // Controlled inputs may track assignments through an instance setter.
  Object.getOwnPropertyDescriptor(ctor.prototype, 'value').set.call(el, value);
}

function notify(el, type, data) {
  el.dispatchEvent(new InputEvent('input', {bubbles: true, composed: true, inputType: type, data}));
  el.dispatchEvent(new Event('change', {bubbles: true}));
}

function selectOption(el, value) {
  const option = [...el.options].find(o => o.value === value) ||
    [...el.options].find(o => o.label === value);
  if (!option || option.matches(':disabled')) throw new Error('Option unavailable');
  setValue(el, option.value);
  notify(el, 'insertReplacementText', null);
}

// Keep one Unicode code point intact even on engines without Selection.modify.
function previous(text, i) {
  return Math.max(0, i - (i > 1 && text.codePointAt(i - 2) > 65535 ? 2 : 1));
}
function next(text, i) {
  return Math.min(text.length, i + (text.codePointAt(i) > 65535 ? 2 : 1));
}

function edit(el, data, replace, type) {
  check(el);
  if (el.readOnly || el.getAttribute('aria-readonly') === 'true') throw new Error('Read-only target');
  if (el.localName === 'select') return selectOption(el, data);
  if (!isText(el) && !richText(el)) throw new Error('Target is not editable');
  if (active() !== el) throw new Error('Target did not receive editing focus');
  if (!el.dispatchEvent(new InputEvent('beforeinput', {...eventOptions, inputType: type, data}))) {
    throw new Error('Edit cancelled by page');
  }
  check(el);
  if (active() !== el || el.readOnly) throw new Error('Editing target changed');
  if (isText(el)) {
    const value = el.value;
    let start = replace ? 0 : el.selectionStart ?? value.length;
    let end = replace ? value.length : el.selectionEnd ?? start;
    if (start === end && type === 'deleteContentBackward') start = previous(value, start);
    if (start === end && type === 'deleteContentForward') end = next(value, end);
    const text = value.slice(0, start) + data + value.slice(end);
    if (el.maxLength >= 0 && text.length > el.maxLength) throw new Error('Input exceeds maximum length');
    if (el.type === 'number' && text !== '' && !Number.isFinite(Number(text))) throw new Error('Invalid number');
    setValue(el, text);
    if (el.selectionStart !== null) el.setSelectionRange(start + data.length, start + data.length);
  } else if (richText(el)) {
    if (el.querySelector(protectedField)) throw new Error('Editor contains a protected field');
    const sel = getSelection();
    if (replace || !sel.rangeCount || !el.contains(sel.getRangeAt(0).commonAncestorContainer)) {
      sel.selectAllChildren(el);
      if (!replace) sel.collapseToEnd();
    }
    if (sel.isCollapsed && type.startsWith('delete')) {
      sel.modify('extend', type === 'deleteContentBackward' ? 'backward' : 'forward', 'character');
    }
    const range = sel.getRangeAt(0);
    if (!el.contains(range.commonAncestorContainer)) throw new Error('Selection outside editor');
    range.deleteContents();
    if (data) {
      const text = document.createTextNode(data);
      range.insertNode(text);
      range.setStartAfter(text);
    }
    range.collapse(true);
    sel.removeAllRanges();
    sel.addRange(range);
  } else throw new Error('Target is no longer editable');
  notify(el, type, data);
}

function moveFocus(el) {
  const candidates = [...document.querySelectorAll(interactive)]
    .filter(node => node.tabIndex >= 0 && available(node))
    .sort((a, b) => (a.tabIndex || Infinity) - (b.tabIndex || Infinity));
  if (!candidates.length) throw new Error('No focusable element');
  candidates[(candidates.indexOf(el) + 1) % candidates.length].focus();
}

function defaultKey(el, key) {
  if (key === 'Tab') return moveFocus(el);
  if (key === 'Escape') {
    const dialog = el.closest('dialog[open]');
    if (dialog) dialog.requestClose ? dialog.requestClose() : dialog.close();
    else el.blur();
    return;
  }
  if (key === 'Enter') {
    if (el.localName === 'textarea' || richText(el)) return edit(el, '\n', false, 'insertLineBreak');
    if (el.matches('button,a[href],summary,input[type=submit],input[type=button]')) return el.click();
    if (isText(el) && el.form) {
      const submit = [...el.form.elements].find(e => e.type === 'submit');
      if (!submit || available(submit)) el.form.requestSubmit(submit);
    }
    return;
  }
  if (key === ' ') {
    if (isText(el) || richText(el)) return edit(el, ' ', false, 'insertText');
    if (el.matches('button,summary,input[type=checkbox],input[type=radio]')) return el.click();
  }
  if (key === 'Backspace' || key === 'Delete') {
    if (isText(el) || richText(el)) {
      edit(el, '', false, key === 'Backspace' ? 'deleteContentBackward' : 'deleteContentForward');
    }
    return;
  }
  const back = ['ArrowLeft', 'ArrowUp', 'Home', 'PageUp'].includes(key);
  const step = back ? -1 : 1;
  if (el.localName === 'select') {
    const items = [...el.options].filter(o => !o.matches(':disabled'));
    const index = key === 'Home' ? 0 : key === 'End' ? items.length - 1 : items.indexOf(el.selectedOptions[0]) + step;
    if (items[index]) selectOption(el, items[index].value);
  } else if (isText(el) && el.selectionStart !== null) {
    const start = el.selectionStart, end = el.selectionEnd;
    let pos = back ? start : end;
    if (key === 'ArrowLeft' || key === 'ArrowRight') {
      if (start === end) pos = back ? previous(el.value, pos) : next(el.value, pos);
    } else if (el.localName === 'textarea' && !key.startsWith('Page')) {
      const lines = el.value.split('\n');
      const before = el.value.slice(0, pos).split('\n');
      const row = before.length - 1, column = before[row].length;
      if (key === 'Home') pos -= column;
      else if (key === 'End') pos += lines[row].length - column;
      else if (lines[row + step] != null) {
        pos += step * (1 + lines[back ? row - 1 : row].length) - column + Math.min(column, lines[row + step].length);
      }
    } else pos = back ? 0 : el.value.length;
    el.setSelectionRange(pos, pos);
  } else if (richText(el)) {
    const unit = ['Home', 'End'].includes(key) ? 'lineboundary' : ['ArrowLeft', 'ArrowRight'].includes(key) ? 'character' : 'line';
    getSelection().modify('move', back ? 'backward' : 'forward', unit);
  } else {
    const horizontal = key === 'ArrowLeft' || key === 'ArrowRight';
    const distance = step * (key.startsWith('Arrow') ? 40 : key.startsWith('Page') || key === ' ' ? innerHeight : 1e9);
    scroll(el, horizontal ? distance : 0, horizontal ? 0 : distance);
  }
}

function press(el, key) {
  check(el);
  const opts = {...eventOptions, key, code: key === ' ' ? 'Space' : key};
  const allowed = el.dispatchEvent(new KeyboardEvent('keydown', opts));
  if (allowed && active() === el) {
    check(el);
    defaultKey(el, key);
  }
  const target = active();
  if (available(target)) target.dispatchEvent(new KeyboardEvent('keyup', opts));
}

if (input.kind === 'key') {
  press(active(), input.key);
  return 'Key dispatched';
}
const target = input.selector ? bySelector(input.selector) : active();
check(target);
if (input.selector) target.focus({preventScroll: true});
edit(target, input.text ?? '', !!input.selector, 'insertText');
if (input.pressEnter) {
  if (active() !== target) throw new Error('Text entered but focus changed before Enter');
  press(target, 'Enter');
}
return 'Text entered';
