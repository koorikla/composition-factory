// tests/cf565-starter-icon-dark-contrast.spec.js
const { test, expect } = require('@playwright/test');
const { resetDoc, guardPageErrors, canvasSettled } = require('./helpers');

guardPageErrors();

test('CF-565: Starter Blueprints modal .example-icon badges maintain >= 4.5:1 contrast in dark theme', async ({ page, request }) => {
  await resetDoc(request);
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.goto('/');
  await canvasSettled(page);

  await page.locator('#examplesBtn').click();
  const modal = page.locator('#examplesModal');
  await expect(modal).toBeVisible();
  await expect(modal.locator('.example-card').first()).toBeVisible();

  const lowContrast = await modal.locator('.example-icon').evaluateAll((els) => {
    const parseRGB = (str) => {
      const m = str.match(/\d+/g);
      return m ? m.slice(0, 3).map(Number) : [0, 0, 0];
    };
    const lum = ([r, g, b]) => {
      const [rl, gl, bl] = [r, g, b].map((v) => {
        const c = v / 255;
        return c <= 0.03928 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4);
      });
      return 0.2126 * rl + 0.7152 * gl + 0.0722 * bl;
    };
    const ratio = (c1, c2) => {
      const l1 = lum(c1);
      const l2 = lum(c2);
      return (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
    };
    return els
      .map((el) => {
        const cs = getComputedStyle(el);
        const cr = ratio(parseRGB(cs.backgroundColor), parseRGB(cs.color));
        return {
          text: (el.textContent || '').trim(),
          bg: cs.backgroundColor,
          color: cs.color,
          contrast: Number(cr.toFixed(2)),
        };
      })
      .filter((x) => x.contrast < 4.5);
  });

  const affected = lowContrast.filter((x) => ['IAM', 'APP', 'CRON'].includes(x.text));
  expect(affected).toEqual([]);
});
