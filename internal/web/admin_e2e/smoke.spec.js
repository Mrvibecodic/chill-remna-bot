// Каждый раздел новой страницы открывается без ошибок скриптов.
const {test} = require('@playwright/test');
const {MODE, start, expect} = require('./harness');

test.skip(MODE === 'old', 'только новая страница');

for (const lang of ['ru', 'en']) {
  test('все разделы открываются · ' + lang, async ({page}) => {
    const api = await start(page, {lang});
    await page.goto('/admin/');
    await expect(page.locator('#section-title')).not.toBeEmpty();
    // Шапка подписана названием сервиса из настроек.
    await expect(page.locator('#side .brand-name')).toHaveText('Demo VPN');
    const ids = await page.locator('#nav a').evaluateAll(links => links.map(a => a.getAttribute('href').slice(1)));
    expect(ids.length).toBeGreaterThan(30);
    const russian = [];
    for (const id of ids) {
      await page.evaluate(section => { location.hash = section; }, id);
      await expect(page.locator(`section.pane[data-section="${id}"]`)).toBeVisible();
      await page.waitForTimeout(60);
      if (lang !== 'en') continue;
      russian.push(...await page.evaluate(() => {
        const out = [];
        const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
        while (walker.nextNode()) {
          const v = walker.currentNode.nodeValue;
          if (/[А-Яа-яЁё]/.test(v) && walker.currentNode.parentElement.closest('[hidden]') === null) out.push(location.hash + ' ' + v.trim());
        }
        return out;
      }));
    }
    expect(api.errors).toEqual([]);
    // Данные заглушки (имена, тексты) остаются русскими; интерфейс — нет.
    const data = ['Русский', 'Анна', 'Базовый', 'Привет', 'Главное меню', 'Условия', 'Политика', 'А'];
    expect([...new Set(russian)].filter(v => !data.includes(v.split(' ').slice(1).join(' ')))).toEqual([]);
  });
}
