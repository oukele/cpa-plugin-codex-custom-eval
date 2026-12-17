'use strict';

// 结果弹窗只接收本页已有的批次和回复，按账号聚合，按请求次数分块显示。
function createResultsView({ $, stop, refresh }) {
  const dialog = $('results');
  const grid = $('resultCards');
  const dock = $('resultDock');
  const cards = new Map();
  const labels = {
    waiting: '等待中', running: '检测中', stopping: '停止中', skipped: '未执行',
    expired: '未接收', ok: '已完成', error: '失败', cancelled: '已取消',
  };
  let batch, progress, marked, onlyMarked, cancelled;

  // 关闭和最小化都保留页面内的数据。只有最小化显示右下角的还原按钮。
  function open() {
    if (!cards.size || dialog.open) return;
    dock.hidden = true;
    dialog.showModal();
  }
  $('openResults').onclick = dock.onclick = open;
  $('minimizeResults').onclick = () => {
    dialog.close();
    dock.hidden = false;
    dock.focus({ preventScroll: true });
  };
  $('dismissResults').onclick = $('closeResults').onclick = () => dialog.close();
  $('resultStop').onclick = stop;
  $('resultRetry').onclick = refresh;
  function maximize(full) {
    dialog.classList.toggle('full', full);
    const button = $('maximizeResults');
    button.setAttribute('aria-pressed', String(full));
    button.title = full ? '还原' : '最大化';
    button.setAttribute('aria-label', button.title);
    button.querySelector('path').setAttribute('d', full
      ? 'M4 9h5V4m11 5h-5V4M4 15h5v5m11-5h-5v5'
      : 'M9 4H4v5m11-5h5v5M4 15v5h5m11-5v5h-5');
  }
  $('maximizeResults').onclick = () => maximize(!dialog.classList.contains('full'));

  // 标记针对整个账号，筛选只改变可见性，保留账号下所有回复。
  function filter() {
    if (!marked) onlyMarked = false;
    $('markCount').textContent = marked;
    $('filterMarks').disabled = !marked;
    $('filterMarks').setAttribute('aria-pressed', String(onlyMarked));
    for (const card of cards.values()) card.root.hidden = onlyMarked && !card.marked;
    dialog.classList.toggle('compact', (onlyMarked ? marked : cards.size) === 1);
  }
  $('filterMarks').onclick = () => {
    onlyMarked = !onlyMarked;
    filter();
    grid.scrollTop = 0;
  };

  function makeCard(account, count) {
    const root = $('resultCard').content.firstElementChild.cloneNode(true);
    const name = root.querySelector('strong');
    // 邮箱形式的账号按用户名和域名分行，完整名称保留在悬停提示中。
    name.title = account.name;
    const at = account.name.lastIndexOf('@');
    if (at > 0) {
      const domain = document.createElement('span');
      domain.textContent = account.name.slice(at);
      name.append(account.name.slice(0, at), domain);
    } else {
      name.textContent = account.name;
    }
    // 按提交的次数预留位置，后续只更新对应分块，失败或取消不会挤占下一次。
    const card = { root, id: account.id, attempts: [], received: 0, marked: false };
    for (let i = 1; i <= count; i++) {
      const block = $('resultAttempt').content.firstElementChild.cloneNode(true);
      block.querySelector('strong').textContent = '第 ' + i + ' 次';
      root.append(block);
      card.attempts.push(block);
    }
    const mark = root.querySelector('.mark');
    mark.title = '标记账号';
    mark.setAttribute('aria-label', '标记账号 ' + account.name);
    mark.onclick = () => {
      card.marked = !card.marked;
      marked += card.marked ? 1 : -1;
      mark.title = card.marked ? '取消标记' : '标记账号';
      mark.setAttribute('aria-pressed', String(card.marked));
      filter();
    };
    return card;
  }

  // 已收到的回复无需重复渲染，轮询时保留长文本的滚动位置和选区。
  function paintPending(card) {
    const running = progress.running && progress.active_account_ids.includes(card.id);
    for (let i = card.received; i < card.attempts.length; i++) {
      const active = running && i === card.received;
      let status;
      if (progress.expired) status = 'expired';
      else if (!progress.running || (progress.stopping && !active)) status = 'skipped';
      else status = active ? (progress.stopping ? 'stopping' : 'running') : 'waiting';
      const block = card.attempts[i];
      if (block.dataset.status === status) continue;
      block.dataset.status = status;
      block.querySelector('.attempt-status').textContent = labels[status];
    }
  }

  // 不同账号的回复可能交错到达，按账号和轮次填入对应位置，同一账号始终按顺序完成。
  function receive(reply) {
    const card = cards.get(reply.account_id);
    const block = card.attempts[reply.attempt - 1];
    // 取消的请求也占一个回复位置，不能只按数量判断整批是否正常完成。
    if (reply.status === 'cancelled') cancelled = true;
    block.dataset.status = reply.status;
    block.querySelector('.attempt-status').textContent = labels[reply.status];
    const text = block.querySelector('pre');
    text.textContent = reply.status === 'ok' ? reply.answer : reply.error;
    text.hidden = !text.textContent;
    const metrics = block.querySelector('.attempt-metrics');
    metrics.querySelector('span').textContent = '输入 ' + reply.input + ' · 输出 ' + reply.output + ' Token';
    const time = metrics.querySelector('time');
    time.textContent = (reply.duration_ms / 1000).toFixed(2) + ' s';
    time.title = reply.duration_ms + ' ms';
    metrics.hidden = false;
    card.received = reply.attempt;
  }

  // 新批次和清空操作一起释放卡片、临时标记、原文与批次标题。
  function clear() {
    if (dialog.open) dialog.close();
    dock.hidden = true;
    cards.clear();
    grid.replaceChildren();
    $('resultContext').textContent = $('resultContext').title = '';
    $('resultWarning').textContent = '';
    $('resultWarning').hidden = true;
    batch = progress = null;
    maximize(false);
  }

  function begin(job, accounts, count, context) {
    batch = job.batch;
    progress = job;
    marked = 0;
    cancelled = false;
    onlyMarked = false;
    $('resultContext').textContent = $('resultContext').title = context;
    $('resultCount').textContent = accounts.length + ' 个账号';
    grid.style.setProperty('--card-rows', String(count + 1));
    for (const account of accounts) {
      const card = makeCard(account, count);
      paintPending(card);
      cards.set(card.id, card);
      grid.append(card.root);
    }
    filter();
    open();
    grid.scrollTop = 0;
  }

  // 仅当前批次可以更新进度或停止任务，其他页面发起的批次不覆盖已收齐的回复。
  function update(job, busy, message) {
    if (!batch) return;
    if (job.batch === batch) progress = job;
    const running = progress.running && job.batch === batch;
    const count = progress.done + ' / ' + progress.total;
    const label = progress.expired ? '接收中断' : running ? (progress.stopping ? '停止中' : '检测中')
      : cancelled ? '已停止' : progress.done === progress.total ? '已完成' : '已结束';
    $('resultStatus').textContent = label + ' · ' + count + ' 次请求';
    $('dockProgress').textContent = count;
    $('resultProgress').max = progress.total;
    $('resultProgress').value = progress.done;
    $('resultStop').hidden = !running;
    $('resultStop').disabled = !running || busy || progress.stopping;
    $('resultStop').textContent = running && progress.stopping ? '正在停止…' : '停止检测';
    $('resultWarning').textContent = message || progress.error || '';
    $('resultWarning').hidden = !$('resultWarning').textContent;
    $('resultRetry').hidden = !message || !running;
    $('resultRetry').disabled = busy;
    for (const card of cards.values()) paintPending(card);
  }

  return {
    begin, clear, update, receive,
    expire() { progress = { ...progress, running: false, expired: true }; },
  };
}
