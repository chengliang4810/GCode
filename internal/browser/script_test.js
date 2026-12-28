const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
let modulePath;
try {
  modulePath = require.resolve('jsdom', {paths: [__dirname, ...process.env.PATH.split(path.delimiter)]});
} catch {
  process.exit(77);
}
const {JSDOM} = require(modulePath);
const scripts = JSON.parse(fs.readFileSync(0, 'utf8'));
const {window} = new JSDOM(`
  <h1>本地测试</h1><ul><li>列表内容</li></ul>
  <p>https://user:masked1@example.test/path?q=masked2#masked3</p>
  <div style="display:none"><button id="hidden">masked4</button></div>
  <script>masked5</script><details><summary>摘要</summary>masked6</details>
  <form>
    <input id="editor" placeholder="搜索" value="masked7">
    <input type="password" id="pass" placeholder="masked8">
    <input type="file" id="file"><label id="upload" for="file"><span>masked9</span></label>
    <textarea id="memo">masked10</textarea>
    <button id="send"><span>发送</span></button>
  </form>
  <input id="readonly" readonly><button disabled id="disabled"><span>禁用</span></button>
  <input autocomplete="one-time-code" placeholder="masked11">
  <div id="rich" contenteditable="true">masked12</div>
  <div id="group"><button>甲</button><button>乙</button></div>
  <select id="choice"><option value="a">第一项</option><option value="b">第二项</option></select>
`, {runScripts: 'outside-only'});
const d = window.document;
const get = id => d.getElementById(id);
function run(name) {
  const result = window.eval(scripts[name]);
  assert.equal(typeof result, 'string');
  return result;
}

const body = run('read'), dom = run('dom');
assert.match(body, /^# 本地测试\n- 列表内容/);
assert.match(body, /https:\/\/example.test\/path/);
assert.match(dom, /#editor \| input:text \| 搜索/);
assert.match(dom, /#group > :nth-child\(2\) \| button \| 乙/);
for (const line of dom.split('\n')) assert.equal(d.querySelectorAll(line.split(' | ')[0]).length, 1);
assert.doesNotMatch(body + dom, /masked|#pass|#file/);
for (const op of ['password', 'file', 'label', 'hidden', 'disabled', 'disabledChild', 'invalid', 'missing', 'ambiguous', 'readonly']) {
  assert.throws(() => run(op), window.Error, op);
}
get('pass').focus();
for (const op of ['insert', 'Backspace', 'Enter']) assert.throws(() => run(op), /protected/);

const input = get('editor'), events = [];
let submitted = 0;
input.form.addEventListener('submit', e => { e.preventDefault(); submitted++; });
for (const name of ['beforeinput', 'input', 'change', 'keydown', 'keyup']) {
  input.addEventListener(name, e => events.push(e.type));
}
const value = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value');
let instanceWrites = 0;
Object.defineProperty(input, 'value', {get: value.get, set() { instanceWrites++; }});
run('fill');
assert.equal(input.value, scripts.literal);
assert.equal(instanceWrites, 0);
assert.equal(window.bad, undefined);
assert.deepEqual(events, ['beforeinput', 'input', 'change']);
run('clear');
assert.equal(input.value, '');
run('submit');
assert.equal(submitted, 1);
assert.deepEqual(events.slice(-2), ['keydown', 'keyup']);
input.setSelectionRange(0, 1);
run('insert');
assert.equal(input.value, '中文送');
run('ArrowLeft');
run('Delete');
assert.equal(input.value, '中送');
input.addEventListener('keydown', e => e.preventDefault(), {once: true});
run('Enter');
assert.equal(submitted, 1);
input.addEventListener('beforeinput', e => e.preventDefault(), {once: true});
assert.throws(() => run('clear'), /cancelled/);
assert.equal(input.value, '中送');
run('Tab');
const memo = get('memo');
assert.equal(d.activeElement, memo);
memo.value = 'a😀\nbcd';
memo.setSelectionRange(3, 3);
run('Backspace');
assert.equal(memo.value, 'a\nbcd');
run('ArrowDown');
assert.equal(memo.selectionStart, 3);
run('Home');
run('Enter');
assert.equal(memo.value, 'a\n\nbcd');
run('Escape');
assert.equal(d.activeElement, d.body);
run('choice');
assert.equal(get('choice').value, 'b');
run('click');
assert.equal(submitted, 2);
let clicks = 0;
get('group').lastChild.addEventListener('click', () => clicks++);
run('nth');
assert.equal(clicks, 1);

const rich = get('rich');
run('rich');
assert.equal(rich.textContent, 'a<b>c');
assert.equal(rich.children.length, 0);
const range = d.createRange();
range.setStart(rich.firstChild, 1);
range.setEnd(rich.firstChild, 4);
window.getSelection().removeAllRanges();
window.getSelection().addRange(range);
run('insert');
assert.equal(rich.textContent, 'a中文c');
assert.doesNotMatch(run('read') + run('dom'), /a中文c/);
input.addEventListener('beforeinput', () => { input.type = 'password'; }, {once: true});
assert.throws(() => run('clear'), /protected/);
assert.equal(input.value, '中送');

d.body.textContent = '长😀'.repeat(20000);
const long = run('read');
assert.ok(long.length <= 32000 && long.isWellFormed());
assert.match(long, /\[truncated\]$/);
d.body.innerHTML = '<button>按钮</button>'.repeat(260);
assert.match(run('dom'), /\[truncated\]$/);
d.body.innerHTML = ('<button>' + '测试'.repeat(90) + '</button>').repeat(246);
const lines = run('dom').split('\n');
assert.equal(lines.pop(), '… [truncated]');
for (const line of lines) assert.match(line, / \| button \| (测试){60}$/u);
window.close();
