'use strict';

importScripts('page.js');
importScripts('policy.js');

const popups = new Set();
let binding = null;

function publish(error = '') {
  const state = binding ? (binding.ready ? 'ready' : 'connecting') : 'idle';
  chrome.action.setBadgeText({text: binding ? (binding.ready ? 'ON' : '…') : ''});
  for (const port of popups) {
    try {
      port.postMessage({state, origin: binding?.origin || '', error});
    } catch {
      popups.delete(port);
    }
  }
}

function release(session, error = '') {
  if (!session || session !== binding) return;
  binding = null;
  session.token = '';
  session.origin = '';
  session.tabId = undefined;
  clearTimeout(session.timeout);
  clearInterval(session.heartbeat);
  const ws = session.ws;
  session.ws = null;
  if (ws) {
    ws.onopen = ws.onmessage = ws.onerror = ws.onclose = null;
    ws.close();
  }
  publish(error);
}

function checkTab(session, tab, changedURL) {
  if (session !== binding) return false;
  if (!GCode.sameTab(session, tab, changedURL)) {
    release(session, 'changed');
    return false;
  }
  return true;
}

async function currentTab(session) {
  if (session !== binding) return null;
  const tab = await chrome.tabs.get(session.tabId).catch(() => null);
  return checkTab(session, tab) ? tab : null;
}

async function inspect(session, input) {
  if (session !== binding) return null;
  const target = input ? {...input} : null;
  if (target) delete target.text;
  const [frame] = await chrome.scripting.executeScript({
    target: {tabId: session.tabId}, injectImmediately: true,
    func: GCode.inspectPage, args: [session.origin, target]
  });
  if (session !== binding) return null;
  if (frame?.frameId !== 0 || !frame.documentId || frame.result !== 'ok') {
    if (frame?.result === 'protected') release(session, 'protected');
    else if (frame?.result !== 'denied') release(session, 'changed');
    return null;
  }
  return frame.documentId;
}

async function perform(session, message) {
  const {action, input, url} = message;
  if (!GCode.allowed(message, session.origin)) return {error: 'denied'};
  const tab = await currentTab(session);
  if (!tab || tab.pendingUrl) return {error: 'changed'};
  if (action === 'input' && input.kind === 'key' && input.key === 'Space') input.key = ' ';
  const documentId = await inspect(session, action === 'input' ? input : null);
  if (!documentId || session !== binding || session.ws.readyState !== WebSocket.OPEN) return {error: 'denied'};

  const read = action === 'read' || action === 'dom';
  const script = read ? {func: gcodeRead, args: [session.origin, action === 'dom']} :
    action === 'input' ? {func: gcodeInput, args: [session.origin, input]} :
      {func: GCode.navigate, args: [session.origin, action, url || '']};
  const [frame] = await chrome.scripting.executeScript({
    target: {tabId: session.tabId, documentIds: [documentId]}, injectImmediately: true, ...script
  });
  if (session !== binding || frame?.frameId !== 0 || frame.documentId !== documentId) {
    return {error: 'changed'};
  }
  const after = await currentTab(session);
  if (!after) return {error: 'changed'};
  return GCode.actionResult(message, frame.result, after);
}

function send(session, message) {
  if (session !== binding) return;
  const ws = session.ws;
  if (ws.readyState !== WebSocket.OPEN) return release(session, 'disconnected');
  ws.send(JSON.stringify(message));
}

async function receive(session, data) {
  if (session !== binding) return;
  const message = JSON.parse(data);
  if (!GCode.accepts(session, message)) return release(session, 'failed');
  if (!session.ready) {
    session.ready = true;
    clearTimeout(session.timeout);
    session.heartbeat = setInterval(() => {
      if (session.waiting) return release(session, 'disconnected');
      session.waiting = true;
      send(session, {type: 'ping'});
    }, 20000);
    publish();
    return;
  }
  if (message.type === 'pong') {
    session.waiting = false;
    return;
  }
  const id = session.lastID = message.id;
  session.busy = true;
  let result;
  try {
    result = await perform(session, message);
  } catch {
    if (session !== binding) return;
    await currentTab(session);
    result = {error: 'unavailable'};
  }
  session.busy = false;
  send(session, {type: 'result', id, ...result});
}

async function authorize(request) {
  if (binding) return;
  const code = GCode.parseCode(request.code);
  request.code = '';
  if (!code) return publish('invalid');
  const {origin, tabId} = request;
  if (!Number.isInteger(tabId) || !origin || origin !== GCode.origin(origin)) return publish('changed');
  const session = binding = {origin, tabId, token: code.token};
  code.token = '';
  publish();
  session.timeout = setTimeout(() => release(session, 'failed'), 10000);
  try {
    const [tab] = await chrome.tabs.query({active: true, lastFocusedWindow: true});
    if (!checkTab(session, tab) || tab.pendingUrl || !await inspect(session) || session !== binding) {
      return release(session, 'changed');
    }
    const ws = session.ws = new WebSocket('ws://127.0.0.1:' + code.port + '/v1/tab');
    ws.onopen = () => {
      ws.onopen = null;
      const token = session.token;
      session.token = '';
      send(session, {type: 'hello', token, origin});
    };
    ws.onmessage = event => receive(session, event.data).catch(() => release(session, 'failed'));
    ws.onerror = ws.onclose = () => release(session, session.ready ? 'disconnected' : 'failed');
  } catch {
    release(session, 'failed');
  }
}

chrome.runtime.onConnect.addListener(port => {
  if (port.name !== 'popup' || port.sender?.id !== chrome.runtime.id ||
      port.sender.url !== chrome.runtime.getURL('popup.html')) return port.disconnect();
  popups.add(port);
  port.onDisconnect.addListener(() => popups.delete(port));
  port.onMessage.addListener(request => {
    if (request?.type === 'authorize') authorize(request);
    if (request?.type === 'release') release(binding);
  });
  publish();
});

chrome.tabs.onUpdated.addListener((id, change, tab) => {
  if (binding?.tabId === id) checkTab(binding, tab, change.url);
});
chrome.tabs.onRemoved.addListener(id => {
  if (binding?.tabId === id) release(binding, 'changed');
});
chrome.tabs.onReplaced.addListener((added, removed) => {
  if (binding?.tabId === removed) release(binding, 'changed');
});

chrome.action.setBadgeBackgroundColor({color: '#146C43'});
publish();
