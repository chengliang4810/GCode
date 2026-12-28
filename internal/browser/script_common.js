"use strict";

const parent = el => el.parentElement || el.getRootNode().host;
const protectedField = 'input[type=password i],input[type=file i],input[type=hidden i]';
const sensitive = /pass(?:word|code|wd)|secret|token|api[-_ ]?key|credential|csrf|one-time-code|cc-(?:name|number|exp|csc)|\botp\b|验证码|密码|口令|密钥|信用卡/i;
const interactive = 'a[href],button,input,textarea,select,summary,[contenteditable]:not([contenteditable=false]),[tabindex],[role=button],[role=link],[role=checkbox],[role=radio],[role=tab],[role=switch],[role=option],[role=menuitem],[role=textbox],[role=combobox],[role=searchbox]';

function hidden(el) {
  if (el.hidden || el.getAttribute('aria-hidden') === 'true' || el.inert) return true;
  const s = getComputedStyle(el);
  return s.display === 'none' || s.visibility === 'hidden' || s.visibility === 'collapse' ||
    s.opacity === '0' || s.contentVisibility === 'hidden';
}

function protectedTarget(el) {
  if (el.matches(protectedField)) return true;
  const control = el.localName === 'label' && el.control;
  if (control) return protectedTarget(control);
  if (!el.matches('input,textarea,select,[contenteditable],[role=textbox],[role=searchbox],[role=combobox]')) return false;
  return ['name', 'id', 'autocomplete', 'placeholder', 'aria-label'].some(attr => sensitive.test(el.getAttribute(attr) || ''));
}
