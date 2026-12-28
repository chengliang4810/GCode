'use strict';

function webOrigin(value) {
  if (typeof value !== 'string' || !/^https?:\/\//i.test(value) || /[\s\u0000-\u001f\\]/.test(value)) return '';
  try {
    const url = new URL(value);
    if (url.username || url.password || url.port === '0' || !['http:', 'https:'].includes(url.protocol)) return '';
    return url.origin;
  } catch {
    return '';
  }
}

function parseCode(value) {
  if (typeof value !== 'string') return null;
  const match = /^GCODE1:([1-9]\d{0,4}):([A-Za-z0-9_-]{43})$/.exec(value);
  if (!match || Number(match[1]) > 65535) return null;
  return {port: Number(match[1]), token: match[2]};
}

function sameTab(session, tab, changedURL) {
  return !!tab && session.tabId === tab.id && !tab.discarded && !!session.origin &&
    (changedURL === undefined || webOrigin(changedURL) === session.origin) &&
    webOrigin(tab.url) === session.origin && (!tab.pendingUrl || webOrigin(tab.pendingUrl) === session.origin);
}

function accepts(session, message) {
  if (!session.ready) return message?.type === 'ready';
  if (message?.type === 'pong') return !!session.waiting;
  return message?.type === 'action' && !session.busy &&
    Number.isSafeInteger(message.id) && message.id > (session.lastID ?? 0);
}

const keys = new Set(['Enter', 'Tab', 'Backspace', 'Delete', 'Escape', 'ArrowLeft', 'ArrowRight',
  'ArrowUp', 'ArrowDown', 'Home', 'End', 'PageUp', 'PageDown', ' ', 'Space']);
const fields = new Set(['kind', 'selector', 'text', 'pressEnter', 'key', 'x', 'y', 'dx', 'dy']);
const utf8 = new TextEncoder();

function allowed({action, url, input}, origin) {
  if (!origin || webOrigin(origin) !== origin) return false;
  if (action === 'open') return !input && webOrigin(url) === origin;
  if (url || (action !== 'input' && input)) return false;
  if (action !== 'input') return ['read', 'dom', 'back', 'forward', 'reload'].includes(action);
  if (!input || typeof input !== 'object' || Object.keys(input).some(key => !fields.has(key))) return false;
  const {kind, selector = '', text = '', pressEnter = false, x = 0, y = 0, dx = 0, dy = 0} = input;
  if (typeof selector !== 'string' || typeof text !== 'string' || typeof pressEnter !== 'boolean' ||
      utf8.encode(selector).length > 4096 || utf8.encode(text).length > 65536 || (selector && !selector.trim()) ||
      selector.includes('\0') || text.includes('\0')) return false;
  if (kind === 'key') return keys.has(input.key);
  if (kind === 'type') return true;
  if (kind !== 'click' && kind !== 'scroll') return false;
  if (![x, y, dx, dy].every(Number.isFinite) || x < 0 || x > 1 || y < 0 || y > 1) return false;
  return kind === 'click' || (Math.abs(dx) <= 100 && Math.abs(dy) <= 100 && (dx !== 0 || dy !== 0));
}

// Chrome serializes each injected function separately. Only inspect the authorized main document.
function inspectPage(origin, input) {
  const page = new URL(location.href);
  if (window !== top || page.origin !== origin || window.origin !== origin || page.username || page.password ||
      !/^https?:$/.test(page.protocol)) return 'changed';
  const protectedFields = 'input[type=password i],input[autocomplete~="current-password" i],' +
    'input[autocomplete~="new-password" i],input[autocomplete~="one-time-code" i]';
  const roots = [document];
  for (const root of roots) {
    if (root.querySelector(protectedFields)) return 'protected';
    for (const el of root.querySelectorAll('*')) {
      if (el.shadowRoot) roots.push(el.shadowRoot);
    }
  }
  if (!input || input.kind === 'scroll') return 'ok';

  function local(address, target) {
    const context = target || document.querySelector('base[target]')?.target || '_self';
    if (!['_self', '_top', '_parent'].includes(context.toLowerCase())) return false;
    const url = new URL(address, document.baseURI);
    return /^https?:$/.test(url.protocol) && url.origin === origin && !url.username && !url.password;
  }

  function safe(el) {
    for (let node = el; node; node = node.parentElement || node.getRootNode().host) {
      if (node.matches('input,textarea,[contenteditable],[role=textbox]') &&
          ['name', 'id', 'placeholder', 'aria-label', 'autocomplete'].some(attr =>
            /pass(?:word|code|wd)|secret|token|api[-_ ]?key|credential|one-time-code|cc-(?:number|csc)|验证码|密码|密钥/i.test(node.getAttribute(attr) || ''))) return false;
      if (node.matches('a[href],area[href]') &&
          (node.hasAttribute('download') || !local(node.getAttribute('href'), node.getAttribute('target')))) return false;
      if (node.form && (node.type === 'submit' || node.type === 'image' || input.pressEnter || input.key === 'Enter')) {
        const submit = node.type === 'submit' || node.type === 'image' ? node :
          [...node.form.elements].find(control => control.type === 'submit');
        const action = submit?.hasAttribute('formaction') ? submit.formAction : node.form.action;
        const target = submit?.hasAttribute('formtarget') ? submit.formTarget : node.form.target;
        if (!local(action, target)) return false;
      }
    }
    return true;
  }

  try {
    if (input.kind !== 'key' && input.selector) {
      const matches = document.querySelectorAll(input.selector);
      return matches.length && matches.length <= 1000 && [...matches].every(safe) ? 'ok' : 'denied';
    }
    let el = document.activeElement;
    if (input.kind === 'click') {
      const x = Math.min(innerWidth - 1, Math.floor((input.x ?? 0) * innerWidth));
      const y = Math.min(innerHeight - 1, Math.floor((input.y ?? 0) * innerHeight));
      el = document.elementFromPoint(x, y);
      while (el?.shadowRoot?.elementFromPoint) {
        const child = el.shadowRoot.elementFromPoint(x, y);
        if (!child || child === el) break;
        el = child;
      }
    } else {
      while (el?.shadowRoot?.activeElement) el = el.shadowRoot.activeElement;
    }
    return el && safe(el) ? 'ok' : 'denied';
  } catch {
    return 'denied';
  }
}

function navigate(origin, action, address) {
  const local = url => /^https?:$/.test(url.protocol) && url.origin === origin && !url.username && !url.password;
  if (window !== top || window.origin !== origin || !local(new URL(location.href))) return;
  if (action === 'open') {
    const url = new URL(address);
    if (!local(url)) return;
    location.assign(url.href);
  } else if (action === 'reload') {
    location.reload();
  } else if (action === 'back' && navigation.canGoBack) {
    navigation.back();
  } else if (action === 'forward' && navigation.canGoForward) {
    navigation.forward();
  } else return;
  return 'Navigating';
}

function redact(value) {
  return value.replace(/[\u0000-\u0008\u000b-\u001f\u007f\u202a-\u202e\u2066-\u2069]/g, '')
    .replace(/\b(?:https?:\/\/|www\.)[^\s<>"']+|\bBearer\s+\S+|GCODE1:\d+:\S+/gi, '[redacted]')
    .replace(/(?:password|token|secret|api[-_ ]?key|authorization|密码|密钥)\s*[:=]\s*\S+/gi, '[redacted]')
    .replace(/\b(?:eyJ[\w-]+\.[\w-]+\.[\w-]*|[a-z0-9+/_-]{40,}={0,2})/gi, '[redacted]');
}

function actionResult({action, input}, value, tab) {
  if (typeof value !== 'string') return {error: 'denied'};
  const title = typeof tab.title === 'string' ? redact(tab.title).slice(0, 256).replace(/[\ud800-\udbff]$/, '') : '';
  const result = {title, loading: tab.status === 'loading' || !!tab.pendingUrl};
  if (action === 'read' || action === 'dom') result.text = redact(value);
  if (action === 'input' && input.kind === 'scroll') result.scrolled = value === 'Scrolled';
  return result;
}

globalThis.GCode = Object.freeze({
  origin: webOrigin, parseCode, sameTab, accepts, allowed, inspectPage, navigate, actionResult
});
