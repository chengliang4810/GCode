'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const {createHash, createPublicKey} = require('node:crypto');
const {readFileSync} = require('node:fs');
const {join} = require('node:path');
require('./extension/policy.js');

const file = name => readFileSync(join(__dirname, 'extension', name), 'utf8');
const origin = 'http://127.0.0.1:8100';
const other = 'http://127.0.0.1:8101';

test('extension identity, capabilities and local entry points', () => {
  const manifest = JSON.parse(file('manifest.json'));
  const key = Buffer.from(manifest.key, 'base64');
  assert.equal(createPublicKey({key, type: 'spki', format: 'der'}).asymmetricKeyType, 'rsa');
  const id = createHash('sha256').update(key).digest('hex').slice(0, 32)
    .replace(/./g, digit => String.fromCharCode(97 + parseInt(digit, 16)));
  assert.equal(id, 'pchmhppgmhlenollkknfkkdbelmlcljf');
  assert.equal(manifest.manifest_version, 3);
  assert.deepEqual(manifest.permissions, ['activeTab', 'scripting']);
  for (const field of ['host_permissions', 'optional_permissions', 'optional_host_permissions',
    'content_scripts', 'externally_connectable', 'web_accessible_resources']) {
    assert.equal(field in manifest, false);
  }
  const csp = manifest.content_security_policy.extension_pages;
  assert.match(csp, /script-src 'self';/);
  assert.match(csp, /connect-src ws:\/\/127\.0\.0\.1:\*;/);
  const popup = file(manifest.action.default_popup);
  const worker = file(manifest.background.service_worker);
  assert.match(worker, /importScripts\('page\.js'\)/);
  assert.match(worker, /importScripts\('policy\.js'\)/);
  assert.match(worker, /new WebSocket\('ws:\/\/127\.0\.0\.1:' \+ code\.port \+ '\/v1\/tab'\)/);
  assert.match(popup, /src="policy\.js" defer/);
  assert.match(popup, /src="popup\.js" defer/);
  assert.match(popup, /autocomplete="off"/);
  assert.doesNotMatch(popup, /<form|<script[^>]*>[^<]+|https?:\/\//);
  const sources = [worker, file('policy.js'), file('popup.js')].join('\n');
  assert.doesNotMatch(sources, /navigation\.entries\(|history\.|tabs\.go(Back|Forward)/);
  assert.doesNotMatch(sources, /\beval\s*\(|\bFunction\s*\(|\bfetch\s*\(|console\.|\.clipboard\b|\.cookie[s]?\b|localStorage|sessionStorage|indexedDB|chrome\.(storage|debugger|history)|tabs\.(create|remove|captureVisibleTab)/i);
});

test('action shortcut only opens the ordinary consent popup', () => {
  const manifest = JSON.parse(file('manifest.json'));
  assert.deepEqual(manifest.commands, {_execute_action: {suggested_key: {default: 'Alt+Shift+G'}}});
  assert.equal(manifest.action.default_popup, 'popup.html');
  const popup = file('popup.html');
  const script = file('popup.js');
  for (const id of ['code', 'authorize', 'release', 'status', 'site', 'scope', 'error', 'grant']) {
    assert.equal(popup.split('id="' + id + '"').length, 2);
  }
  assert.match(popup, /<button id="authorize" type="button" disabled>/);
  assert.match(popup, /<button id="release" type="button" hidden>/);
  assert.doesNotMatch(file('worker.js'), /chrome\.(commands|action\.onClicked)/);
  assert.doesNotMatch(script, /new WebSocket|executeScript|\.click\(|keydown|keyup|submit/);
  assert.equal(script.split("type: 'authorize'").length, 2);
  assert.match(script, /authorize\.addEventListener\('click',[\s\S]+?port\.postMessage\(\{type: 'authorize'/);
});

test('manual one-time code accepts only exact port and URL-safe token formats', () => {
  const token = 'aB_-'.repeat(10) + '09A';
  for (const port of [1, 80, 8100, 65535]) {
    assert.deepEqual(GCode.parseCode('GCODE1:' + port + ':' + token), {port, token});
  }
  for (const port of ['0', '-1', '65536', '0001', '1.2', ' 1', '1:2', '1/x', '1?x', '']) {
    assert.equal(GCode.parseCode('GCODE1:' + port + ':' + token), null);
  }
  const prefix = 'GCODE1:8100:';
  for (const value of [null, 12, {}, prefix, prefix + token + '=', prefix + token + '\n',
    prefix + token.slice(1), prefix + token + 'B', prefix + token.replace('_', '/'),
    prefix + token.replace('-', '+'), prefix + token + '?q', 'gcode1:8100:' + token]) {
    assert.equal(GCode.parseCode(value), null);
  }
});

test('tab grants survive deactivation and same-origin moves only', () => {
  const session = {origin, tabId: 8};
  const tab = {id: 8, url: origin + '/page?ignored#fragment', active: false};
  assert.equal(GCode.origin(tab.url), origin);
  assert.equal(GCode.origin('https://127.0.0.1:443/a'), 'https://127.0.0.1');
  assert.equal(GCode.origin('http://[::1]:8100/a'), 'http://[::1]:8100');
  assert.ok(GCode.sameTab(session, tab));
  assert.equal(GCode.sameTab(session, tab, other), false);
  assert.equal(GCode.sameTab(session, tab, ''), false);
  assert.ok(GCode.sameTab(session, {...tab, pendingUrl: origin + '/other'}));
  for (const change of [{url: undefined}, {url: ''}, {id: 9}, {discarded: true}, {url: other},
    {pendingUrl: other}, {url: 'https://127.0.0.1:8100'}, {url: 'http://localhost:8100'}]) {
    assert.equal(GCode.sameTab(session, {...tab, ...change}), false);
  }
  assert.equal(GCode.sameTab(session, null), false);
});

test('the ready frame precedes every action, with one outstanding request and heartbeat', () => {
  const ready = {type: 'ready'};
  const action = {type: 'action', id: 1, action: 'read'};
  const pong = {type: 'pong'};
  assert.ok(GCode.accepts({}, ready));
  assert.equal(GCode.accepts({}, action), false);
  assert.equal(GCode.accepts({}, pong), false);
  assert.ok(GCode.accepts({ready: true}, action));
  const session = {ready: true, busy: true, lastID: 1, waiting: true};
  assert.ok(GCode.accepts(session, pong));
  assert.equal(GCode.accepts(session, {...action, id: 2}), false);
  session.busy = session.waiting = false;
  for (const message of [ready, pong, null, {type: 'close'}, action, ...[0, -1, 1.5, 2 ** 53, '2']
    .map(id => ({...action, id}))]) assert.equal(GCode.accepts(session, message), false);
  assert.ok(GCode.accepts(session, {...action, id: 2}));
});

test('navigation and reading are constrained to the granted HTTP origin', () => {
  for (const action of ['read', 'dom', 'back', 'forward', 'reload']) {
    assert.ok(GCode.allowed({action}, origin));
  }
  assert.ok(GCode.allowed({action: 'open', url: origin + '/path?q=1#local'}, origin));
  for (const url of [other, origin + '\\next', origin + '/\n', 'https://127.0.0.1:8100',
    'http://name@127.0.0.1:8100', 'javascript:void(0)', 'blob:' + origin + '/page', 'file:///',
    'about:blank', 'chrome://settings', 'data:text/plain,', '//127.0.0.1:8100', '/next', null]) {
    assert.equal(GCode.allowed({action: 'open', url}, origin), false);
  }
  for (const action of ['close', 'screenshot', 'eval', 'console', 'capture', 'input', 'open', '']) {
    assert.equal(GCode.allowed({action}, origin), false);
  }
  assert.equal(GCode.allowed({action: 'read'}, ''), false);
  assert.equal(GCode.allowed({action: 'read', url: other}, origin), false);
});

test('input preserves Go field names, numeric bounds, keys and UTF-8 size limits', () => {
  const allow = input => GCode.allowed({action: 'input', input}, origin);
  for (const input of [{kind: 'click', selector: '#submit'}, {kind: 'click', x: 0, y: 1},
    {kind: 'scroll', dx: -1, dy: 100}, {kind: 'type', selector: '#query', text: '中文', pressEnter: true},
    {kind: 'type', text: ''}, {kind: 'key', key: 'Enter'}, {kind: 'key', key: 'Space'}]) {
    assert.ok(allow(input));
  }
  for (const input of [null, [], {}, {kind: 'script'}, {kind: 'key', key: 'F12'},
    {kind: 'type', text: '测'.repeat(22000)}, {kind: 'type', selector: '#x\0'}, {kind: 'type', pressEnter: 1},
    {kind: 'click', selector: '  '}, {kind: 'click', x: -1}, {kind: 'click', y: '1'},
    {kind: 'scroll'}, {kind: 'scroll', dy: 101}, {kind: 'scroll', dx: Infinity},
    {kind: 'click', tabId: 9}, {kind: 'key', key: 'Enter', revision: 3}]) assert.equal(allow(input), false);
});

test('results only return read text, sanitized titles, loading and actual scroll outcomes', () => {
  const page = {title: 'Local ' + origin + '/page?key=value', url: origin, id: 7, status: 'complete'};
  const expected = {title: 'Local [redacted]', loading: false};
  const result = (kind, value) => GCode.actionResult({action: 'input', input: {kind}}, value, page);
  assert.deepEqual(result('scroll', 'Scrolled'), {...expected, scrolled: true});
  assert.deepEqual(result('scroll', 'Scroll boundary reached'), {...expected, scrolled: false});
  assert.deepEqual(result('type', 'Text entered'), expected);
  assert.deepEqual(result('click', undefined), {error: 'denied'});
  assert.deepEqual(GCode.actionResult({action: 'reload'}, 'Navigating', {...page, status: 'loading'}),
    {...expected, loading: true});
  for (const action of ['read', 'dom']) {
    const body = '文本 ' + origin + '/secret 密码=sample Bearer sample GCODE1:8100:' + 'A'.repeat(43);
    assert.deepEqual(GCode.actionResult({action}, body, page),
      {...expected, text: '文本 [redacted] [redacted] [redacted] [redacted]'});
  }
});
