'use strict';

const chinese = chrome.i18n.getUILanguage().startsWith('zh');
document.documentElement.lang = chinese ? 'zh-CN' : 'en';
const copy = chinese ? {
  idle: '未授权', connecting: '正在连接', ready: '已授权',
  scope: '当前对话将能操作此标签页，读取的页面内容会发给模型。仅限上方网站，断开后授权失效。',
  shared: '当前对话可以操作已授权的标签页，读取的内容会发给模型。离开上方网站或断开连接后授权失效。',
  code: '粘贴当前对话的一次性授权码', authorize: '同意并授权此标签页', release: '解除授权', cancel: '取消连接',
  unsupported: '请在要授权的 HTTP 或 HTTPS 网页上打开扩展。',
  protected: '无法授权含密码或一次性验证码输入框的页面。',
  invalid: '授权码格式有误，请重新粘贴完整的授权码。',
  changed: '标签页已更改或无法授权。请检查页面后重新打开扩展。',
  failed: '连接失败，请在当前对话中获取新的授权码。',
  disconnected: '连接已断开，授权已解除。', unavailable: '扩展暂时不可用，请重新打开扩展。'
} : {
  idle: 'Not shared', connecting: 'Connecting', ready: 'Shared',
  scope: 'This chat can control this tab and send page content to the model. Access is limited to the site above and ends on disconnect.',
  shared: 'This chat can control the shared tab and send page content to the model. Access ends on disconnect or when the tab leaves this site.',
  code: 'Paste the one-time code from this chat', authorize: 'Allow access to this tab', release: 'Revoke access', cancel: 'Cancel connection',
  unsupported: 'Open the extension on an HTTP or HTTPS page to share that tab.',
  protected: 'Pages with password or one-time code fields cannot be shared.',
  invalid: 'Invalid code. Paste the complete one-time code.',
  changed: 'The tab changed or is unavailable. Check the page and reopen the extension.',
  failed: 'Connection failed. Get a new code from the current chat.',
  disconnected: 'Disconnected. Access has ended.', unavailable: 'Extension unavailable. Reopen the extension.'
};

const statusLabel = document.getElementById('status');
const site = document.getElementById('site');
const scope = document.getElementById('scope');
const grant = document.getElementById('grant');
const code = document.getElementById('code');
const authorize = document.getElementById('authorize');
const revoke = document.getElementById('release');
const error = document.getElementById('error');
document.querySelector('label').textContent = copy.code;
authorize.textContent = copy.authorize;
const port = chrome.runtime.connect({name: 'popup'});
let tabId;
let version = 0;

async function render({state, origin, error: reason}) {
  const update = ++version;
  code.value = '';
  authorize.disabled = true;
  grant.hidden = true;
  revoke.hidden = state === 'idle';
  revoke.textContent = state === 'ready' ? copy.release : copy.cancel;
  statusLabel.dataset.state = state;
  statusLabel.textContent = copy[state];
  error.textContent = copy[reason] || '';
  site.textContent = origin;
  scope.textContent = state === 'ready' ? copy.shared : copy.scope;
  if (state !== 'idle') return;
  const [tab] = await chrome.tabs.query({active: true, currentWindow: true}).catch(() => []);
  if (update !== version) return;
  tabId = tab?.id;
  site.textContent = GCode.origin(tab?.url);
  const valid = !!site.textContent && Number.isInteger(tabId) && !tab.pendingUrl && !tab.discarded;
  scope.textContent = valid ? copy.scope : copy.unsupported;
  grant.hidden = !valid || reason === 'protected';
  if (!grant.hidden) code.focus();
}

code.addEventListener('input', () => {
  error.textContent = '';
  authorize.disabled = !code.value;
});
authorize.addEventListener('click', () => {
  if (grant.hidden || authorize.disabled) return;
  const value = code.value;
  code.value = '';
  authorize.disabled = true;
  if (!GCode.parseCode(value)) {
    error.textContent = copy.invalid;
    code.focus();
    return;
  }
  port.postMessage({type: 'authorize', code: value, origin: site.textContent, tabId});
});
revoke.addEventListener('click', () => port.postMessage({type: 'release'}));
port.onMessage.addListener(render);
port.onDisconnect.addListener(() => {
  version++;
  code.value = '';
  grant.hidden = revoke.hidden = true;
  statusLabel.removeAttribute('data-state');
  statusLabel.textContent = site.textContent = scope.textContent = '';
  error.textContent = copy.unavailable;
});
window.addEventListener('pagehide', () => { code.value = ''; });
