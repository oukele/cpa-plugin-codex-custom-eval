'use strict';

// 管理面板完成认证后加载题库。所有模型回复都通过文本节点展示。
function startApp(state) {
  const $ = (id) => document.getElementById(id);
  const selected = new Set();
  const results = createResultsView({
    $,
    stop: () => $('stop').click(),
    refresh: () => $('refresh').click(),
  });
  let timer, editing, deleting, pending, busy = false;
  const rows = new Map();
  let lastBatch, questionVersion;
  const modelPicker = createPicker($('model'), changeModel, { freeText: true });
  const questionPicker = createPicker($('question'), selectQuestion);
  const modePicker = createPicker($('mode'), (value) => selectPreference('mode', value));
  const effortPicker = createPicker($('effort'), (value) => selectPreference('effort', value));
  const scopePicker = createPicker($('scope'), updateControls);

  // 只迁移旧插件的四项检测设置，新名称下已有的选择优先。
  const preferencePrefix = 'cpa-codex-custom-eval.view.v1.';
  const previousPrefix = 'cpa-custom-eval.view.v1.';
  const efforts = ['none', 'low', 'medium', 'high', 'xhigh', 'max'];
  let preferredModel = readPreference('model', '');
  let modelEdited = false;

  function readPreference(key, initial, allowed) {
    try {
      const saved = localStorage.getItem(preferencePrefix + key);
      const raw = saved ?? localStorage.getItem(previousPrefix + key);
      if (raw === null) return initial;
      const value = JSON.parse(raw);
      if (typeof value !== 'string' || !value || (allowed && !allowed.includes(value))) {
        throw new Error('无效的检测设置');
      }
      if (saved === null) savePreference(key, value);
      return value;
    } catch {
      $('notice').textContent = '部分检测设置无法恢复，请在运行前确认模型、请求模式、推理强度和并发账号数。';
      $('notice').hidden = false;
      return initial;
    }
  }

  function savePreference(key, value) {
    try {
      localStorage.setItem(preferencePrefix + key, JSON.stringify(value));
    } catch {
      $('notice').textContent = '浏览器无法保存检测设置，本次选择仅在当前页面生效。';
      $('notice').hidden = false;
    }
  }

  function selectPreference(key, value) {
    savePreference(key, value);
    updateControls();
  }

  // 输入关键词和清空输入框都只影响本页，不将搜索中的内容记为已选模型。
  function changeModel(value) {
    modelEdited = true;
    if (value !== undefined && state.models.includes(value)) {
      preferredModel = value;
      savePreference('model', value);
    }
    updateControls();
  }

  // 下拉项和批次标题沿用说明中的模式名称，避免同一模式出现不同叫法。
  const modeNotes = $('modeHint').querySelectorAll('[data-mode]');
  const modeLabels = Object.fromEntries([...modeNotes].map((note) => [note.dataset.mode, note.querySelector('strong').textContent]));
  const initialMode = readPreference('mode', 'light', Object.keys(modeLabels));
  modePicker.setOptions(Object.entries(modeLabels).map(([value, label]) => ({ value, label })), initialMode);
  effortPicker.setOptions(efforts.map((value) => ({ value, label: value })), readPreference('effort', 'low', efforts));
  const concurrencyInput = $('concurrency');
  const limits = Array.from({ length: Number(concurrencyInput.max) }, (_, i) => String(i + 1));
  concurrencyInput.value = readPreference('concurrency', '3', limits);
  setScopeOptions('all');

  // 仅当本页发起过检测时，允许切换到本次参与的账号。
  function setScopeOptions(value) {
    scopePicker.setOptions([
      { value: 'all', label: '全部账号' },
      { value: 'available', label: '仅可测试' },
      { value: 'selected', label: '仅已选' },
      { value: 'batch', label: '仅本次检测', disabled: !lastBatch },
    ], value);
  }

  function node(tag, text, kind) {
    const element = document.createElement(tag);
    if (text != null) element.textContent = text;
    if (kind) element.className = kind;
    return element;
  }

  const current = () => state.questions.find((q) => q.id === questionPicker.value);
  const validModel = () => state.models.includes(modelPicker.value);
  const validCount = (input) => input.validity.valid && Number.isInteger(input.valueAsNumber) ? input.valueAsNumber : 0;

  // 过滤和提交共用同一组条件。变更模型不自动移除勾选，避免实际测试范围与预期不同。
  function blocker(account) {
    if (account.removed) return '账号已移除';
    if (account.disabled) return '已禁用';
    if (account.unavailable) return '暂不可用';
    if (!account.models.length) return '无可检测模型';
    if (validModel() && !account.models.includes(modelPicker.value)) return '不支持所选模型';
    return '';
  }

  function visible(account) {
    if (!account.name.toLowerCase().includes($('search').value.trim().toLowerCase())) return false;
    switch (scopePicker.value) {
      case 'available': return !blocker(account);
      case 'selected': return selected.has(account.id);
      case 'batch': return !!lastBatch?.ids.has(account.id);
      default: return true;
    }
  }

  // 只为题目提供复制操作。剪贴板不可用时选中提示词供手动复制。
  function bindCopy(button, pre) {
    button.onclick = async () => {
      try {
        await navigator.clipboard.writeText(pre.textContent);
        button.textContent = '已复制';
      } catch {
        const range = document.createRange();
        range.selectNodeContents(pre);
        const selection = window.getSelection();
        selection.removeAllRanges();
        selection.addRange(range);
        button.textContent = '请手动复制';
      }
      setTimeout(() => { button.textContent = '复制'; }, 1600);
    };
  }

  // 账号行按 ID 复用，轮询和筛选不重建原文，保留展开状态与文本选择。
  function makeRow(account) {
    const { id } = account;
    const root = node('article');
    const line = node('div', null, 'grid row');
    const check = node('input');
    check.type = 'checkbox';
    check.onchange = () => {
      if (check.checked) selected.add(id);
      else selected.delete(id);
      updateControls();
    };
    const name = node('strong');
    const status = node('small');
    const identity = node('div', null, 'identity');
    identity.append(name, status);
    const title = node('label', null, 'row-title');
    title.append(check, identity);
    const progress = node('span', '—', 'row-progress');
    const test = node('button', '测试', 'single');
    test.onclick = () => run([id]);
    line.append(title, progress, test);
    const replies = node('div', null, 'attempts');
    replies.hidden = true;
    const toggle = node('button', '', 'link fold');
    toggle.hidden = true;
    toggle.onclick = () => {
      replies.hidden = !replies.hidden;
      toggle.textContent = replies.hidden ? '展开回复' : '收起回复';
      toggle.setAttribute('aria-expanded', String(!replies.hidden));
    };
    root.append(line, replies, toggle);
    return { root, account, check, name, status, progress, test, replies, toggle };
  }

  // 已不在目录中的账号仍可查看本页回复，但不能再次提交。
  function reconcileRows() {
    const ids = new Set(state.accounts.map((a) => a.id));
    for (const [id, row] of rows) {
      if (ids.has(id)) continue;
      selected.delete(id);
      if (lastBatch?.ids.has(id)) row.account.removed = true;
      else {
        row.root.remove();
        rows.delete(id);
      }
    }
    for (const a of state.accounts) {
      if (!rows.has(a.id)) {
        const row = makeRow(a);
        rows.set(a.id, row);
        $('accounts').append(row.root);
      }
      const row = rows.get(a.id);
      row.account = a;
      row.name.textContent = a.name;
      row.check.setAttribute('aria-label', '选择 ' + a.name);
      row.test.setAttribute('aria-label', '单独测试 ' + a.name);
    }
  }

  // 行内测试只受本行条件约束，批量按钮要求包括筛选外账号在内的全部勾选项都可用。
  function updateControls() {
    const job = state.job;
    const locked = job.running || busy;
    const q = current();
    const count = validCount($('runs'));
    const limit = validCount(concurrencyInput);
    const modelOK = validModel();
    const ready = !locked && q && count && modelOK;
    let shown = 0, eligible = 0, checked = 0, hidden = 0, blocked = 0, available = 0;
    for (const [id, row] of rows) {
      const reason = blocker(row.account);
      const chosen = selected.has(id);
      const show = visible(row.account);
      if (!reason) available++;
      if (chosen && reason) blocked++;
      if (chosen && !show) hidden++;
      row.root.hidden = !show;
      if (!show) continue;
      shown++;
      if (!reason) {
        eligible++;
        if (chosen) checked++;
      }
      row.check.checked = chosen;
      row.check.disabled = locked || (!!reason && !chosen);
      row.status.textContent = reason || (modelOK ? '支持所选模型' : '可用');
      row.status.classList.toggle('warning', !!reason);
      row.test.disabled = !ready || !!reason;
      row.test.title = reason || (!modelOK ? '请先选择模型' : '仅测试此账号，共 ' + count + ' 次请求');
      const active = job.running && job.active_account_ids.includes(id);
      const target = lastBatch?.ids.has(id);
      const n = row.replies.childElementCount;
      let label = '—';
      if (target) {
        const total = lastBatch.repeat;
        const waiting = pending && !job.stopping && n < total;
        const cancelled = row.replies.lastElementChild?.dataset.status === 'cancelled';
        const prefix = cancelled ? '已取消' : waiting ? '等待中' : n === total ? '已完成' : '已结束';
        label = prefix + ' ' + n + '/' + total;
      }
      if (active) label = (job.stopping ? '停止中' : '检测中') + (pending ? ' ' + n + '/' + lastBatch.repeat : '');
      row.progress.textContent = label;
      row.root.classList.toggle('active', active);
    }
    $('counts').textContent = shown + ' / ' + rows.size;
    $('empty').hidden = shown !== 0;
    $('empty').textContent = rows.size ? '没有符合条件的账号，请调整筛选。' : '暂无 Codex 账号';
    $('all').checked = eligible > 0 && checked === eligible;
    $('all').indeterminate = checked > 0 && checked < eligible;
    $('all').disabled = locked || !eligible;
    $('clear').disabled = locked || !selected.size;
    $('clearReplies').disabled = busy || !!pending || !lastBatch;
    $('refresh').disabled = busy;
    $('refresh').title = pending ? '立即获取本次检测的进度和新回复' : '刷新账号、模型、题库和任务进度，保留本页回复';
    $('preview').hidden = !q;
    $('runs').disabled = locked || !q;
    concurrencyInput.disabled = locked;
    $('runsHint').textContent = q ? '消耗账号额度 · 本轮结束后恢复默认 ' + q.repeat + ' 次' : '请先新增题目';
    for (const id of ['add', 'save', 'confirmRemove']) $(id).disabled = locked;
    modelPicker.setDisabled(locked);
    questionPicker.setDisabled(locked || !q);
    modePicker.setDisabled(locked);
    // 搜索词不改变当前请求模式，只标出已经选定的选项。
    for (const note of modeNotes) {
      const active = note.dataset.mode === modePicker.value;
      note.classList.toggle('current', active);
      note.querySelector('small').hidden = !active;
    }
    effortPicker.setDisabled(locked);
    $('edit').disabled = $('remove').disabled = locked || !q;
    const total = selected.size * count;
    $('run').hidden = job.running;
    $('run').disabled = !ready || !limit || !selected.size || blocked > 0 || total > 500;
    $('run').textContent = '测试所选 (' + selected.size + ')';
    const scope = hidden ? '含筛选外 ' + hidden + ' 个账号 · ' : '';
    const parallel = selected.size > 1 && limit ? ' · 最多同时检测 ' + Math.min(selected.size, limit) + ' 个账号' : '';
    const estimate = selected.size ? '批量共 ' + total + ' 次请求' + parallel : '可单独测试或勾选批量测试';
    $('estimate').textContent = modelOK ? available + ' 个账号可测试 · ' + scope + estimate : '请选择模型';
    const problem = $('problem');
    if (q && !count) problem.textContent = '每账号次数请输入 1–10 的整数。';
    else if (!limit) problem.textContent = '批量检测的并发账号数请输入 1–10 的整数。';
    else if (!state.models.length) problem.textContent = '暂无可用模型，请刷新状态或检查 CPA 模型目录。';
    else if (preferredModel && !state.models.includes(preferredModel) && (!modelEdited || modelPicker.value === preferredModel)) {
      problem.textContent = '上次选择的模型「' + preferredModel + '」当前不可用，请重新选择模型。';
    } else if (modelPicker.value && !modelOK) problem.textContent = '请从搜索结果中选择完整的模型名称。';
    else if (blocked) problem.textContent = '已选账号中有 ' + blocked + ' 个不可测试，请切换模型或在「仅已选」中取消勾选。';
    else if (total > 500) problem.textContent = '单批上限为 500 次，请减少账号或次数。';
    else problem.textContent = '';
    problem.hidden = !problem.textContent;
    $('stop').hidden = !job.running;
    $('stop').disabled = busy || job.stopping;
    $('stop').textContent = job.stopping ? '正在停止…' : '停止检测';
    $('progressBox').hidden = !job.running;
    if (job.running) {
      // 进度以服务端当前活动账号为准，包含筛选范围外的账号和其他页面发起的任务。
      const ids = job.active_account_ids;
      const phase = job.stopping ? '停止中' : '检测中';
      const detail = ids.length === 1 ? rows.get(ids[0])?.account.name : ids.length ? ids.length + ' 个账号' : '';
      $('progressLabel').textContent = (pending ? '' : '其他页面发起 · ') + phase + (detail ? ' · ' + detail : '');
      $('progressCount').textContent = job.done + ' / ' + job.total;
      $('progress').max = job.total;
      $('progress').value = job.done;
    }
    $('jobError').hidden = !job.error;
    $('jobError').textContent = job.error || '';
    results.update(job, busy, pending && !$('notice').hidden ? $('notice').textContent : '');
  }

  // 只有切换题目或题库内容变化时恢复默认次数。刷新账号目录时沿用本次临时值。
  function selectQuestion() {
    const q = current();
    const version = q && [state.revision, q.id].join('/');
    if (questionVersion !== version) {
      questionVersion = version;
      $('runs').value = q?.repeat ?? '';
      $('prompt').textContent = q?.prompt || '';
    }
    updateControls();
  }

  function paint(questionID = questionPicker.value) {
    // 刷新后按题目 ID 恢复选择，新增后选中新题，删除后沿用原先的首项选择逻辑。
    const options = state.questions.map((q) => ({ value: q.id, label: q.name }));
    const selectedID = options.some((item) => item.value === questionID) ? questionID : options[0]?.value;
    $('question').placeholder = options.length ? '搜索或选择题目' : '请先新增题目';
    questionPicker.setOptions(options, selectedID);
    modelPicker.setOptions(state.models.map((value) => ({ value, label: value })));
    // 列表加载后只恢复仍可用的模型。用户编辑过输入框后，刷新目录不再覆盖当前输入。
    if (!modelEdited && preferredModel) modelPicker.setValue(preferredModel);
    reconcileRows();
    selectQuestion();
  }

  // 仅清除本页当前批次，同时释放行内回复和对比卡片。
  function clearReplies() {
    results.clear();
    lastBatch = null;
    $('batchInfo').hidden = true;
    $('context').textContent = $('sentPrompt').textContent = '';
    $('sent').open = false;
    setScopeOptions(scopePicker.value === 'batch' ? 'all' : scopePicker.value);
    for (const row of rows.values()) {
      row.replies.replaceChildren();
      row.toggle.hidden = row.replies.hidden = true;
    }
    reconcileRows();
  }

  // 仅在请求被接受后替换旧回复。保留实际提交的提示词和选项，避免后续改动影响结果标签。
  function beginBatch(batch, body) {
    // 手动输入完整 ID 也可直接测试。只在 CPA 接受批次后记住这类输入。
    if (body.model !== preferredModel) {
      preferredModel = body.model;
      savePreference('model', body.model);
    }
    const q = current();
    const hiddenTargets = body.account_ids.some((id) => rows.get(id).root.hidden);
    const focusBatch = scopePicker.value === 'batch' || hiddenTargets;
    clearReplies();
    pending = { batch, offset: 0 };
    lastBatch = { ids: new Set(body.account_ids), repeat: body.repeat };
    state.job = { batch, running: true, active_account_ids: [], done: 0, total: body.account_ids.length * body.repeat };
    $('batchInfo').hidden = false;
    $('context').textContent = ['本次检测', q.name, body.model, modeLabels[body.mode], body.effort,
      body.account_ids.length + ' 个账号', '每账号 ' + body.repeat + ' 次'].join(' · ');
    $('sentPrompt').textContent = q.prompt;
    results.begin(state.job, body.account_ids.map((id) => rows.get(id).account), body.repeat,
      [q.name, body.model, modeLabels[body.mode], body.effort].join(' · '));
    setScopeOptions(scopePicker.value);
    if (focusBatch) showBatch();
    updateControls();
  }

  function showBatch() {
    $('search').value = '';
    scopePicker.setValue('batch');
    updateControls();
  }

  // 原始输出只进入文本节点。追加时保留用户主动收起的状态。
  function showReply(reply) {
    const row = rows.get(reply.account_id);
    const item = node('section', null, 'attempt');
    item.dataset.status = reply.status;
    const meta = node('div', null, 'meta');
    meta.append(node('strong', '第 ' + reply.attempt + ' 次'),
      node('small', reply.duration_ms + ' ms · 输入 ' + reply.input + ' / 输出 ' + reply.output + ' tokens'));
    item.append(meta);
    if (reply.status === 'ok') {
      item.append(node('pre', reply.answer));
    } else if (reply.status === 'cancelled') {
      item.append(node('p', '请求已取消'));
    } else {
      item.append(node('p', '请求失败 · ' + reply.error, 'danger'));
    }
    if (!row.replies.childElementCount) {
      row.toggle.hidden = row.replies.hidden = false;
      row.toggle.textContent = '收起回复';
      row.toggle.setAttribute('aria-expanded', 'true');
    }
    row.replies.append(item);
  }

  // 只消费本页发起的批次，完整接收后主动释放插件内存。
  async function receive() {
    const { batch, offset } = pending;
    const page = await api('/results', { batch, offset });
    state.job = page.job;
    for (const reply of page.results) {
      showReply(reply);
      results.receive(reply);
      pending.offset++;
    }
    if (!page.job.running) {
      // 工具栏次数只用于本轮测试。实际次数已保留在本批次标题中。
      $('runs').value = current()?.repeat ?? '';
      pending = null;
      await api('/release', { batch });
    }
  }

  // 串行刷新和写操作，避免轮询旧结果覆盖停止指令或刚保存的题目。
  function poll() {
    clearTimeout(timer);
    if (state.job.running) timer = setTimeout(() => request(), 1800);
  }

  async function request(path, body) {
    if (busy) return;
    clearTimeout(timer);
    busy = true;
    const alert = $('notice');
    alert.hidden = true;
    $('formError').textContent = '';
    updateControls();
    let applied = false;
    let refreshed = false;
    try {
      let result;
      if (path) {
        result = await api(path, body);
        applied = true;
        $('editor').close();
        $('confirmDialog').close();
      }
      if (path === '/run') beginBatch(result.batch, body);
      if (pending) {
        await receive();
      } else {
        state = await api('/state');
        paint(result?.id);
      }
      refreshed = true;
    } catch (error) {
      // 登录失效由登录页统一提示，不自动重放写入或检测请求。
      if (error.status === 401 || error.status === 403) return;
      // 过期批次无法继续拉取。其他读取失败保留偏移量，刷新状态可从中断处继续。
      if (pending && error.status === 410) {
        results.expire();
        pending = null;
        $('runs').value = current()?.repeat ?? '';
        state.job = { running: false };
      }
      if ($('editor').open) $('formError').textContent = error.message;
      else {
        $('confirmDialog').close();
        alert.textContent = error.message + (pending || state.job.running ? ' 请点击「刷新状态」继续查看进度。' : applied ? ' 操作已提交。' : '');
        alert.hidden = false;
      }
    } finally {
      busy = false;
      updateControls();
      // 刷新失败时留出处理权限或网络问题的时间，避免连续请求。
      if (refreshed) poll();
    }
  }

  // 保留打开编辑器时的版本，防止覆盖另一个面板已经更新的题库。
  function edit(q) {
    editing = { id: q?.id || '', revision: state.revision };
    $('editTitle').textContent = q ? '编辑题目' : '新增题目';
    const values = q || { repeat: 1 };
    for (const key of ['name', 'prompt', 'repeat']) $('form').elements.namedItem(key).value = values[key] ?? '';
    $('formError').textContent = '';
    $('editor').showModal();
  }

  $('form').onsubmit = (event) => {
    event.preventDefault();
    const question = Object.fromEntries(new FormData(event.target));
    question.id = editing.id;
    question.repeat = Number(question.repeat);
    request('/save', { question, revision: editing.revision });
  };
  $('add').onclick = () => edit();
  $('edit').onclick = () => edit(current());
  $('cancelEdit').onclick = () => $('editor').close();
  $('remove').onclick = () => {
    deleting = { id: current().id, revision: state.revision };
    $('confirmMessage').textContent = '确定删除「' + current().name + '」？';
    $('confirmDialog').showModal();
  };
  $('confirmRemove').onclick = () => request('/delete', deleting);
  $('cancelRemove').onclick = () => $('confirmDialog').close();

  // 单行按钮单独传入该账号，不改变勾选范围。提交前重新核对全部目标和请求总量。
  function run(ids) {
    const count = validCount($('runs'));
    // 单独测试只使用一个名额，批量测试按实际勾选数限制并发，不改写用户偏好。
    const concurrency = ids.length === 1 ? 1 : Math.min(ids.length, validCount(concurrencyInput));
    if (state.job.running || busy || !count || !concurrency || !current() || !validModel() || !ids.length || ids.length * count > 500) return;
    if (ids.some((id) => !rows.has(id) || blocker(rows.get(id).account))) return;
    request('/run', {
      question_id: current().id, revision: state.revision, account_ids: ids,
      model: modelPicker.value, mode: modePicker.value, effort: effortPicker.value, repeat: count, concurrency,
    });
  }

  $('run').onclick = () => run([...selected]);
  $('stop').onclick = () => request('/stop', { batch: state.job.batch });
  $('all').onchange = () => {
    for (const [id, row] of rows) {
      if (row.root.hidden || blocker(row.account)) continue;
      if ($('all').checked) selected.add(id);
      else selected.delete(id);
    }
    updateControls();
  };
  $('clear').onclick = () => {
    selected.clear();
    if (scopePicker.value === 'selected') scopePicker.setValue('all');
    updateControls();
  };
  $('runs').oninput = $('search').oninput = updateControls;
  // 清空和越界输入只触发提示，保留上次有效的并发设置。
  concurrencyInput.oninput = () => {
    const limit = validCount(concurrencyInput);
    if (limit) savePreference('concurrency', String(limit));
    updateControls();
  };
  $('refresh').onclick = () => request();
  $('viewBatch').onclick = showBatch;
  $('clearReplies').onclick = () => {
    clearReplies();
    updateControls();
  };
  bindCopy($('copyPrompt'), $('prompt'));
  paint();
  poll();

  // 重新登录后复用界面和已收到的回复，只继续读取当前批次。
  return (snapshot) => {
    if (pending) return request();
    state = snapshot;
    paint();
    poll();
  };
}
