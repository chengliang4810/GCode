const maxLength = 32000, maxNodes = 12000, maxControls = 250;
const omit = 'script,style,noscript,template,iframe,object,embed,canvas,svg,option,datalist';
const block = /^(?:article|section|div|aside|main|header|footer|nav|p|li|dt|dd|tr|pre|blockquote|h[1-6])$/;
let result = '', visited = 0, controls = 0, truncated = false;

function clean(text) {
  return text.replace(/[\u0000-\u0008\u000b-\u001f\u007f\u202a-\u202e\u2066-\u2069]/g, '')
    .replace(/\b(?:https?:\/\/|www\.)[^\s<>"']+/gi, url => url.split(/[?#]/)[0].replace(/\/\/[^/]*@/, '//'))
    .replace(/\bBearer\s+\S+|(?:password|token|secret|api[-_ ]?key|authorization|密码|密钥)\s*[:=]\s*\S+/gi, '[redacted]')
    .replace(/\b(?:eyJ[\w-]+\.[\w-]+\.[\w-]*|[a-z0-9+/_-]{40,}={0,2})/gi, '[redacted]');
}

function append(text) {
  const left = maxLength - result.length;
  if (text.length > left) truncated = true;
  result += text.slice(0, left);
}

function newline() {
  if (result && !result.endsWith('\n')) append('\n');
}

function selector(el) {
  const parts = [];
  for (let node = el; node; node = node.parentElement) {
    const id = node.id;
    if (/^[a-z_][\w-]{0,38}$/i.test(id) && !sensitive.test(id) &&
        document.querySelectorAll('#' + id).length === 1) {
      parts.unshift('#' + id);
      break;
    }
    if (node === document.documentElement) {
      parts.unshift(':root');
      break;
    }
    let n = 1;
    for (let prev = node.previousElementSibling; prev; prev = prev.previousElementSibling) n++;
    parts.unshift(':nth-child(' + n + ')');
  }
  return parts.join(' > ');
}

function describe(el, text) {
  const role = el.getAttribute('role');
  const type = el.localName === 'input' ? 'input:' + el.type :
    /^[a-z]{1,24}$/.test(role || '') ? role : el.localName;
  const label = el.getAttribute('aria-label') || el.getAttribute('placeholder') || text;
  const name = clean(label.slice(0, 512)).replace(/\s+/g, ' ').trim().slice(0, 120).replace(/[\uD800-\uDBFF]$/, '');
  const disabled = el.matches(':disabled,[aria-disabled=true]') ? ' disabled' : '';
  const line = selector(el) + ' | ' + type + disabled + (name ? ' | ' + name : '') + '\n';
  if (result.length + line.length > maxLength - 16) truncated = true;
  else append(line);
}

function visit(el, depth, pre) {
  if (++visited > maxNodes || depth > 96) { truncated = true; return ''; }
  if (el.matches(omit) || protectedTarget(el) || hidden(el)) return '';
  const tag = el.localName;
  const editable = el.matches('input,textarea,select,[role=textbox],[role=searchbox],[role=combobox],[contenteditable]:not([contenteditable=false])');
  const isControl = dom && el.matches(interactive) && el.checkVisibility?.() !== false;
  if (isControl && ++controls > maxControls) { truncated = true; return ''; }

  if (!dom) {
    if (block.test(tag) || tag === 'br') newline();
    if (/^h[1-6]$/.test(tag)) append('#'.repeat(Number(tag[1])) + ' ');
    if (tag === 'li') append('- ');
    if (tag === 'blockquote') append('> ');
    if (tag === 'pre') append('~~~\n');
    if (tag === 'img') append((el.getAttribute('alt') || '').slice(0, 256));
  }

  let text = '';
  pre = pre || tag === 'pre';
  if (!editable) {
    for (let child = el.firstChild; child && !truncated; child = child.nextSibling) {
      if (tag === 'details' && !el.open && child.localName !== 'summary') continue;
      if (child.nodeType === Node.ELEMENT_NODE) {
        const childText = visit(child, depth + 1, pre);
        if (dom && text.length < 512) text += childText;
      } else if (++visited > maxNodes) {
        truncated = true;
      } else if (child.nodeType === Node.TEXT_NODE) {
        if (dom) {
          if (text.length < 512) text += child.data.slice(0, 512);
        } else {
          const slice = child.data.slice(0, maxLength);
          append(pre ? slice : slice.replace(/\s+/g, ' '));
          if (child.length > maxLength) truncated = true;
        }
      }
    }
  }
  if (truncated) return '';
  if (isControl) describe(el, text);
  if (!dom) {
    if (tag === 'td' || tag === 'th') append(' | ');
    if (tag === 'pre') { newline(); append('~~~'); }
    if (block.test(tag)) newline();
  }
  return text.slice(0, 512);
}

if (!document.body) throw new Error('Document body is not ready');
visit(document.body, 0, false);
if (!dom) result = clean(result);
if (result.length > maxLength) truncated = true;
if (truncated) {
  result = result.slice(0, maxLength - 16).replace(/[\uD800-\uDBFF]$/, '').trimEnd() + '\n… [truncated]';
}
return result.trim();
