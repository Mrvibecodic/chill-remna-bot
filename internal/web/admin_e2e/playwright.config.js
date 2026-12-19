// Браузерные тесты кабинета: страница и скрипты берутся из репозитория,
// API подменяется заглушкой (harness.js). ADMIN_PAGE=old — прогон на прежней
// странице (путь к ней в ADMIN_OLD_HTML), чтобы сверить сценарии до и после замены.
const {defineConfig, devices} = require('@playwright/test');

module.exports = defineConfig({
  testDir: '.',
  testMatch: '*.spec.js',
  timeout: 30000,
  fullyParallel: true,
  reporter: 'list',
  use: {
    baseURL: 'https://admin.test',
    launchOptions: process.env.CHROME_PATH ? {executablePath: process.env.CHROME_PATH} : {},
  },
  projects: [
    {name: 'desktop', use: {viewport: {width: 1366, height: 900}}},
    {name: 'phone', use: {...devices['Pixel 7']}},
  ],
});
