// Profile actions are progressively enhanced. All writes remain ordinary
// owner-only forms with a CSRF token and the reviewed profile revision.
(() => {
  const open = document.querySelector('[data-card-open]');
  if (open && typeof HTMLDialogElement !== 'undefined') {
    open.addEventListener('click', async (event) => {
      if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
      event.preventDefault();
      if (open.hasAttribute('aria-busy')) return;
      open.setAttribute('aria-busy', 'true');
      try {
        const response = await fetch(open.href, {mode: 'same-origin'});
        if (!response.ok || response.redirected) throw new Error();
        const html = new DOMParser().parseFromString(await response.text(), 'text/html');
        const panel = html.getElementById('card-share');
        if (!panel) throw new Error();
        const dialog = document.createElement('dialog');
        dialog.className = 'share-dialog community-content';
        dialog.setAttribute('aria-labelledby', 'card-heading');
        dialog.append(panel);
        document.body.append(dialog);
        dialog.addEventListener('close', () => dialog.remove());
        panel.querySelector('.card-close').addEventListener('click', e => {
          e.preventDefault();
          dialog.close();
        });
        bindShare(panel);
        dialog.showModal();
      } catch {
        location.assign(open.href);
      } finally {
        open.removeAttribute('aria-busy');
      }
    });
  }

  function bindShare(panel) {
    const start = panel.querySelector('.card-start');
    const ready = panel.querySelector('.card-ready');
    const field = ready.querySelector('input[readonly]');
    const status = panel.querySelector('.card-feedback');
    const copy = panel.querySelector('[data-card-copy]');
    async function copyURL() {
      try {
        await navigator.clipboard.writeText(field.value);
        status.textContent = '已复制名片链接。';
      } catch {
        field.focus();
        field.select();
        status.textContent = '链接已选中，请手动复制。';
      }
    }
    copy.hidden = false;
    copy.addEventListener('click', copyURL);
    const submit = start.querySelector('button');
    submit.textContent = '公开并复制链接';
    start.addEventListener('submit', async event => {
      event.preventDefault();
      submit.disabled = true;
      try {
        const response = await fetch(start.getAttribute('action'), {
          method: 'POST', mode: 'same-origin', headers: {Accept: 'application/json'},
          body: new URLSearchParams(new FormData(start))
        });
        if (!response.ok) throw new Error();
        const result = await response.json();
        field.value = result.url;
        ready.querySelector('[name=revision]').value = result.revision;
        start.hidden = true;
        ready.hidden = false;
        await copyURL();
      } catch {
        status.textContent = '请重新打开名片，核对最新内容和分享状态。';
      }
    });
  }

  const panel = document.getElementById('card-share');
  if (panel) bindShare(panel);

  const design = document.getElementById('card-design');
  if (!design) return;
  const manual = design.querySelector('input[value=selected]');
  const order = design.querySelector('#card-order');
  function updateSelection() {
    design.querySelector('.card-picks').hidden = !manual.checked;
    order.closest('.field').hidden = manual.checked;
  }
  design.querySelectorAll('[name=selection]').forEach(radio => radio.addEventListener('change', updateSelection));
  updateSelection();
  for (const move of design.querySelectorAll('[data-move]')) {
    move.hidden = false;
    move.addEventListener('click', () => {
      const row = move.closest('li');
      if (move.dataset.move === 'up') {
        row.previousElementSibling?.before(row);
      } else {
        row.nextElementSibling?.after(row);
      }
      move.focus();
    });
  }
})();
