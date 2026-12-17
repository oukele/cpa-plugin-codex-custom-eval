// 用隔离的模拟页面检查登录流程。所有存储和 HTTP 请求都在进程内完成。
const { test } = require('node:test');
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { join } = require('node:path');
const vm = require('node:vm');

const script = readFileSync(join(__dirname, '../internal/plugin/web/login.js'), 'utf8');
const sessionKey = 'cpa-codex-custom-eval.login.v1';
const tick = () => new Promise((resolve) => setImmediate(resolve));

function page(storage = new Map(), status = 200) {
  const requests = [];
  const elements = new Map();
  function element(id) {
    if (!elements.has(id)) {
      elements.set(id, {
        hidden: id === 'app', value: '', checked: false, textContent: '', focus() {},
        querySelector: (selector) => element(selector),
      });
    }
    return elements.get(id);
  }
  const window = {};
  window.parent = window;
  const context = vm.createContext({
    window,
    document: {
      getElementById: element, querySelectorAll: () => [],
      documentElement: { dataset: {}, toggleAttribute() {} },
    },
    matchMedia: () => ({ addEventListener() {} }),
    location: { reload() {} },
    sessionStorage: {
      getItem: (k) => storage.get(k),
      setItem: (k, v) => storage.set(k, v),
      removeItem: (k) => storage.delete(k),
    },
    fetch: async (url, options) => {
      requests.push({ url, options });
      return { status, ok: status === 200, json: async () => ({}) };
    },
    startApp: () => () => {},
  });
  vm.runInContext(script, context);
  return {
    element, requests, storage,
    async submit(remember) {
      element('management').value = 'test-input';
      element('remember').checked = remember;
      element('login').onsubmit({ preventDefault() {} });
      await tick();
    },
    expire() {
      status = 403;
      return vm.runInContext("api('/state')", context);
    },
  };
}

test('默认登录只在本页有效，首次访问不会请求模型或管理接口', async () => {
  const p = page();
  assert.equal(p.requests.length, 0);
  await p.submit(false);
  assert.equal(p.element('app').hidden, false);
  assert.equal(p.storage.size, 0);
  assert.equal(p.element('management').value, '');
  assert.equal(page(p.storage).requests.length, 0);
});

test('主动记住后刷新只读取状态，退出只清除本插件登录', async () => {
  const p = page(new Map([['other', 'unchanged']]));
  await p.submit(true);
  const next = page(p.storage);
  await tick();
  assert.equal(next.requests.length, 1);
  const { url, options } = next.requests[0];
  assert.equal(url, '/v0/management/plugins/cpa-codex-custom-eval/state');
  assert.equal(options.method, 'GET');
  assert.equal(options.mode, 'same-origin');
  assert.equal(options.redirect, 'error');
  assert.equal(options.headers.Authorization, 'Bearer test-input');
  assert.equal(next.element('app').hidden, false);
  next.element('logout').onclick();
  assert.deepEqual([...p.storage], [['other', 'unchanged']]);
});

test('首次登录被拒绝时不暂存密钥', async () => {
  const p = page(new Map(), 401);
  await p.submit(true);
  assert.equal(p.storage.size, 0);
  assert.equal(p.element('app').hidden, true);
  assert.equal(p.requests.length, 1);
});

test('自动登录被拒绝时清除过期值，停在登录页', async () => {
  const p = page(new Map([[sessionKey, 'expired']]), 401);
  await tick();
  assert.equal(p.storage.size, 0);
  assert.equal(p.requests.length, 1);
  assert.equal(p.element('connect').hidden, false);
  assert.ok(p.element('loginError').textContent);
});

test('运行中失去权限时重新登录，不自动重发检测', async () => {
  const p = page();
  await p.submit(true);
  await assert.rejects(p.expire(), { status: 403 });
  assert.equal(p.storage.size, 0);
  assert.equal(p.requests.length, 2);
  assert.equal(p.element('app').hidden, true);
});

test('禁用标签页存储时可用内存登录', async () => {
  const p = page({ get() { throw Error('blocked'); } });
  assert.equal(p.element('remember').disabled, true);
  await p.submit(false);
  assert.equal(p.element('app').hidden, false);
  assert.equal(p.element('remember').disabled, true);
});
