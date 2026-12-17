'use strict';

// 下拉框共用搜索、键盘导航和选中样式。模型允许直接输入 ID，其他字段的搜索词不作为提交值。
function createPicker(input, onChange, { freeText = false } = {}) {
  const label = input.getAttribute('aria-label');
  const root = document.createElement('div');
  root.className = 'picker';
  const clear = document.createElement('button');
  clear.type = 'button';
  clear.className = 'picker-clear';
  clear.textContent = '×';
  clear.setAttribute('aria-label', '清空' + label + (freeText ? '' : '搜索词'));
  const list = document.createElement('div');
  list.className = 'picker-list';
  list.id = input.id + '-list';
  list.setAttribute('role', 'listbox');
  list.setAttribute('aria-label', label);
  list.hidden = clear.hidden = true;
  input.replaceWith(root);
  root.append(input, clear, list);
  input.setAttribute('role', 'combobox');
  input.setAttribute('aria-controls', list.id);
  input.setAttribute('aria-autocomplete', 'list');
  input.setAttribute('aria-expanded', 'false');
  input.autocomplete = 'off';
  input.spellcheck = false;

  let options = [];
  let choices = [];
  let selected;
  let active = -1;

  // 搜索题目时按名称过滤，选中和回显按 ID 处理，避免同名题目串用。
  function setValue(value) {
    selected = options.find((item) => item.value === value && !item.disabled);
    input.value = selected?.label ?? '';
    clear.hidden = !input.value;
    close();
  }

  function close() {
    list.hidden = true;
    input.setAttribute('aria-expanded', 'false');
    input.removeAttribute('aria-activedescendant');
    active = -1;
    if (!freeText) input.value = selected?.label ?? '';
    clear.hidden = !input.value;
  }

  function highlight(index) {
    if (active >= 0) list.children[active].classList.remove('current');
    active = index;
    const item = list.children[index];
    item.classList.add('current');
    input.setAttribute('aria-activedescendant', item.id);
    item.scrollIntoView({ block: 'nearest' });
  }

  // 渲染时只创建文本节点，键盘和指针都不能选中尚未开放的「仅本次检测」。
  function open(filter) {
    if (input.disabled) return;
    const query = filter ? input.value.trim().toLowerCase() : '';
    choices = options.filter((item) => item.label.toLowerCase().includes(query));
    const items = choices.map((item, index) => {
      const option = document.createElement('div');
      option.id = input.id + '-option-' + index;
      option.setAttribute('role', 'option');
      option.setAttribute('aria-selected', String(freeText ? input.value.trim() === item.value : item === selected));
      option.setAttribute('aria-disabled', String(!!item.disabled));
      option.textContent = item.label;
      option.onclick = () => choose(item);
      return option;
    });
    if (!items.length) {
      const empty = document.createElement('div');
      empty.setAttribute('role', 'status');
      empty.textContent = options.length ? '未找到选项，请换个关键词' : '暂无可用选项';
      items.push(empty);
    }
    active = -1;
    input.removeAttribute('aria-activedescendant');
    list.replaceChildren(...items);
    list.hidden = false;
    list.scrollTop = 0;
    input.setAttribute('aria-expanded', 'true');
    const index = choices.findIndex((item) => !item.disabled && (freeText ? item.value === input.value.trim() : item === selected));
    if (index >= 0 && (!filter || freeText)) highlight(index);
  }

  function choose(item) {
    if (input.disabled || !item || item.disabled) return;
    input.focus({ preventScroll: true });
    setValue(item.value);
    // 只有确认候选项才传出选项值，自由输入和清空搜索只通知界面更新。
    onChange(item.value);
  }

  function reopen() {
    if (!list.hidden) return;
    const partial = freeText && !options.some((item) => item.value === input.value.trim());
    open(partial);
    if (!partial) input.select();
  }

  input.onfocus = input.onclick = reopen;
  input.oninput = () => {
    clear.hidden = !input.value;
    open(true);
    if (freeText) onChange();
  };
  input.onkeydown = (event) => {
    if (event.isComposing) return;
    const key = event.key;
    if (key === 'ArrowDown' || key === 'ArrowUp') {
      event.preventDefault();
      reopen();
      const step = key === 'ArrowDown' ? 1 : -1;
      let index = active < 0 && step < 0 ? 0 : active;
      for (let i = 0; i < choices.length; i++) {
        index = (index + step + choices.length) % choices.length;
        if (!choices[index].disabled) {
          highlight(index);
          break;
        }
      }
    } else if (key === 'Enter' && !list.hidden) {
      event.preventDefault();
      choose(active < 0 ? choices.find((item) => !item.disabled) : choices[active]);
    } else if (key === 'Escape' || key === 'Tab') {
      close();
    }
  };

  // 点击清空后可以重新筛选，取消搜索时恢复最近一次明确选中的选项。
  list.onmousedown = (event) => event.preventDefault();
  clear.onclick = () => {
    input.focus({ preventScroll: true });
    input.value = '';
    clear.hidden = true;
    open(false);
    if (freeText) onChange();
  };
  function closeOutside(event) {
    if (!list.hidden && !root.contains(event.target)) close();
  }
  document.addEventListener('pointerdown', closeOutside);
  document.addEventListener('focusin', closeOutside);

  return {
    get value() { return freeText ? input.value.trim() : selected?.value; },
    setValue,
    setOptions(items, value) {
      options = items;
      if (!freeText) setValue(value);
      else if (!list.hidden) open(true);
    },
    setDisabled(disabled) {
      input.disabled = clear.disabled = disabled;
      if (disabled) close();
    },
  };
}
