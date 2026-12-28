import assert from 'node:assert/strict';
import {writeFile} from 'node:fs/promises';
import {join} from 'node:path';

function measure() {
  const rect = selector => {
    const {x, y, width, height} = document.querySelector(selector).getBoundingClientRect();
    return {x: x + scrollX, y: y + scrollY, width, height};
  };
  // Let the browser resolve system colors and color-mix to sRGB.
  const ctx = document.createElement('canvas').getContext('2d');
  function luminance(color) {
    ctx.fillStyle = color;
    ctx.fillRect(0, 0, 1, 1);
    const [r, g, b] = Array.from(ctx.getImageData(0, 0, 1, 1).data, v => {
      const s = v / 255;
      return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
    });
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  }
  const canvas = luminance(getComputedStyle(document.body).backgroundColor);
  function contrast(selector, property = 'color', background = canvas) {
    const style = getComputedStyle(document.querySelector(selector));
    const value = luminance(style[property]);
    return (Math.max(value, background) + 0.05) / (Math.min(value, background) + 0.05);
  }
  const button = document.querySelector('#authorize');
  const {left, right, top, bottom} = button.getBoundingClientRect();
  const x = (left + right) / 2, y = (top + bottom) / 2;
  const edges = [[left + 1, y], [right - 1, y], [x, top + 1], [x, bottom - 1]];
  return {
    width: innerWidth, height: innerHeight, font: parseFloat(getComputedStyle(document.body).fontSize),
    overflow: document.documentElement.scrollWidth - document.documentElement.clientWidth,
    theme: matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light',
    lang: document.documentElement.lang, input: rect('#code'), button: rect('#authorize'),
    focused: document.querySelector(':focus-visible')?.id, text: contrast('#scope'), error: contrast('#error'),
    border: contrast('#code', 'borderColor'), outline: contrast('#code', 'outlineColor'),
    buttonText: contrast('#authorize', 'color', luminance(getComputedStyle(button).backgroundColor)),
    hitEdges: edges.every(([x, y]) => document.elementFromPoint(x, y) === button),
  };
}

export async function checkPopup(popup, evidence) {
  const measurements = [];
  const client = await popup.createCDPSession();
  for (const [width, height, font] of [[320, 480, 16], [352, 420, 16], [480, 360, 16], [320, 640, 32]]) {
    await popup.setViewport({width, height});
    await client.send('Page.setFontSizes', {fontSizes: {standard: font}});
    for (const theme of ['light', 'dark']) {
      await popup.emulateMediaFeatures([{name: 'prefers-color-scheme', value: theme}]);
      await popup.type('#code', 'invalid');
      await popup.keyboard.press('Tab');
      const before = await popup.evaluate(measure);
      assert.equal(before.width, width);
      assert.equal(before.theme, theme);
      assert.equal(before.focused, 'authorize');
      if (evidence && width === 320 && font === 16) {
        await popup.screenshot({path: join(evidence, 'keyboard-' + theme + '.png')});
      }
      await popup.keyboard.press('Enter');
      await popup.waitForSelector('#error:not(:empty)');
      const after = await popup.evaluate(measure);
      measurements.push({before, after});
      if (evidence) {
        const file = 'popup-' + width + '-' + theme + (font === 32 ? '-large' : '') + '.png';
        await popup.screenshot({path: join(evidence, file), fullPage: font === 32});
      }
    }
  }
  if (evidence) await writeFile(join(evidence, 'popup.json'), JSON.stringify(measurements, null, 2));
  assert.equal(measurements.at(-1).after.font, measurements[0].after.font * 2);
  for (const {before, after} of measurements) {
    assert.equal(before.overflow, 0);
    assert.equal(after.overflow, 0);
    assert.ok(before.hitEdges, 'button edges must be reachable');
    assert.ok(before.buttonText >= 4.5);
    assert.equal(after.focused, 'code');
    assert.deepEqual(after.input, before.input);
    assert.deepEqual(after.button, before.button);
    assert.equal(after.input.x, after.button.x);
    assert.equal(after.input.width, after.button.width);
    assert.ok(after.input.y + after.input.height <= after.button.y);
    assert.ok(after.button.height >= 24 && after.input.height >= 24 && after.button.width >= 24);
    assert.ok(after.text >= 4.5 && after.error >= 4.5);
    assert.ok(after.border >= 3 && after.outline >= 3);
  }
}
