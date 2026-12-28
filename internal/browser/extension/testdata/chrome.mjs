// Test the host and its extension in Chrome for Testing with a disposable profile.
import assert from 'node:assert/strict';
import {createRequire} from 'node:module';
import {createInterface} from 'node:readline';
import {join} from 'node:path';
import {pathToFileURL} from 'node:url';
import {checkPopup} from './popup.mjs';

const driver = createRequire(import.meta.url).resolve('puppeteer-core', {
  paths: [process.env.GCODE_TEST_PUPPETEER || process.cwd()],
});
const {default: puppeteer} = await import(pathToFileURL(driver));
const [directory, profile, id, url] = process.argv.slice(2);
const evidence = process.env.GCODE_TEST_CFT_EVIDENCE;
const browser = await puppeteer.launch({
  headless: true, pipe: true, enableExtensions: true,
  executablePath: process.env.GCODE_TEST_CFT, userDataDir: profile,
});
try {
  const extension = await browser.installExtension(directory);
  assert.equal(extension.id, id);
  const page = await browser.newPage();
  await page.goto(url);
  await page.bringToFront();
  const popupURL = 'chrome-extension://' + id + '/popup.html';
  async function action() {
    await page.bringToFront();
    const wait = browser.waitForTarget(t => t.type() === 'page' && t.url() === popupURL, {timeout: 9000});
    await page.triggerExtensionAction(extension);
    const popup = await (await wait).asPage();
    popup.setDefaultTimeout(7000);
    return popup;
  }
  // Chrome sizes the toolbar popup itself. Exercise its real page in a
  // resizable tab while activeTab still refers to the local test site.
  const first = await action();
  await first.waitForSelector('#grant:not([hidden])');
  if (evidence) await first.screenshot({path: join(evidence, 'toolbar.png')});
  await first.close();
  const tab = await browser.newPage();
  await page.bringToFront();
  await tab.goto(popupURL);
  await tab.waitForSelector('#grant:not([hidden])', {timeout: 7000});
  await tab.bringToFront();
  await checkPopup(tab, evidence);
  await tab.close();

  const input = createInterface({input: process.stdin, crlfDelay: Infinity});
  for await (const line of input) {
    const command = JSON.parse(line);
    switch (command.step) {
      case 'protected':
      case 'grant': {
        const popup = await action();
        await popup.waitForSelector('#grant:not([hidden])');
        if (evidence && command.step === 'grant') await popup.screenshot({path: join(evidence, 'chrome-permission.png')});
        await popup.type('#code', command.code);
        await popup.click('#authorize');
        if (command.step === 'protected') {
          await popup.waitForSelector('#error:not(:empty)');
          await popup.waitForSelector('#status[data-state=idle]');
          assert.equal(await popup.$eval('#grant', el => el.hidden), true);
          await popup.close();
          break;
        }
        await popup.waitForSelector('#status[data-state=ready]');
        assert.equal(await popup.$eval('#code', el => el.value.length), 0);
        if (evidence) await popup.screenshot({path: join(evidence, 'chrome-connected.png')});
        await popup.close();
        break;
      }
      case 'check':
        assert.equal(await page.$eval('output', el => el.innerText), 'GCode verified');
        if (evidence) await page.screenshot({path: join(evidence, 'chrome-page.png')});
        break;
      case 'revoke': {
        const popup = await action();
        await popup.waitForSelector('#status[data-state=ready]');
        await popup.click('#release');
        await popup.waitForSelector('#status[data-state=idle]');
        await popup.close();
        break;
      }
      case 'navigate':
        await page.goto(command.url);
        break;
      case 'open':
        assert.equal(page.isClosed(), false);
        assert.equal(page.url(), url);
        break;
      default:
        throw new Error('Unknown test step');
    }
    console.log('ok');
  }
} finally {
  await browser.close();
}
