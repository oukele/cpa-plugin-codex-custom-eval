// 嵌入 CPA 时只同步父页面的主题属性，独立打开时跟随系统外观。
(() => {
  const root = document.documentElement;
  const media = matchMedia('(prefers-color-scheme: dark)');
  const embedded = window.parent !== window;
  root.toggleAttribute('data-embedded', embedded);
  const panel = embedded ? window.frameElement?.ownerDocument.documentElement : null;
  function syncTheme() {
    const theme = panel?.dataset.theme;
    root.dataset.theme = ['light', 'white', 'dark'].includes(theme) ? theme : media.matches ? 'dark' : 'light';
  }
  if (panel) new MutationObserver(syncTheme).observe(panel, { attributes: true, attributeFilter: ['data-theme'] });
  media.addEventListener('change', syncTheme);
  syncTheme();
})();

// 仅使用用户在本插件提交的密钥，所有请求仍由当前 CPA 鉴权。
let api;
(() => {
  const sessionKey = 'cpa-codex-custom-eval.login.v1';
  let key = '';
  let resume;
  let storageAvailable = true;
  const app = document.getElementById('app');
  const connect = document.getElementById('connect');
  const remember = document.getElementById('remember');
  const form = document.getElementById('login');
  const field = document.getElementById('management');
  const error = document.getElementById('loginError');
  const button = form.querySelector('button');
  // 只清除本插件保存的登录信息，不改变管理面板和其他插件的登录状态。
  function forget() {
    key = '';
    remember.checked = false;
    if (!storageAvailable) return true;
    try {
      sessionStorage.removeItem(sessionKey);
      return true;
    } catch {
      error.textContent = '浏览器无法清除插件登录信息，请关闭此标签页。';
      return false;
    }
  }

  function lock(message) {
    document.querySelectorAll('dialog[open]').forEach((dialog) => dialog.close());
    app.hidden = true;
    connect.hidden = false;
    if (forget()) error.textContent = message;
    field.focus();
  }

  api = async (path, body) => {
    if (!key) throw Object.assign(new Error('请先登录插件。'), { status: 401 });
    const response = await fetch('/v0/management/plugins/cpa-codex-custom-eval' + path, {
      method: body === undefined ? 'GET' : 'POST',
      mode: 'same-origin',
      redirect: 'error',
      cache: 'no-store',
      headers: { Authorization: 'Bearer ' + key, 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    if (response.status === 401 || response.status === 403) {
      const message = 'CPA 拒绝了访问，请检查管理密钥和访问权限。';
      lock(message);
      throw Object.assign(new Error(message), { status: response.status });
    }
    const result = await response.json();
    if (!response.ok) {
      // 批次过期时停止轮询，网络中断时允许当前页继续读取未收到的回复。
      throw Object.assign(new Error(result?.error?.message || '请求失败，HTTP ' + response.status), { status: response.status });
    }
    return result;
  };

  // 恢复时只请求一次状态。鉴权失败或连接异常均停在表单，避免反复提交。
  async function login(value) {
    if (button.disabled || !value) return;
    key = value;
    field.value = '';
    field.disabled = remember.disabled = button.disabled = true;
    button.textContent = '正在连接…';
    error.textContent = '';
    try {
      const snapshot = await api('/state');
      if (remember.checked) {
        try {
          sessionStorage.setItem(sessionKey, key);
        } catch {
          lock('浏览器无法暂存密钥，请取消勾选后重新登录。');
          return;
        }
      }
      if (resume) resume(snapshot);
      else resume = startApp(snapshot);
      connect.hidden = true;
      app.hidden = false;
    } catch (e) {
      if (e.status !== 401 && e.status !== 403) lock(e.message);
    } finally {
      field.disabled = button.disabled = false;
      remember.disabled = !storageAvailable;
      button.textContent = '进入检测面板';
      if (!connect.hidden) field.focus();
    }
  }

  form.onsubmit = (event) => {
    event.preventDefault();
    login(field.value.trim());
  };
  document.getElementById('logout').onclick = () => {
    lock('');
    if (!error.textContent) location.reload();
  };

  // 存储被禁用时明确提示，手动登录仍可在当前页内存中工作。
  try {
    const saved = sessionStorage.getItem(sessionKey);
    if (saved) {
      remember.checked = true;
      login(saved);
    }
  } catch {
    storageAvailable = false;
    remember.disabled = true;
    error.textContent = '浏览器禁用了标签页存储，本页可手动登录。';
  }
})();
